package booking

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/commission"
	"go-rent/api/internal/promotion"
)

const (
	holdMinutes    = 15
	maxActiveHolds = 3
	codeAlphabet   = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	codeLength     = 6
)

var (
	ErrNotFound          = errors.New("not found")
	ErrCarUnavailable    = errors.New("car unavailable")
	ErrDriverUnavailable = errors.New("driver unavailable")
	ErrHoldLimit         = errors.New("active hold limit reached")
	ErrInvalidState      = errors.New("invalid state")
	ErrStarted           = errors.New("rental already started")
	ErrEmailNotVerified  = errors.New("email not verified")
	ErrIdempotencyReuse  = errors.New("idempotency key reused with a different request")
)

type Booking struct {
	ID             int64           `json:"-"`
	PublicID       string          `json:"id"`
	Code           string          `json:"code"`
	Status         string          `json:"status"`
	CarID          string          `json:"car_id"`
	DriverID       *string         `json:"driver_id"`
	RentalType     string          `json:"rental_type"`
	StartDate      string          `json:"start_date"`
	EndDate        string          `json:"end_date"`
	Days           int             `json:"days"`
	DailyRate      int64           `json:"daily_rate"`
	DriverDailyFee int64           `json:"driver_daily_fee"`
	SubtotalAmount int64           `json:"subtotal_amount"`
	DiscountAmount int64           `json:"discount_amount"`
	TotalAmount    int64           `json:"total_amount"`
	Promotion      *PromotionBrief `json:"promotion"`
	Voucher        *PromotionBrief `json:"voucher"`
	VoucherAmount  int64           `json:"voucher_discount_amount"`
	HoldExpiresAt  *time.Time      `json:"hold_expires_at"`
	CreatedAt      time.Time       `json:"created_at"`
}

type PromotionBrief struct {
	Name string  `json:"name"`
	Code *string `json:"code"`
}

type CarBrief struct {
	Slug         string  `json:"slug"`
	Brand        string  `json:"brand"`
	Model        string  `json:"model"`
	ThumbnailURL *string `json:"thumbnail_url"`
}

type DriverBrief struct {
	FullName string `json:"full_name"`
	Phone    string `json:"phone"`
}

type PaymentBrief struct {
	OrderID      string `json:"order_id"`
	Status       string `json:"status"`
	GrossAmount  int64  `json:"gross_amount"`
	RefundAmount int64  `json:"refund_amount"`
}

type Event struct {
	FromStatus *string   `json:"from_status"`
	ToStatus   string    `json:"to_status"`
	Note       *string   `json:"note"`
	CreatedAt  time.Time `json:"created_at"`
}

type ListItem struct {
	Booking
	Car CarBrief `json:"car"`
}

type Detail struct {
	Booking
	Car     CarBrief      `json:"car"`
	Driver  *DriverBrief  `json:"driver"`
	Payment *PaymentBrief `json:"payment"`
	Events  []Event       `json:"events"`
}

type CancelResult struct {
	Booking
	RefundAmount int64 `json:"refund_amount"`
}

type CreateParams struct {
	UserID         int64
	CarPublicID    string
	RentalType     string
	Start          time.Time
	End            time.Time
	IdempotencyKey string
	HoldMinutes    int
	CodePrefix     string
	VoucherCode    string
}

