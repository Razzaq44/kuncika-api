package booking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"go-rent/api/internal/commission"
)

var (
	ErrBadOdometer    = errors.New("odometer lower than at pickup")
	ErrRefundTooLarge = errors.New("refund exceeds the paid amount")
	ErrNoPickupNote   = errors.New("no signed note for the pickup")

	ErrDepositTooLarge    = errors.New("returned deposit exceeds the received one")
	ErrDepositNoteMissing = errors.New("no reason for the kept deposit")
	ErrDepositNotReturned = errors.New("the held deposit is not accounted for")
)

type CustomerBrief struct {
	ID       string  `json:"id"`
	FullName string  `json:"full_name"`
	Email    string  `json:"email"`
	Phone    *string `json:"phone"`
}

type DriverFull struct {
	ID       string `json:"id"`
	FullName string `json:"full_name"`
	Phone    string `json:"phone"`
}

type AdminListItem struct {
	Booking
	Car           CarBrief      `json:"car"`
	Customer      CustomerBrief `json:"customer"`
	PaymentStatus *string       `json:"payment_status"`
	NeedsReview   bool          `json:"needs_review"`
}

type AdminPayment struct {
	ID           string     `json:"id"`
	OrderID      string     `json:"order_id"`
	Status       string     `json:"status"`
	GrossAmount  int64      `json:"gross_amount"`
	RefundAmount int64      `json:"refund_amount"`
	PaymentType  *string    `json:"payment_type"`
	PaidAt       *time.Time `json:"paid_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

type Handover struct {
	Kind       string    `json:"kind"`
	OdometerKM int       `json:"odometer_km"`
	FuelLevel  int       `json:"fuel_level"`
	Notes      *string   `json:"notes"`
	HandledBy  *string   `json:"handled_by"`
	HandledAt  time.Time `json:"handled_at"`

	DepositAmount *int64  `json:"deposit_amount"`
	DepositNote   *string `json:"deposit_note"`
}

type AdminEvent struct {
	FromStatus *string   `json:"from_status"`
	ToStatus   string    `json:"to_status"`
	ActorID    *string   `json:"actor_id"`
	Note       *string   `json:"note"`
	CreatedAt  time.Time `json:"created_at"`
}

type AdminDetail struct {
	Booking
	LateFee           int64          `json:"late_fee"`
	DriverOvertimeFee int64          `json:"driver_overtime_fee"`
	CancelReason      *string        `json:"cancel_reason"`
	CancelledBy       *string        `json:"cancelled_by"`
	CancelledAt       *time.Time     `json:"cancelled_at"`
	NeedsReview       bool           `json:"needs_review"`
	PickupNote        bool           `json:"pickup_note"`
	Member            bool           `json:"member"`
	DepositDue        int64          `json:"deposit_due"`
	Car               CarBrief       `json:"car"`
	Customer          CustomerBrief  `json:"customer"`
	Driver            *DriverFull    `json:"driver"`
	Payments          []AdminPayment `json:"payments"`
	Handovers         []Handover     `json:"handovers"`
	Events            []AdminEvent   `json:"events"`
}

type AdminListFilter struct {
	Status *string
	CarID  *string
	From   *time.Time
	To     *time.Time
	Query  *string
	Review bool
	Limit  int
	Offset int
}

type HandoverParams struct {
	OdometerKM        int
	FuelLevel         int
	Notes             *string
	LateDays          int
	DriverOvertimeFee int64

	DepositAmount *int64
	DepositNote   *string
}

type ReturnResult struct {
	Booking
	LateFee           int64 `json:"late_fee"`
	DriverOvertimeFee int64 `json:"driver_overtime_fee"`
}

type AdminCancelParams struct {
	Reason       *string
	RefundAmount *int64
	Rules        Rules
}

type RefundResult struct {
	PaymentID    string `json:"payment_id"`
	Status       string `json:"status"`
	GrossAmount  int64  `json:"gross_amount"`
	RefundAmount int64  `json:"refund_amount"`
}

type lockedBooking struct {
	id         int64
	status     string
	rentalType string
	start      time.Time
	dailyRate  int64
	driverFee  int64
	carID      int64
	driverID   *int64
}

const needsReviewCondition = `(b.status IN ('expired', 'cancelled')
	AND EXISTS (SELECT 1 FROM payments rp WHERE rp.booking_id = b.id AND rp.status = 'paid'))`

func (r *Repository) AdminList(ctx context.Context, filter AdminListFilter) ([]AdminListItem, int, error) {
	const where = `($1::text IS NULL OR b.status = $1)
		AND ($2::uuid IS NULL OR b.car_id = (SELECT id FROM cars WHERE public_id = $2))
		AND ($3::date IS NULL OR b.period && daterange($3::date, $4::date, '[)'))
		AND ($5::text IS NULL OR strpos(lower(b.code || ' ' || u.full_name || ' ' || u.email), lower($5)) > 0)
		AND (NOT $6::boolean OR ` + needsReviewCondition + `)`
	args := []any{filter.Status, filter.CarID, filter.From, filter.To, filter.Query, filter.Review}

	rows, err := r.db.Query(ctx,
		`SELECT `+bookingColumns+`, c.slug, c.brand, c.model, `+carThumbnail+`, u.public_id::text, u.full_name, u.email, u.phone,
		        (SELECT p.status FROM payments p WHERE p.booking_id = b.id ORDER BY p.id DESC LIMIT 1),
		        `+needsReviewCondition+`, count(*) OVER()
		 FROM bookings b
		 JOIN cars c ON c.id = b.car_id
		 JOIN users u ON u.id = b.user_id
		 WHERE `+where+`
		 ORDER BY b.created_at DESC, b.id DESC
		 LIMIT $7 OFFSET $8`,
		append(args, filter.Limit, filter.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []AdminListItem{}
	total := 0
	for rows.Next() {
		var row bookingRow
		var item AdminListItem
		dests := append(row.dests(), &item.Car.Slug, &item.Car.Brand, &item.Car.Model, &item.Car.ThumbnailURL,
			&item.Customer.ID, &item.Customer.FullName, &item.Customer.Email, &item.Customer.Phone,
			&item.PaymentStatus, &item.NeedsReview, &total)
		if err := rows.Scan(dests...); err != nil {
			return nil, 0, err
		}
		item.Booking = row.booking()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(items) == 0 && filter.Offset > 0 {
		err = r.db.QueryRow(ctx,
			`SELECT count(*) FROM bookings b JOIN users u ON u.id = b.user_id WHERE `+where, args...).Scan(&total)
	}
	return items, total, err
}

func (r *Repository) AdminFind(ctx context.Context, publicID string) (AdminDetail, error) {
	var row bookingRow
	var detail AdminDetail
	var driver DriverFull
	var driverID, driverName, driverPhone *string
	dests := append(row.dests(), &detail.LateFee, &detail.DriverOvertimeFee, &detail.CancelReason, &detail.CancelledBy, &detail.CancelledAt,
		&detail.NeedsReview, &detail.PickupNote, &detail.Car.Slug, &detail.Car.Brand, &detail.Car.Model, &detail.Car.ThumbnailURL,
		&detail.Customer.ID, &detail.Customer.FullName, &detail.Customer.Email, &detail.Customer.Phone,
		&driverID, &driverName, &driverPhone, &detail.Member)
	err := r.db.QueryRow(ctx,
		`SELECT `+bookingColumns+`, b.late_fee, b.driver_overtime_fee, b.cancel_reason, (SELECT public_id::text FROM users WHERE id = b.cancelled_by), b.cancelled_at, `+needsReviewCondition+`, b.pickup_note_path IS NOT NULL,
		        c.slug, c.brand, c.model, `+carThumbnail+`, u.public_id::text, u.full_name, u.email, u.phone, d.public_id::text, d.full_name, d.phone,
		        EXISTS (SELECT 1 FROM memberships m WHERE m.user_id = b.user_id AND m.status = 'active')
		 FROM bookings b
		 JOIN cars c ON c.id = b.car_id
		 JOIN users u ON u.id = b.user_id
		 LEFT JOIN drivers d ON d.id = b.driver_id
		 WHERE b.public_id = $1`, publicID).Scan(dests...)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminDetail{}, ErrNotFound
	}
	if err != nil {
		return AdminDetail{}, err
	}
	detail.Booking = row.booking()
	if driverID != nil {
		driver = DriverFull{ID: *driverID, FullName: *driverName, Phone: *driverPhone}
		detail.Driver = &driver
	}

	if detail.Payments, err = r.adminPayments(ctx, row.ID); err != nil {
		return AdminDetail{}, err
	}
	if detail.Handovers, err = r.adminHandovers(ctx, row.ID); err != nil {
		return AdminDetail{}, err
	}
	if detail.Events, err = r.adminEvents(ctx, row.ID); err != nil {
		return AdminDetail{}, err
	}
	return detail, nil
}

func (r *Repository) Pickup(ctx context.Context, publicID string, adminID int64, params HandoverParams) (Booking, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback(ctx)

	locked, err := lockBooking(ctx, tx, publicID)
	if err != nil {
		return Booking{}, err
	}
	id := locked.id
	if locked.status != "confirmed" {
		return Booking{}, ErrInvalidState
	}
	var notePath *string
	if err := tx.QueryRow(ctx, `SELECT pickup_note_path FROM bookings WHERE id = $1`, id).Scan(&notePath); err != nil {
		return Booking{}, err
	}
	if notePath == nil {
		return Booking{}, ErrNoPickupNote
	}
	if err := insertHandover(ctx, tx, id, "pickup", adminID, params); err != nil {
		return Booking{}, err
	}
	if err := changeStatus(ctx, tx, id, "confirmed", "picked_up", adminID, nil); err != nil {
		return Booking{}, err
	}
	updated, err := queryBooking(ctx, tx, id)
	if err != nil {
		return Booking{}, err
	}
	return updated, tx.Commit(ctx)
}

func (r *Repository) Return(ctx context.Context, publicID string, adminID int64, params HandoverParams) (ReturnResult, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return ReturnResult{}, err
	}
	defer tx.Rollback(ctx)

	locked, err := lockBooking(ctx, tx, publicID)
	if err != nil {
		return ReturnResult{}, err
	}
	id := locked.id
	if locked.status != "picked_up" {
		return ReturnResult{}, ErrInvalidState
	}

	var pickupOdometer int
	var deposit *int64
	err = tx.QueryRow(ctx, `SELECT odometer_km, deposit_amount FROM handovers WHERE booking_id = $1 AND kind = 'pickup'`, id).Scan(&pickupOdometer, &deposit)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ReturnResult{}, err
	}
	if params.OdometerKM < pickupOdometer {
		return ReturnResult{}, ErrBadOdometer
	}
	if params.DepositAmount == nil && deposit != nil && *deposit > 0 {
		return ReturnResult{}, ErrDepositNotReturned
	}
	if returned := params.DepositAmount; returned != nil {
		var received int64
		if deposit != nil {
			received = *deposit
		}
		if *returned > received {
			return ReturnResult{}, ErrDepositTooLarge
		}
		if *returned < received && params.DepositNote == nil {
			return ReturnResult{}, ErrDepositNoteMissing
		}
	}

	lateFee := int64(params.LateDays) * (locked.dailyRate + locked.driverFee) * 3 / 2
	if err := insertHandover(ctx, tx, id, "return", adminID, params); err != nil {
		return ReturnResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE bookings SET late_fee = $2, driver_overtime_fee = $3 WHERE id = $1`, id, lateFee, params.DriverOvertimeFee); err != nil {
		return ReturnResult{}, err
	}
	if err := changeStatus(ctx, tx, id, "picked_up", "returned", adminID, nil); err != nil {
		return ReturnResult{}, err
	}
	updated, err := queryBooking(ctx, tx, id)
	if err != nil {
		return ReturnResult{}, err
	}
	return ReturnResult{Booking: updated, LateFee: lateFee, DriverOvertimeFee: params.DriverOvertimeFee}, tx.Commit(ctx)
}

