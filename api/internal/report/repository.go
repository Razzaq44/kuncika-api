package report

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const countedStatuses = `'confirmed', 'picked_up', 'returned', 'completed'`

const countedBookings = `b.status IN (` + countedStatuses + `)
	AND EXISTS (SELECT 1 FROM payments p WHERE p.booking_id = b.id AND p.status = 'paid')
	AND lower(b.period) >= $1::date AND lower(b.period) < $2::date`

var bookingStatuses = []string{"held", "confirmed", "picked_up", "returned", "completed", "cancelled", "expired"}

type Summary struct {
	From                string         `json:"from"`
	To                  string         `json:"to"`
	Revenue             int64          `json:"revenue"`
	LateFees            int64          `json:"late_fees"`
	Bookings            int            `json:"bookings"`
	AverageBookingValue int64          `json:"average_booking_value"`
	BookingsByStatus    map[string]int `json:"bookings_by_status"`
	NeedsReview         int            `json:"needs_review"`
}

type RevenuePoint struct {
	Period   string `json:"period"`
	Revenue  int64  `json:"revenue"`
	Bookings int    `json:"bookings"`
}

type CarUtilization struct {
	CarID              string  `json:"car_id"`
	Slug               string  `json:"slug"`
	Brand              string  `json:"brand"`
	Model              string  `json:"model"`
	PlateNumber        string  `json:"plate_number"`
	Status             string  `json:"status"`
	UsedDays           int     `json:"used_days"`
	MaintenanceDays    int     `json:"maintenance_days"`
	AvailableDays      int     `json:"available_days"`
	UtilizationPercent float64 `json:"utilization_percent"`
}

type FleetUtilization struct {
	UsedDays           int     `json:"used_days"`
	AvailableDays      int     `json:"available_days"`
	UtilizationPercent float64 `json:"utilization_percent"`
}

type Utilization struct {
	From  string           `json:"from"`
	To    string           `json:"to"`
	Days  int              `json:"days"`
	Fleet FleetUtilization `json:"fleet"`
	Cars  []CarUtilization `json:"cars"`
}

type TopCar struct {
	CarID    string `json:"car_id"`
	Slug     string `json:"slug"`
	Brand    string `json:"brand"`
	Model    string `json:"model"`
	Revenue  int64  `json:"revenue"`
	Bookings int    `json:"bookings"`
	Days     int    `json:"days"`
}

type RentalTypeRow struct {
	RentalType          string `json:"rental_type"`
	Revenue             int64  `json:"revenue"`
	Bookings            int    `json:"bookings"`
	Days                int    `json:"days"`
	AverageBookingValue int64  `json:"average_booking_value"`
}

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Summary(ctx context.Context, from, to time.Time) (Summary, error) {
	summary := Summary{
		From: from.Format(time.DateOnly), To: to.Format(time.DateOnly),
		BookingsByStatus: map[string]int{},
	}
	for _, status := range bookingStatuses {
		summary.BookingsByStatus[status] = 0
	}

	err := r.db.QueryRow(ctx,
		`SELECT COALESCE(sum(b.total_amount + b.late_fee), 0)::bigint, COALESCE(sum(b.late_fee), 0)::bigint, count(*)::int
		 FROM bookings b WHERE `+countedBookings, from, to).Scan(&summary.Revenue, &summary.LateFees, &summary.Bookings)
	if err != nil {
		return Summary{}, err
	}
	if summary.Bookings > 0 {
		summary.AverageBookingValue = summary.Revenue / int64(summary.Bookings)
	}

	rows, err := r.db.Query(ctx,
		`SELECT status, count(*)::int FROM bookings
		 WHERE lower(period) >= $1::date AND lower(period) < $2::date GROUP BY status`, from, to)
	if err != nil {
		return Summary{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return Summary{}, err
		}
		summary.BookingsByStatus[status] = count
	}
	if err := rows.Err(); err != nil {
		return Summary{}, err
	}

	err = r.db.QueryRow(ctx,
		`SELECT count(*)::int FROM bookings b
		 WHERE lower(b.period) >= $1::date AND lower(b.period) < $2::date
		   AND b.status IN ('expired', 'cancelled')
		   AND EXISTS (SELECT 1 FROM payments p WHERE p.booking_id = b.id AND p.status = 'paid')`,
		from, to).Scan(&summary.NeedsReview)
	return summary, err
}