type Repository struct {
	db *pgxpool.Pool
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type bookingRow struct {
	Booking
	start       time.Time
	end         time.Time
	promoName   *string
	promoCode   *string
	voucherName *string
	voucherCode *string
}

const carThumbnail = `(SELECT cp.url FROM car_photos cp WHERE cp.car_id = c.id ORDER BY cp.position, cp.id LIMIT 1)`

const bookingColumns = `b.id, b.public_id::text, b.code, b.status,
	(SELECT public_id::text FROM cars WHERE id = b.car_id),
	(SELECT public_id::text FROM drivers WHERE id = b.driver_id), b.rental_type,
	lower(b.period), upper(b.period), b.days, b.daily_rate, b.driver_daily_fee,
	b.subtotal_amount, b.discount_amount, b.total_amount, b.hold_expires_at, b.created_at,
	(SELECT p.name FROM promotions p WHERE p.id = b.promotion_id), (SELECT p.code FROM promotions p WHERE p.id = b.promotion_id),
	(SELECT p.name FROM promotions p WHERE p.id = b.voucher_id), (SELECT p.code FROM promotions p WHERE p.id = b.voucher_id), b.voucher_discount`

const expireStaleHolds = `WITH expired AS (
		UPDATE bookings SET status = 'expired'
		WHERE status = 'held' AND hold_expires_at <= now() AND (car_id = $1 OR driver_id = $2)
		RETURNING id)
	INSERT INTO booking_events (booking_id, from_status, to_status, note)
	SELECT id, 'held', 'expired', 'hold expired' FROM expired`

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(ctx context.Context, params CreateParams) (Booking, bool, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Booking{}, false, err
	}
	defer tx.Rollback(ctx)

	var verified bool
	if err := tx.QueryRow(ctx, `SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1 FOR UPDATE`, params.UserID).Scan(&verified); err != nil {
		return Booking{}, false, err
	}
	if !verified {
		return Booking{}, false, ErrEmailNotVerified
	}
	if params.IdempotencyKey != "" {
		replayed, found, err := findReplay(ctx, tx, params)
		if err != nil || found {
			return replayed, found, err
		}
	}

	var carID, dailyRate, driverFee, withDriverRate int64
	err = tx.QueryRow(ctx,
		`SELECT id, daily_rate, driver_daily_fee, COALESCE(with_driver_daily_rate, daily_rate + driver_daily_fee) FROM cars WHERE public_id = $1 AND status = 'active' FOR UPDATE`,
		params.CarPublicID).Scan(&carID, &dailyRate, &driverFee, &withDriverRate)
	if errors.Is(err, pgx.ErrNoRows) {
		return Booking{}, false, ErrNotFound
	}
	if err != nil {
		return Booking{}, false, err
	}

	var activeHolds int
	err = tx.QueryRow(ctx,
		`SELECT count(*) FROM bookings WHERE user_id = $1 AND status = 'held' AND hold_expires_at > now()`,
		params.UserID).Scan(&activeHolds)
	if err != nil {
		return Booking{}, false, err
	}
	if activeHolds >= maxActiveHolds {
		return Booking{}, false, ErrHoldLimit
	}

	var underMaintenance bool
	err = tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM maintenance_blocks WHERE car_id = $1 AND period && `+periodAt(2, 3)+`)`,
		carID, params.Start, params.End).Scan(&underMaintenance)
	if err != nil {
		return Booking{}, false, err
	}
	if underMaintenance {
		return Booking{}, false, ErrCarUnavailable
	}

	var driverID *int64
	var chargedDriverFee int64
	if params.RentalType == "with_driver" {
		id, err := pickDriver(ctx, tx, params.Start, params.End)
		if err != nil {
			return Booking{}, false, err
		}
		driverID = &id
		if withDriverRate >= dailyRate {
			chargedDriverFee = withDriverRate - dailyRate
		} else {
			dailyRate = withDriverRate
			chargedDriverFee = 0
		}
	}

	if _, err := tx.Exec(ctx, expireStaleHolds, carID, driverID); err != nil {
		return Booking{}, false, err
	}

	days := int(params.End.Sub(params.Start).Hours() / 24)
	subtotal := int64(days) * (dailyRate + chargedDriverFee)
	chosen, err := promotion.Choose(ctx, tx, promotion.ChooseInput{CarID: carID, Days: days, Subtotal: subtotal, Code: params.VoucherCode, Lock: true})
	if err != nil {
		return Booking{}, false, err
	}
	var promotionID, voucherID *int64
	var discount, voucherDiscount int64
	if chosen != nil {
		promotionID, discount = &chosen.ID, chosen.Discount
		if chosen.Voucher != nil {
			voucherID, voucherDiscount = &chosen.Voucher.ID, chosen.Voucher.Discount
		}
	}

	var bookingID int64
	err = tx.QueryRow(ctx,
		`INSERT INTO bookings (code, user_id, car_id, driver_id, rental_type, period, daily_rate, driver_daily_fee, hold_expires_at, promotion_id, discount_amount, voucher_id, voucher_discount)
		 VALUES ($1, $2, $3, $4, $5, `+periodAt(6, 7)+`, $8, $9, now() + make_interval(mins => $10), $11, $12, $13, $14)
		 RETURNING id`,
		newCode(codePrefixFor(params)), params.UserID, carID, driverID, params.RentalType,
		params.Start, params.End, dailyRate, chargedDriverFee, holdMinutesFor(params), promotionID, discount, voucherID, voucherDiscount).Scan(&bookingID)
	if err != nil {
		return Booking{}, false, mapExclusionError(err)
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO booking_events (booking_id, from_status, to_status, actor_id) VALUES ($1, NULL, 'held', $2)`,
		bookingID, params.UserID)
	if err != nil {
		return Booking{}, false, err
	}

	created, err := queryBooking(ctx, tx, bookingID)
	if err != nil {
		return Booking{}, false, err
	}
	if params.IdempotencyKey != "" {
		_, err = tx.Exec(ctx,
			`INSERT INTO idempotency_keys (user_id, key, request_hash, booking_id) VALUES ($1, $2, $3, $4)`,
			params.UserID, params.IdempotencyKey, requestHash(params), bookingID)
		if err != nil {
			return Booking{}, false, err
		}
	}
	return created, false, tx.Commit(ctx)
}