func (r *Repository) Complete(ctx context.Context, publicID string, adminID int64) (Booking, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback(ctx)

	locked, err := lockBooking(ctx, tx, publicID)
	if err != nil {
		return Booking{}, err
	}
	id := locked.id
	if locked.status != "returned" {
		return Booking{}, ErrInvalidState
	}
	if err := changeStatus(ctx, tx, id, "returned", "completed", adminID, nil); err != nil {
		return Booking{}, err
	}
	updated, err := queryBooking(ctx, tx, id)
	if err != nil {
		return Booking{}, err
	}
	return updated, tx.Commit(ctx)
}

func (r *Repository) AdminCancel(ctx context.Context, publicID string, adminID int64, params AdminCancelParams, today time.Time) (CancelResult, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return CancelResult{}, err
	}
	defer tx.Rollback(ctx)

	locked, err := lockBooking(ctx, tx, publicID)
	if err != nil {
		return CancelResult{}, err
	}
	id := locked.id
	if locked.status != "held" && locked.status != "confirmed" {
		return CancelResult{}, ErrInvalidState
	}

	var paymentID, gross int64
	var found bool
	if locked.status == "confirmed" {
		if paymentID, gross, found, err = latestPaidPayment(ctx, tx, id); err != nil {
			return CancelResult{}, err
		}
	}

	var refund int64
	switch {
	case params.RefundAmount != nil:
		if *params.RefundAmount > gross {
			return CancelResult{}, ErrRefundTooLarge
		}
		refund = *params.RefundAmount
	case found:
		refund = gross * int64(params.Rules.RefundPercent(int(locked.start.Sub(today).Hours()/24))) / 100
	}
	if found && refund > 0 {
		if err := markRefunded(ctx, tx, paymentID, refund); err != nil {
			return CancelResult{}, err
		}
	}

	_, err = tx.Exec(ctx,
		`UPDATE bookings SET status = 'cancelled', cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`,
		id, adminID, params.Reason)
	if err != nil {
		return CancelResult{}, err
	}
	if err := insertEvent(ctx, tx, id, locked.status, "cancelled", adminID, params.Reason); err != nil {
		return CancelResult{}, err
	}
	cancelled, err := queryBooking(ctx, tx, id)
	if err != nil {
		return CancelResult{}, err
	}
	return CancelResult{Booking: cancelled, RefundAmount: refund}, tx.Commit(ctx)
}

