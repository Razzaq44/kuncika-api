package payment

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/commission"
)

const minExpiryMinutes = 1

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidState = errors.New("invalid state")
	ErrHoldExpired  = errors.New("hold expired")
)

type Order struct {
	OrderID       string
	GrossAmount   int64
	ExpiryMinutes int
	StartTime     time.Time
	CustomerName  string
	CustomerEmail string
	CustomerPhone string
}

type PayResult struct {
	OrderID     string    `json:"order_id"`
	SnapToken   string    `json:"snap_token"`
	RedirectURL string    `json:"redirect_url"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type Notification struct {
	OrderID           string `json:"order_id"`
	StatusCode        string `json:"status_code"`
	GrossAmount       string `json:"gross_amount"`
	SignatureKey      string `json:"signature_key"`
	TransactionStatus string `json:"transaction_status"`
	FraudStatus       string `json:"fraud_status"`
	PaymentType       string `json:"payment_type"`
}

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Pay(ctx context.Context, bookingPublicID string, userID int64, createSnap func(context.Context, Order) (SnapResponse, error)) (PayResult, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return PayResult{}, err
	}
	defer tx.Rollback(ctx)

	var bookingID int64
	var code, status, name, email string
	var phone *string
	var total int64
	var holdExpiresAt *time.Time
	var remainingSeconds *float64
	err = tx.QueryRow(ctx,
		`SELECT b.id, b.code, b.status, b.total_amount, b.hold_expires_at,
		        extract(epoch FROM (b.hold_expires_at - now()))::float8,
		        u.full_name, u.email, u.phone
		 FROM bookings b JOIN users u ON u.id = b.user_id
		 WHERE b.public_id = $1 AND b.user_id = $2
		 FOR UPDATE OF b`, bookingPublicID, userID).
		Scan(&bookingID, &code, &status, &total, &holdExpiresAt, &remainingSeconds, &name, &email, &phone)
	if errors.Is(err, pgx.ErrNoRows) {
		return PayResult{}, ErrNotFound
	}
	if err != nil {
		return PayResult{}, err
	}
	if status != "held" || total <= 0 {
		return PayResult{}, ErrInvalidState
	}
	if *remainingSeconds < float64(minExpiryMinutes*60) {
		return PayResult{}, ErrHoldExpired
	}

	var existing PayResult
	err = tx.QueryRow(ctx,
		`SELECT order_id, snap_token, redirect_url, expires_at FROM payments
		 WHERE booking_id = $1 AND status = 'pending' AND snap_token IS NOT NULL AND expires_at > now()
		 ORDER BY id DESC LIMIT 1`, bookingID).
		Scan(&existing.OrderID, &existing.SnapToken, &existing.RedirectURL, &existing.ExpiresAt)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return PayResult{}, err
	}

	var attempt int
	if err := tx.QueryRow(ctx, `SELECT count(*) + 1 FROM payments WHERE booking_id = $1`, bookingID).Scan(&attempt); err != nil {
		return PayResult{}, err
	}
	order := Order{
		OrderID:       orderID(code, attempt),
		GrossAmount:   total,
		ExpiryMinutes: int(*remainingSeconds / 60),
		StartTime:     time.Now(),
		CustomerName:  name,
		CustomerEmail: email,
	}
	if phone != nil {
		order.CustomerPhone = *phone
	}
	snap, err := createSnap(ctx, order)
	if err != nil {
		return PayResult{}, err
	}

	result := PayResult{OrderID: order.OrderID, SnapToken: snap.Token, RedirectURL: snap.RedirectURL, ExpiresAt: *holdExpiresAt}
	_, err = tx.Exec(ctx,
		`INSERT INTO payments (booking_id, order_id, snap_token, redirect_url, gross_amount, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		bookingID, result.OrderID, result.SnapToken, result.RedirectURL, total, result.ExpiresAt)
	if err != nil {
		return PayResult{}, err
	}
	return result, tx.Commit(ctx)
}