func (r *Repository) Revenue(ctx context.Context, from, to time.Time, unit string) ([]RevenuePoint, error) {
	rows, err := r.db.Query(ctx,
		`WITH buckets AS (
		     SELECT g::date AS bucket
		     FROM generate_series(date_trunc($3::text, $1::date::timestamp),
		                          date_trunc($3::text, ($2::date - 1)::timestamp),
		                          ('1 ' || $3::text)::interval) g
		 ), counted AS (
		     SELECT date_trunc($3::text, lower(b.period)::timestamp)::date AS bucket,
		            sum(b.total_amount + b.late_fee)::bigint AS revenue, count(*)::int AS bookings
		     FROM bookings b WHERE `+countedBookings+`
		     GROUP BY 1
		 )
		 SELECT bk.bucket, COALESCE(c.revenue, 0), COALESCE(c.bookings, 0)
		 FROM buckets bk LEFT JOIN counted c ON c.bucket = bk.bucket
		 ORDER BY bk.bucket`, from, to, unit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	points := []RevenuePoint{}
	for rows.Next() {
		var point RevenuePoint
		var bucket time.Time
		if err := rows.Scan(&bucket, &point.Revenue, &point.Bookings); err != nil {
			return nil, err
		}
		point.Period = bucket.Format(time.DateOnly)
		points = append(points, point)
	}
	return points, rows.Err()
}

func (r *Repository) Utilization(ctx context.Context, from, to time.Time) (Utilization, error) {
	totalDays := int(to.Sub(from).Hours() / 24)
	result := Utilization{From: from.Format(time.DateOnly), To: to.Format(time.DateOnly), Days: totalDays, Cars: []CarUtilization{}}

	rows, err := r.db.Query(ctx,
		`WITH r AS (SELECT daterange($1::date, $2::date, '[)') AS range)
		 SELECT c.public_id::text, c.slug, c.brand, c.model, c.plate_number, c.status,
		        (SELECT count(*) FROM generate_series($1::date::timestamp, ($2::date - 1)::timestamp, interval '1 day') AS d (day)
		         WHERE EXISTS (SELECT 1 FROM bookings b
		                       WHERE b.car_id = c.id AND b.status IN (`+countedStatuses+`) AND b.period @> d.day::date)
		           AND NOT EXISTS (SELECT 1 FROM maintenance_blocks m WHERE m.car_id = c.id AND m.period @> d.day::date))::int,
		        COALESCE((SELECT sum(upper(m.period * r.range) - lower(m.period * r.range))
		                  FROM maintenance_blocks m
		                  WHERE m.car_id = c.id AND m.period && r.range), 0)::int
		 FROM cars c, r
		 ORDER BY c.id`, from, to)
	if err != nil {
		return Utilization{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var car CarUtilization
		if err := rows.Scan(&car.CarID, &car.Slug, &car.Brand, &car.Model, &car.PlateNumber, &car.Status,
			&car.UsedDays, &car.MaintenanceDays); err != nil {
			return Utilization{}, err
		}
		if car.Status != "active" && car.UsedDays == 0 {
			continue
		}
		car.AvailableDays = max(totalDays-car.MaintenanceDays, 0)
		car.UtilizationPercent = percent(car.UsedDays, car.AvailableDays)
		result.Fleet.UsedDays += car.UsedDays
		result.Fleet.AvailableDays += car.AvailableDays
		result.Cars = append(result.Cars, car)
	}
	if err := rows.Err(); err != nil {
		return Utilization{}, err
	}
	result.Fleet.UtilizationPercent = percent(result.Fleet.UsedDays, result.Fleet.AvailableDays)
	sortByUtilization(result.Cars)
	return result, nil
}

func (r *Repository) TopCars(ctx context.Context, from, to time.Time, limit int) ([]TopCar, error) {
	rows, err := r.db.Query(ctx,
		`SELECT c.public_id::text, c.slug, c.brand, c.model, sum(b.total_amount + b.late_fee)::bigint, count(*)::int, sum(b.days)::int
		 FROM bookings b JOIN cars c ON c.id = b.car_id
		 WHERE `+countedBookings+`
		 GROUP BY c.id
		 ORDER BY 5 DESC, 6 DESC, c.slug
		 LIMIT $3`, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cars := []TopCar{}
	for rows.Next() {
		var car TopCar
		if err := rows.Scan(&car.CarID, &car.Slug, &car.Brand, &car.Model, &car.Revenue, &car.Bookings, &car.Days); err != nil {
			return nil, err
		}
		cars = append(cars, car)
	}
	return cars, rows.Err()
}

func (r *Repository) RentalTypes(ctx context.Context, from, to time.Time) ([]RentalTypeRow, error) {
	rows, err := r.db.Query(ctx,
		`SELECT t.rental_type, COALESCE(s.revenue, 0)::bigint, COALESCE(s.bookings, 0)::int, COALESCE(s.days, 0)::int
		 FROM (VALUES ('self_drive'), ('with_driver')) AS t (rental_type)
		 LEFT JOIN (
		     SELECT b.rental_type, sum(b.total_amount + b.late_fee) AS revenue, count(*) AS bookings, sum(b.days) AS days
		     FROM bookings b WHERE `+countedBookings+`
		     GROUP BY b.rental_type
		 ) s ON s.rental_type = t.rental_type
		 ORDER BY t.rental_type`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []RentalTypeRow{}
	for rows.Next() {
		var row RentalTypeRow
		if err := rows.Scan(&row.RentalType, &row.Revenue, &row.Bookings, &row.Days); err != nil {
			return nil, err
		}
		if row.Bookings > 0 {
			row.AverageBookingValue = row.Revenue / int64(row.Bookings)
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func percent(used, available int) float64 {
	if available <= 0 {
		return 0
	}
	return math.Round(float64(used)*1000/float64(available)) / 10
}

func sortByUtilization(cars []CarUtilization) {
	for i := 1; i < len(cars); i++ {
		for j := i; j > 0 && utilizationBefore(cars[j], cars[j-1]); j-- {
			cars[j], cars[j-1] = cars[j-1], cars[j]
		}
	}
}

func utilizationBefore(a, b CarUtilization) bool {
	if a.UtilizationPercent != b.UtilizationPercent {
		return a.UtilizationPercent > b.UtilizationPercent
	}
	if a.UsedDays != b.UsedDays {
		return a.UsedDays > b.UsedDays
	}
	return a.Slug < b.Slug
}

type PromotionReportRow struct {
	Name           string  `json:"name"`
	Code           *string `json:"code"`
	Bookings       int     `json:"bookings"`
	DiscountAmount int64   `json:"discount_amount"`
}

type SalesDetails struct {
	PreviousRevenue       int64                `json:"previous_revenue"`
	PreviousBookings      int                  `json:"previous_bookings"`
	SubtotalAmount        int64                `json:"subtotal_amount"`
	DiscountAmount        int64                `json:"discount_amount"`
	VoucherDiscountAmount int64                `json:"voucher_discount_amount"`
	RefundAmount          int64                `json:"refund_amount"`
	Promotions            []PromotionReportRow `json:"promotions"`
}

type DriverReportRow struct {
	DriverID    string `json:"driver_id"`
	FullName    string `json:"full_name"`
	Phone       string `json:"phone"`
	Trips       int    `json:"trips"`
	Days        int    `json:"days"`
	Revenue     int64  `json:"revenue"`
	DailyWage   int64  `json:"daily_wage"`
	BaseWage    int64  `json:"base_wage"`
	OvertimeFee int64  `json:"overtime_fee"`
	TotalPay    int64  `json:"total_pay"`
}

type DepositReportItem struct {
	BookingID       string  `json:"booking_id"`
	BookingCode     string  `json:"booking_code"`
	Customer        string  `json:"customer"`
	CollectedAmount int64   `json:"collected_amount"`
	ReturnedAmount  *int64  `json:"returned_amount"`
	KeptAmount      int64   `json:"kept_amount"`
	DepositNote     *string `json:"deposit_note"`
}

type DepositReportSummary struct {
	CollectedCount  int                 `json:"collected_count"`
	CollectedAmount int64               `json:"collected_amount"`
	ReturnedCount   int                 `json:"returned_count"`
	ReturnedAmount  int64               `json:"returned_amount"`
	KeptAmount      int64               `json:"kept_amount"`
	Items           []DepositReportItem `json:"items"`
}

type OperationsReport struct {
	Drivers  []DriverReportRow    `json:"drivers"`
	Deposits DepositReportSummary `json:"deposits"`
}

func (r *Repository) SalesDetails(ctx context.Context, from, to time.Time) (SalesDetails, error) {
	span := to.Sub(from)
	prevFrom := from.Add(-span)
	prevTo := from

	out := SalesDetails{Promotions: []PromotionReportRow{}}
	if err := r.db.QueryRow(ctx,
		`SELECT COALESCE(sum(b.total_amount + b.late_fee), 0)::bigint, count(*)::int
		 FROM bookings b WHERE `+countedBookings, prevFrom, prevTo).
		Scan(&out.PreviousRevenue, &out.PreviousBookings); err != nil {
		return SalesDetails{}, err
	}

	if err := r.db.QueryRow(ctx,
		`SELECT COALESCE(sum(b.subtotal_amount), 0)::bigint,
		        COALESCE(sum(b.discount_amount), 0)::bigint,
		        COALESCE(sum(b.voucher_discount), 0)::bigint
		 FROM bookings b WHERE `+countedBookings, from, to).
		Scan(&out.SubtotalAmount, &out.DiscountAmount, &out.VoucherDiscountAmount); err != nil {
		return SalesDetails{}, err
	}

	if err := r.db.QueryRow(ctx,
		`SELECT COALESCE(sum(p.refund_amount), 0)::bigint
		 FROM payments p
		 JOIN bookings b ON b.id = p.booking_id
		 WHERE lower(b.period) >= $1::date AND lower(b.period) < $2::date AND p.refund_amount > 0`,
		from, to).Scan(&out.RefundAmount); err != nil {
		return SalesDetails{}, err
	}

	rows, err := r.db.Query(ctx,
		`WITH uses AS (
		     SELECT b.promotion_id AS id, (b.discount_amount - b.voucher_discount) AS amount
		     FROM bookings b WHERE `+countedBookings+` AND b.promotion_id IS NOT NULL
		     UNION ALL
		     SELECT b.voucher_id AS id, b.voucher_discount AS amount
		     FROM bookings b WHERE `+countedBookings+` AND b.voucher_id IS NOT NULL
		 )
		 SELECT pr.name, pr.code, count(*)::int, COALESCE(sum(u.amount), 0)::bigint
		 FROM uses u
		 JOIN promotions pr ON pr.id = u.id
		 GROUP BY pr.id, pr.name, pr.code
		 ORDER BY count(*) DESC, sum(u.amount) DESC
		 LIMIT 20`, from, to)
	if err != nil {
		return SalesDetails{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var row PromotionReportRow
		if err := rows.Scan(&row.Name, &row.Code, &row.Bookings, &row.DiscountAmount); err != nil {
			return SalesDetails{}, err
		}
		out.Promotions = append(out.Promotions, row)
	}
	return out, rows.Err()
}

func (r *Repository) Operations(ctx context.Context, from, to time.Time) (OperationsReport, error) {
	out := OperationsReport{
		Drivers:  []DriverReportRow{},
		Deposits: DepositReportSummary{Items: []DepositReportItem{}},
	}

	driverRows, err := r.db.Query(ctx,
		`WITH default_wage AS (
		     SELECT COALESCE((SELECT NULLIF(value, '')::bigint FROM settings WHERE key = 'driver.daily_wage'), 0) AS amount
		 )
		 SELECT d.public_id::text, d.full_name, d.phone,
		        count(*)::int, COALESCE(sum(b.days), 0)::int, COALESCE(sum(b.total_amount + b.late_fee), 0)::bigint,
		        COALESCE(d.daily_wage, (SELECT amount FROM default_wage))::bigint AS wage,
		        (COALESCE(sum(b.days), 0) * COALESCE(d.daily_wage, (SELECT amount FROM default_wage)))::bigint AS base_wage,
		        COALESCE(sum(b.driver_overtime_fee), 0)::bigint AS overtime_fee
		 FROM bookings b
		 JOIN drivers d ON d.id = b.driver_id
		 WHERE `+countedBookings+` AND b.driver_id IS NOT NULL
		 GROUP BY d.id, d.public_id, d.full_name, d.phone, d.daily_wage
		 ORDER BY count(*) DESC, sum(b.total_amount + b.late_fee) DESC`, from, to)
	if err != nil {
		return OperationsReport{}, err
	}
	defer driverRows.Close()
	for driverRows.Next() {
		var row DriverReportRow
		if err := driverRows.Scan(&row.DriverID, &row.FullName, &row.Phone, &row.Trips, &row.Days, &row.Revenue, &row.DailyWage, &row.BaseWage, &row.OvertimeFee); err != nil {
			return OperationsReport{}, err
		}
		row.TotalPay = row.BaseWage + row.OvertimeFee
		out.Drivers = append(out.Drivers, row)
	}
	if err := driverRows.Err(); err != nil {
		return OperationsReport{}, err
	}

	if err := r.db.QueryRow(ctx,
		`SELECT count(*)::int,
		        COALESCE(sum(pk.deposit_amount), 0)::bigint,
		        count(ret.id)::int,
		        COALESCE(sum(ret.deposit_amount), 0)::bigint,
		        COALESCE(sum(GREATEST(pk.deposit_amount - ret.deposit_amount, 0)) FILTER (WHERE ret.id IS NOT NULL), 0)::bigint
		 FROM bookings b
		 JOIN handovers pk ON pk.booking_id = b.id AND pk.kind = 'pickup' AND pk.deposit_amount IS NOT NULL
		 LEFT JOIN handovers ret ON ret.booking_id = b.id AND ret.kind = 'return' AND ret.deposit_amount IS NOT NULL
		 WHERE lower(b.period) >= $1::date AND lower(b.period) < $2::date`, from, to).
		Scan(&out.Deposits.CollectedCount, &out.Deposits.CollectedAmount, &out.Deposits.ReturnedCount, &out.Deposits.ReturnedAmount, &out.Deposits.KeptAmount); err != nil {
		return OperationsReport{}, err
	}

	itemRows, err := r.db.Query(ctx,
		`SELECT b.public_id::text, b.code, u.full_name, pk.deposit_amount, ret.deposit_amount,
		        CASE WHEN ret.deposit_amount IS NOT NULL THEN GREATEST(pk.deposit_amount - ret.deposit_amount, 0) ELSE 0 END,
		        ret.deposit_note
		 FROM bookings b
		 JOIN users u ON u.id = b.user_id
		 JOIN handovers pk ON pk.booking_id = b.id AND pk.kind = 'pickup' AND pk.deposit_amount IS NOT NULL
		 LEFT JOIN handovers ret ON ret.booking_id = b.id AND ret.kind = 'return' AND ret.deposit_amount IS NOT NULL
		 WHERE lower(b.period) >= $1::date AND lower(b.period) < $2::date
		 ORDER BY pk.handled_at DESC
		 LIMIT 50`, from, to)
	if err != nil {
		return OperationsReport{}, err
	}
	defer itemRows.Close()
	for itemRows.Next() {
		var item DepositReportItem
		if err := itemRows.Scan(&item.BookingID, &item.BookingCode, &item.Customer, &item.CollectedAmount, &item.ReturnedAmount, &item.KeptAmount, &item.DepositNote); err != nil {
			return OperationsReport{}, err
		}
		out.Deposits.Items = append(out.Deposits.Items, item)
	}
	return out, itemRows.Err()
}