func (r *Repository) ReassignDriver(ctx context.Context, publicID string, adminID int64, newDriverPublicID string) (Booking, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Booking{}, err
	}
	defer tx.Rollback(ctx)

	locked, err := lockBooking(ctx, tx, publicID)
	if err != nil {
		return Booking{}, err
	}
	id := locked.id
	if locked.rentalType != "with_driver" || (locked.status != "held" && locked.status != "confirmed" && locked.status != "picked_up") {
		return Booking{}, ErrInvalidState
	}

	var newDriverID int64
	var driverStatus string
	var driverComplete bool
	err = tx.QueryRow(ctx, `SELECT id, status, complete FROM drivers WHERE public_id = $1 FOR UPDATE`, newDriverPublicID).Scan(&newDriverID, &driverStatus, &driverComplete)
	if errors.Is(err, pgx.ErrNoRows) {
		return Booking{}, ErrNotFound
	}
	if err != nil {
		return Booking{}, err
	}
	if driverStatus != "active" || !driverComplete {
		return Booking{}, ErrDriverUnavailable
	}
	if locked.driverID != nil && *locked.driverID == newDriverID {
		current, err := queryBooking(ctx, tx, id)
		if err != nil {
			return Booking{}, err
		}
		return current, tx.Commit(ctx)
	}

	var onLeave bool
	err = tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM driver_blocks k, bookings b
		                WHERE b.id = $1 AND k.driver_id = $2 AND k.period && b.period)`, id, newDriverID).Scan(&onLeave)
	if err != nil {
		return Booking{}, err
	}
	if onLeave {
		return Booking{}, ErrDriverUnavailable
	}

	if _, err := tx.Exec(ctx, expireStaleHolds, locked.carID, newDriverID); err != nil {
		return Booking{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE bookings SET driver_id = $2 WHERE id = $1`, id, newDriverID); err != nil {
		return Booking{}, mapExclusionError(err)
	}

	note := fmt.Sprintf("driver changed from %s to %s", driverLabel(ctx, tx, locked.driverID), newDriverPublicID)
	if err := insertEvent(ctx, tx, id, locked.status, locked.status, adminID, &note); err != nil {
		return Booking{}, err
	}
	updated, err := queryBooking(ctx, tx, id)
	if err != nil {
		return Booking{}, err
	}
	return updated, tx.Commit(ctx)
}