func (r *Repository) ListForUser(ctx context.Context, userID int64, status *string, limit, offset int) ([]ListItem, int, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+bookingColumns+`, c.slug, c.brand, c.model, `+carThumbnail+`, count(*) OVER()
		 FROM bookings b JOIN cars c ON c.id = b.car_id
		 WHERE b.user_id = $1 AND ($2::text IS NULL OR b.status = $2)
		 ORDER BY b.created_at DESC, b.id DESC
		 LIMIT $3 OFFSET $4`, userID, status, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []ListItem{}
	total := 0
	for rows.Next() {
		var row bookingRow
		var item ListItem
		dests := append(row.dests(), &item.Car.Slug, &item.Car.Brand, &item.Car.Model, &item.Car.ThumbnailURL, &total)
		if err := rows.Scan(dests...); err != nil {
			return nil, 0, err
		}
		item.Booking = row.booking()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(items) == 0 && offset > 0 {
		err = r.db.QueryRow(ctx,
			`SELECT count(*) FROM bookings WHERE user_id = $1 AND ($2::text IS NULL OR status = $2)`,
			userID, status).Scan(&total)
	}
	return items, total, err
}

func (r *Repository) FindForUser(ctx context.Context, publicID string, userID int64) (Detail, error) {
	var row bookingRow
	var detail Detail
	var driverName, driverPhone *string
	dests := append(row.dests(), &detail.Car.Slug, &detail.Car.Brand, &detail.Car.Model, &detail.Car.ThumbnailURL, &driverName, &driverPhone)
	err := r.db.QueryRow(ctx,
		`SELECT `+bookingColumns+`, c.slug, c.brand, c.model, `+carThumbnail+`, d.full_name, d.phone
		 FROM bookings b
		 JOIN cars c ON c.id = b.car_id
		 LEFT JOIN drivers d ON d.id = b.driver_id
		 WHERE b.public_id = $1 AND b.user_id = $2`, publicID, userID).Scan(dests...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	detail.Booking = row.booking()
	if driverName != nil && driverVisible(detail.Status) {
		detail.Driver = &DriverBrief{FullName: *driverName, Phone: *driverPhone}
	}

	var payment PaymentBrief
	err = r.db.QueryRow(ctx,
		`SELECT order_id, status, gross_amount, refund_amount FROM payments
		 WHERE booking_id = $1 ORDER BY id DESC LIMIT 1`, row.ID).
		Scan(&payment.OrderID, &payment.Status, &payment.GrossAmount, &payment.RefundAmount)
	if err == nil {
		detail.Payment = &payment
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, err
	}

	rows, err := r.db.Query(ctx,
		`SELECT from_status, to_status, note, created_at FROM booking_events
		 WHERE booking_id = $1 ORDER BY id`, row.ID)
	if err != nil {
		return Detail{}, err
	}
	defer rows.Close()

	detail.Events = []Event{}
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.FromStatus, &event.ToStatus, &event.Note, &event.CreatedAt); err != nil {
			return Detail{}, err
		}
		detail.Events = append(detail.Events, event)
	}
	return detail, rows.Err()
}