func (r *Repository) Apply(ctx context.Context, notification Notification, raw []byte, target string, rule commission.Rule) (int64, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	inserted, err := tx.Exec(ctx,
		`INSERT INTO payment_notifications (order_id, transaction_status, status_code, payload)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (order_id, transaction_status, status_code) DO NOTHING`,
		notification.OrderID, notification.TransactionStatus, notification.StatusCode, string(raw))
	if err != nil {
		return 0, err
	}
	if inserted.RowsAffected() == 0 {
		return 0, nil
	}

	var bookingID int64
	err = tx.QueryRow(ctx, `SELECT booking_id FROM payments WHERE order_id = $1`, notification.OrderID).Scan(&bookingID)
	if errors.Is(err, pgx.ErrNoRows) {
		log.Printf("midtrans notification for unknown order %s ignored", notification.OrderID)
		return 0, tx.Commit(ctx)
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM bookings WHERE id = $1 FOR UPDATE`, bookingID); err != nil {
		return 0, err
	}

	var paymentID, gross int64
	var current string
	err = tx.QueryRow(ctx,
		`SELECT id, gross_amount, status FROM payments WHERE order_id = $1 FOR UPDATE`,
		notification.OrderID).Scan(&paymentID, &gross, &current)
	if err != nil {
		return 0, err
	}

	amount, ok := parseRupiah(notification.GrossAmount)
	if !ok || amount != gross {
		log.Printf("midtrans notification for %s ignored: gross_amount %q does not match %d", notification.OrderID, notification.GrossAmount, gross)
		return 0, tx.Commit(ctx)
	}
	if target == "" || current != "pending" {
		return 0, tx.Commit(ctx)
	}

	_, err = tx.Exec(ctx,
		`UPDATE payments SET status = $2, payment_type = NULLIF($3, ''),
		        paid_at = CASE WHEN $2::text = 'paid' THEN now() END
		 WHERE id = $1`, paymentID, target, notification.PaymentType)
	if err != nil {
		return 0, err
	}
	var confirmedID int64
	if target == "paid" {
		if err := commission.Accrue(ctx, tx, paymentID, rule); err != nil {
			return 0, err
		}
		confirmed, err := confirmBooking(ctx, tx, bookingID)
		if err != nil {
			return 0, err
		}
		if confirmed {
			confirmedID = bookingID
		}
	}
	return confirmedID, tx.Commit(ctx)
}

func confirmBooking(ctx context.Context, tx pgx.Tx, bookingID int64) (bool, error) {
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM bookings WHERE id = $1 FOR UPDATE`, bookingID).Scan(&status); err != nil {
		return false, err
	}

	switch status {
	case "held":
		if err := setConfirmed(ctx, tx, bookingID); err != nil {
			return false, err
		}
		return true, recordEvent(ctx, tx, bookingID, "held", "confirmed", "payment received")
	case "expired":
		reconfirmed, err := tryReconfirm(ctx, tx, bookingID)
		if err != nil {
			return false, err
		}
		if reconfirmed {
			return true, recordEvent(ctx, tx, bookingID, "expired", "confirmed", "payment received after the hold expired; the schedule was still free")
		}
		return false, recordEvent(ctx, tx, bookingID, "expired", "expired", "payment received after the hold expired and the schedule was taken; manual refund needed")
	default:
		return false, recordEvent(ctx, tx, bookingID, status, status, "payment received on a booking with status "+status+"; needs review")
	}
}

func tryReconfirm(ctx context.Context, tx pgx.Tx, bookingID int64) (bool, error) {
	savepoint, err := tx.Begin(ctx)
	if err != nil {
		return false, err
	}
	if err := setConfirmed(ctx, savepoint, bookingID); err != nil {
		if rollbackErr := savepoint.Rollback(ctx); rollbackErr != nil {
			return false, rollbackErr
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
			return false, nil
		}
		return false, err
	}
	return true, savepoint.Commit(ctx)
}

func setConfirmed(ctx context.Context, tx pgx.Tx, bookingID int64) error {
	_, err := tx.Exec(ctx,
		`UPDATE bookings SET status = 'confirmed', hold_expires_at = NULL WHERE id = $1`, bookingID)
	return err
}

func recordEvent(ctx context.Context, tx pgx.Tx, bookingID int64, from, to, note string) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO booking_events (booking_id, from_status, to_status, note) VALUES ($1, $2, $3, $4)`,
		bookingID, from, to, note)
	return err
}

func (r *Repository) NotificationState(ctx context.Context, notification Notification) (known bool, seen bool, err error) {
	err = r.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM payments WHERE order_id = $1),
		        EXISTS (SELECT 1 FROM payment_notifications
		                WHERE order_id = $1 AND transaction_status = $2 AND status_code = $3)`,
		notification.OrderID, notification.TransactionStatus, notification.StatusCode).Scan(&known, &seen)
	return known, seen, err
}

func (r *Repository) PendingOrderIDs(ctx context.Context, bookingID int64) ([]string, error) {
	rows, err := r.db.Query(ctx, `SELECT order_id FROM payments WHERE booking_id = $1 AND status = 'pending' ORDER BY id`, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orderIDs := []string{}
	for rows.Next() {
		var orderID string
		if err := rows.Scan(&orderID); err != nil {
			return nil, err
		}
		orderIDs = append(orderIDs, orderID)
	}
	return orderIDs, rows.Err()
}