func (r *Repository) RecordRefund(ctx context.Context, publicID string, adminID, amount int64, note *string) (RefundResult, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return RefundResult{}, err
	}
	defer tx.Rollback(ctx)

	locked, err := lockBooking(ctx, tx, publicID)
	if err != nil {
		return RefundResult{}, err
	}
	id := locked.id
	if locked.status != "cancelled" && locked.status != "expired" {
		return RefundResult{}, ErrInvalidState
	}
	paymentID, gross, found, err := latestPaidPayment(ctx, tx, id)
	if err != nil {
		return RefundResult{}, err
	}
	if !found {
		return RefundResult{}, ErrInvalidState
	}
	if amount > gross {
		return RefundResult{}, ErrRefundTooLarge
	}
	if err := markRefunded(ctx, tx, paymentID, amount); err != nil {
		return RefundResult{}, err
	}

	eventNote := fmt.Sprintf("manual refund of Rp%d recorded", amount)
	if note != nil {
		eventNote += ": " + *note
	}
	if err := insertEvent(ctx, tx, id, locked.status, locked.status, adminID, &eventNote); err != nil {
		return RefundResult{}, err
	}
	var paymentPublicID string
	if err := tx.QueryRow(ctx, `SELECT public_id::text FROM payments WHERE id = $1`, paymentID).Scan(&paymentPublicID); err != nil {
		return RefundResult{}, err
	}
	return RefundResult{PaymentID: paymentPublicID, Status: "refunded", GrossAmount: gross, RefundAmount: amount}, tx.Commit(ctx)
}

