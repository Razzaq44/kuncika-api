package commission

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Summary struct {
	From               string `json:"from"`
	To                 string `json:"to"`
	BaseAmount         int64  `json:"base_amount"`
	CommissionAmount   int64  `json:"commission_amount"`
	MdrAmount          int64  `json:"mdr_amount"`
	OperatorAmount     int64  `json:"operator_amount"`
	AccruedCommission  int64  `json:"accrued_commission"`
	ReversedCommission int64  `json:"reversed_commission"`
	Entries            int    `json:"entries"`
}

type Entry struct {
	ID               string     `json:"id"`
	BookingID        string     `json:"booking_id"`
	BookingCode      string     `json:"booking_code"`
	Kind             string     `json:"kind"`
	BaseAmount       int64      `json:"base_amount"`
	CommissionAmount int64      `json:"commission_amount"`
	OperatorAmount   int64      `json:"operator_amount"`
	MdrAmount        int64      `json:"mdr_amount"`
	RateBps          int        `json:"rate_bps"`
	FlatFee          int64      `json:"flat_fee"`
	CreatedAt        time.Time  `json:"created_at"`
	Statement        *string    `json:"statement"`
	StatementID      *string    `json:"statement_id"`
	StatementStatus  *string    `json:"statement_status"`
	PaidAt           *time.Time `json:"paid_at"`
	PaymentReference *string    `json:"payment_reference"`
}

type Repository struct {
	db *pgxpool.Pool
}

const inRange = `(e.created_at AT TIME ZONE 'Asia/Jakarta')::date >= $1::date
	AND (e.created_at AT TIME ZONE 'Asia/Jakarta')::date < $2::date`

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Summary(ctx context.Context, from, to time.Time) (Summary, error) {
	summary := Summary{From: from.Format(time.DateOnly), To: to.Format(time.DateOnly)}
	err := r.db.QueryRow(ctx,
		`SELECT COALESCE(sum(e.base_amount), 0)::bigint,
		        COALESCE(sum(e.commission_amount), 0)::bigint,
		        COALESCE(sum(e.mdr_amount), 0)::bigint,
		        COALESCE(sum(e.commission_amount) FILTER (WHERE e.kind = 'accrual'), 0)::bigint,
		        COALESCE(-sum(e.commission_amount) FILTER (WHERE e.kind = 'reversal'), 0)::bigint,
		        count(*)::int
		 FROM commission_entries e WHERE `+inRange, from, to).
		Scan(&summary.BaseAmount, &summary.CommissionAmount, &summary.MdrAmount, &summary.AccruedCommission, &summary.ReversedCommission, &summary.Entries)
	summary.OperatorAmount = summary.BaseAmount - summary.MdrAmount - summary.CommissionAmount
	return summary, err
}

func (r *Repository) Entries(ctx context.Context, from, to time.Time, limit, offset int) ([]Entry, int, error) {
	rows, err := r.db.Query(ctx,
		`SELECT e.public_id::text, b.public_id::text, b.code, e.kind, e.base_amount, e.commission_amount,
		        e.base_amount - e.mdr_amount - e.commission_amount, e.mdr_amount, e.rate_bps, e.flat_fee, e.created_at,
		        s.number, s.public_id::text, s.status, s.paid_at, s.payment_reference, count(*) OVER()
		 FROM commission_entries e JOIN bookings b ON b.id = e.booking_id
		 LEFT JOIN commission_statements s ON s.id = e.statement_id
		 WHERE `+inRange+`
		 ORDER BY e.created_at, e.id
		 LIMIT $3 OFFSET $4`, from, to, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := []Entry{}
	total := 0
	for rows.Next() {
		var entry Entry
		if err := rows.Scan(&entry.ID, &entry.BookingID, &entry.BookingCode, &entry.Kind, &entry.BaseAmount,
			&entry.CommissionAmount, &entry.OperatorAmount, &entry.MdrAmount, &entry.RateBps, &entry.FlatFee, &entry.CreatedAt,
			&entry.Statement, &entry.StatementID, &entry.StatementStatus, &entry.PaidAt, &entry.PaymentReference, &total); err != nil {
			return nil, 0, err
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(entries) == 0 && offset > 0 {
		total, err = r.countEntries(ctx, from, to)
	}
	return entries, total, err
}

func (r *Repository) countEntries(ctx context.Context, from, to time.Time) (int, error) {
	var total int
	err := r.db.QueryRow(ctx, `SELECT count(*)::int FROM commission_entries e WHERE `+inRange, from, to).Scan(&total)
	return total, err
}