func (r *Repository) Cancel(ctx context.Context, publicID string, userID int64, today time.Time, rules Rules) (CancelResult, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return CancelResult{}, err
	}
	defer tx.Rollback(ctx)

	var id int64
	var status string
	var start time.Time
	err = tx.QueryRow(ctx,
		`SELECT id, status, lower(period) FROM bookings WHERE public_id = $1 AND user_id = $2 FOR UPDATE`,
		publicID, userID).Scan(&id, &status, &start)
	if errors.Is(err, pgx.ErrNoRows) {
		return CancelResult{}, ErrNotFound
	}
	if err != nil {
		return CancelResult{}, err
	}

	var refund int64
	switch status {
	case "held":
	case "confirmed":
		if !today.Before(start) {
			return CancelResult{}, ErrStarted
		}
		refund, err = refundPaidPayment(ctx, tx, id, rules.RefundPercent(int(start.Sub(today).Hours()/24)))
		if err != nil {
			return CancelResult{}, err
		}
	default:
		return CancelResult{}, ErrInvalidState
	}

	_, err = tx.Exec(ctx,
		`UPDATE bookings SET status = 'cancelled', cancelled_at = now(), cancelled_by = $2 WHERE id = $1`,
		id, userID)
	if err != nil {
		return CancelResult{}, err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO booking_events (booking_id, from_status, to_status, actor_id) VALUES ($1, $2, 'cancelled', $3)`,
		id, status, userID)
	if err != nil {
		return CancelResult{}, err
	}

	cancelled, err := queryBooking(ctx, tx, id)
	if err != nil {
		return CancelResult{}, err
	}
	return CancelResult{Booking: cancelled, RefundAmount: refund}, tx.Commit(ctx)
}

func (row *bookingRow) dests() []any {
	return []any{&row.ID, &row.PublicID, &row.Code, &row.Status, &row.CarID, &row.DriverID, &row.RentalType,
		&row.start, &row.end, &row.Days, &row.DailyRate, &row.DriverDailyFee,
		&row.SubtotalAmount, &row.DiscountAmount, &row.TotalAmount, &row.HoldExpiresAt, &row.CreatedAt, &row.promoName, &row.promoCode, &row.voucherName, &row.voucherCode, &row.VoucherAmount}
}

func (row *bookingRow) booking() Booking {
	row.StartDate = row.start.Format(time.DateOnly)
	row.EndDate = row.end.Format(time.DateOnly)
	row.Promotion = nil
	row.Voucher = nil
	if row.voucherName != nil {
		row.Voucher = &PromotionBrief{Name: *row.voucherName, Code: row.voucherCode}
	}
	if row.promoName != nil {
		row.Promotion = &PromotionBrief{Name: *row.promoName, Code: row.promoCode}
	}
	return row.Booking
}

func queryBooking(ctx context.Context, q rowQuerier, id int64) (Booking, error) {
	var row bookingRow
	err := q.QueryRow(ctx, `SELECT `+bookingColumns+` FROM bookings b WHERE b.id = $1`, id).Scan(row.dests()...)
	if err != nil {
		return Booking{}, err
	}
	return row.booking(), nil
}

func pickDriver(ctx context.Context, tx pgx.Tx, start, end time.Time) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx,
		`SELECT d.id FROM drivers d
		 WHERE d.status = 'active' AND d.complete
		   AND NOT EXISTS (
		       SELECT 1 FROM bookings b
		       WHERE b.driver_id = d.id AND b.period && `+periodAt(1, 2)+`
		         AND (b.status IN ('confirmed', 'picked_up')
		              OR (b.status = 'held' AND b.hold_expires_at > now())))
		   AND NOT EXISTS (
		       SELECT 1 FROM driver_blocks k
		       WHERE k.driver_id = d.id AND k.period && `+periodAt(1, 2)+`)
		 ORDER BY d.id
		 LIMIT 1
		 FOR UPDATE OF d SKIP LOCKED`, start, end).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrDriverUnavailable
	}
	return id, err
}

func refundPaidPayment(ctx context.Context, tx pgx.Tx, bookingID int64, percent int) (int64, error) {
	var paymentID, gross int64
	err := tx.QueryRow(ctx,
		`SELECT id, gross_amount FROM payments WHERE booking_id = $1 AND status = 'paid'
		 ORDER BY id DESC LIMIT 1 FOR UPDATE`, bookingID).Scan(&paymentID, &gross)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	refund := gross * int64(percent) / 100
	_, err = tx.Exec(ctx,
		`UPDATE payments SET status = 'refunded', refund_amount = $2 WHERE id = $1`, paymentID, refund)
	if err != nil {
		return 0, err
	}
	return refund, commission.Reverse(ctx, tx, paymentID, refund)
}

func mapExclusionError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23P01" {
		return err
	}
	if pgErr.ConstraintName == "bookings_driver_no_overlap" {
		return ErrDriverUnavailable
	}
	return ErrCarUnavailable
}

func driverVisible(status string) bool {
	switch status {
	case "confirmed", "picked_up", "returned", "completed":
		return true
	}
	return false
}

func newCode(prefix string) string {
	raw := make([]byte, codeLength)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	for i, value := range raw {
		raw[i] = codeAlphabet[int(value)%len(codeAlphabet)]
	}
	return prefix + "-" + todayWIB().Format("20060102") + "-" + string(raw)
}

func periodAt(startParam, endParam int) string {
	return fmt.Sprintf("daterange($%d::date, $%d::date, '[)')", startParam, endParam)
}

func findReplay(ctx context.Context, tx pgx.Tx, params CreateParams) (Booking, bool, error) {
	var bookingID int64
	var storedHash string
	err := tx.QueryRow(ctx,
		`SELECT booking_id, request_hash FROM idempotency_keys WHERE user_id = $1 AND key = $2`,
		params.UserID, params.IdempotencyKey).Scan(&bookingID, &storedHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Booking{}, false, nil
	}
	if err != nil {
		return Booking{}, false, err
	}
	if storedHash != requestHash(params) {
		return Booking{}, false, ErrIdempotencyReuse
	}
	replayed, err := queryBooking(ctx, tx, bookingID)
	return replayed, true, err
}

func requestHash(params CreateParams) string {
	raw := fmt.Sprintf("%s|%s|%s|%s", params.CarPublicID, params.RentalType, params.Start.Format(time.DateOnly), params.End.Format(time.DateOnly))
	if params.VoucherCode != "" {
		raw += "|" + strings.ToLower(params.VoucherCode)
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (r *Repository) PurgeIdempotencyKeys(ctx context.Context, olderThan time.Duration) (int, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM idempotency_keys WHERE created_at < now() - make_interval(secs => $1)`, olderThan.Seconds())
	return int(tag.RowsAffected()), err
}

func holdMinutesFor(params CreateParams) int {
	if params.HoldMinutes == 0 {
		return holdMinutes
	}
	return params.HoldMinutes
}

func codePrefixFor(params CreateParams) string {
	if params.CodePrefix == "" {
		return defaultCodePrefix
	}
	return params.CodePrefix
}