func (r *Repository) adminPayments(ctx context.Context, bookingID int64) ([]AdminPayment, error) {
	rows, err := r.db.Query(ctx,
		`SELECT public_id::text, order_id, status, gross_amount, refund_amount, payment_type, paid_at, created_at
		 FROM payments WHERE booking_id = $1 ORDER BY id`, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	payments := []AdminPayment{}
	for rows.Next() {
		var payment AdminPayment
		if err := rows.Scan(&payment.ID, &payment.OrderID, &payment.Status, &payment.GrossAmount,
			&payment.RefundAmount, &payment.PaymentType, &payment.PaidAt, &payment.CreatedAt); err != nil {
			return nil, err
		}
		payments = append(payments, payment)
	}
	return payments, rows.Err()
}

func (r *Repository) adminHandovers(ctx context.Context, bookingID int64) ([]Handover, error) {
	rows, err := r.db.Query(ctx,
		`SELECT kind, odometer_km, fuel_level, notes, (SELECT public_id::text FROM users WHERE id = handled_by), handled_at, deposit_amount, deposit_note
		 FROM handovers WHERE booking_id = $1 ORDER BY id`, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	handovers := []Handover{}
	for rows.Next() {
		var handover Handover
		if err := rows.Scan(&handover.Kind, &handover.OdometerKM, &handover.FuelLevel,
			&handover.Notes, &handover.HandledBy, &handover.HandledAt, &handover.DepositAmount, &handover.DepositNote); err != nil {
			return nil, err
		}
		handovers = append(handovers, handover)
	}
	return handovers, rows.Err()
}

func (r *Repository) adminEvents(ctx context.Context, bookingID int64) ([]AdminEvent, error) {
	rows, err := r.db.Query(ctx,
		`SELECT from_status, to_status, (SELECT public_id::text FROM users WHERE id = actor_id), note, created_at FROM booking_events
		 WHERE booking_id = $1 ORDER BY id`, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := []AdminEvent{}
	for rows.Next() {
		var event AdminEvent
		if err := rows.Scan(&event.FromStatus, &event.ToStatus, &event.ActorID, &event.Note, &event.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func lockBooking(ctx context.Context, tx pgx.Tx, publicID string) (lockedBooking, error) {
	var locked lockedBooking
	err := tx.QueryRow(ctx,
		`SELECT id, status, rental_type, lower(period), daily_rate, driver_daily_fee, car_id, driver_id
		 FROM bookings WHERE public_id = $1 FOR UPDATE`, publicID).
		Scan(&locked.id, &locked.status, &locked.rentalType, &locked.start, &locked.dailyRate, &locked.driverFee, &locked.carID, &locked.driverID)
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedBooking{}, ErrNotFound
	}
	return locked, err
}

func latestPaidPayment(ctx context.Context, tx pgx.Tx, bookingID int64) (int64, int64, bool, error) {
	var paymentID, gross int64
	err := tx.QueryRow(ctx,
		`SELECT id, gross_amount FROM payments WHERE booking_id = $1 AND status = 'paid'
		 ORDER BY id DESC LIMIT 1 FOR UPDATE`, bookingID).Scan(&paymentID, &gross)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, false, nil
	}
	return paymentID, gross, err == nil, err
}

func markRefunded(ctx context.Context, tx pgx.Tx, paymentID, refund int64) error {
	if _, err := tx.Exec(ctx, `UPDATE payments SET status = 'refunded', refund_amount = $2 WHERE id = $1`, paymentID, refund); err != nil {
		return err
	}
	return commission.Reverse(ctx, tx, paymentID, refund)
}

func insertHandover(ctx context.Context, tx pgx.Tx, bookingID int64, kind string, adminID int64, params HandoverParams) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO handovers (booking_id, kind, odometer_km, fuel_level, notes, handled_by, deposit_amount, deposit_note)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		bookingID, kind, params.OdometerKM, params.FuelLevel, params.Notes, adminID, params.DepositAmount, params.DepositNote)
	return err
}

func changeStatus(ctx context.Context, tx pgx.Tx, bookingID int64, from, to string, adminID int64, note *string) error {
	if _, err := tx.Exec(ctx, `UPDATE bookings SET status = $2 WHERE id = $1`, bookingID, to); err != nil {
		return err
	}
	return insertEvent(ctx, tx, bookingID, from, to, adminID, note)
}

func insertEvent(ctx context.Context, tx pgx.Tx, bookingID int64, from, to string, actorID int64, note *string) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO booking_events (booking_id, from_status, to_status, actor_id, note) VALUES ($1, $2, $3, $4, $5)`,
		bookingID, from, to, actorID, note)
	return err
}

func driverLabel(ctx context.Context, tx pgx.Tx, driverID *int64) string {
	if driverID == nil {
		return "-"
	}
	var publicID string
	if err := tx.QueryRow(ctx, `SELECT public_id::text FROM drivers WHERE id = $1`, *driverID).Scan(&publicID); err != nil {
		return "-"
	}
	return publicID
}

func (r *Repository) SetPickupNote(ctx context.Context, publicID, path string) (*string, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	locked, err := lockBooking(ctx, tx, publicID)
	if err != nil {
		return nil, err
	}
	if locked.status != "confirmed" {
		return nil, ErrInvalidState
	}
	var previous *string
	if err := tx.QueryRow(ctx, `SELECT pickup_note_path FROM bookings WHERE id = $1`, locked.id).Scan(&previous); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE bookings SET pickup_note_path = $2 WHERE id = $1`, locked.id, path); err != nil {
		return nil, err
	}
	return previous, tx.Commit(ctx)
}

func (r *Repository) PickupNotePath(ctx context.Context, publicID string) (*string, error) {
	var path *string
	err := r.db.QueryRow(ctx, `SELECT pickup_note_path FROM bookings WHERE public_id = $1`, publicID).Scan(&path)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return path, err
}
