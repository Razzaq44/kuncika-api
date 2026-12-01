package commission

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrNothingToBill = errors.New("nothing to bill")
	ErrInvalidState  = errors.New("invalid state")
)

type Preview struct {
	PeriodStart        *string `json:"period_start"`
	PeriodEnd          string  `json:"period_end"`
	BaseAmount         int64   `json:"base_amount"`
	CommissionAmount   int64   `json:"commission_amount"`
	MdrAmount          int64   `json:"mdr_amount"`
	OperatorAmount     int64   `json:"operator_amount"`
	AccruedCommission  int64   `json:"accrued_commission"`
	ReversedCommission int64   `json:"reversed_commission"`
	Entries            int     `json:"entries"`
}

type Statement struct {
	ID                 string     `json:"id"`
	Number             string     `json:"number"`
	Status             string     `json:"status"`
	PeriodStart        string     `json:"period_start"`
	PeriodEnd          string     `json:"period_end"`
	BaseAmount         int64      `json:"base_amount"`
	CommissionAmount   int64      `json:"commission_amount"`
	MdrAmount          int64      `json:"mdr_amount"`
	OperatorAmount     int64      `json:"operator_amount"`
	AccruedCommission  int64      `json:"accrued_commission"`
	ReversedCommission int64      `json:"reversed_commission"`
	Entries            int        `json:"entries"`
	IssuedAt           time.Time  `json:"issued_at"`
	DueDate            string     `json:"due_date"`
	Overdue            bool       `json:"overdue"`
	PaidAt             *time.Time `json:"paid_at"`
	PaymentReference   *string    `json:"payment_reference"`
	VoidedAt           *time.Time `json:"voided_at"`
	VoidReason         *string    `json:"void_reason"`

	periodStart, periodEnd, dueDate time.Time
}

type unbilledEntry struct {
	id         int64
	kind       string
	base       int64
	commission int64
	mdr        int64
	day        time.Time
}

const statementColumns = `s.public_id::text, s.number, s.status, s.period_start, s.period_end, s.base_amount, s.commission_amount, s.mdr_amount,
	s.accrued_commission, s.reversed_commission, s.entries, s.issued_at, s.due_date, s.paid_at, s.payment_reference,
	s.voided_at, s.void_reason, (s.status = 'issued' AND s.due_date < (now() AT TIME ZONE 'Asia/Jakarta')::date)`

const unbilledBefore = `e.statement_id IS NULL AND (e.created_at AT TIME ZONE 'Asia/Jakarta')::date < $1::date`

func (r *Repository) Preview(ctx context.Context, periodEnd time.Time) (Preview, error) {
	rows, err := r.db.Query(ctx,
		`SELECT e.id, e.kind, e.base_amount, e.commission_amount, e.mdr_amount, (e.created_at AT TIME ZONE 'Asia/Jakarta')::date
		 FROM commission_entries e WHERE `+unbilledBefore, periodEnd)
	if err != nil {
		return Preview{}, err
	}
	entries, err := collectUnbilled(rows)
	if err != nil {
		return Preview{}, err
	}
	totals := totalsOf(entries)
	preview := Preview{
		PeriodEnd: periodEnd.Format(time.DateOnly), BaseAmount: totals.base, CommissionAmount: totals.commission, MdrAmount: totals.mdr,
		OperatorAmount: totals.base - totals.mdr - totals.commission, AccruedCommission: totals.accrued,
		ReversedCommission: totals.reversed, Entries: len(entries),
	}
	if len(entries) > 0 {
		start := totals.start.Format(time.DateOnly)
		preview.PeriodStart = &start
	}
	return preview, nil
}

func (r *Repository) Issue(ctx context.Context, actorID int64, periodEnd, dueDate time.Time) (Statement, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Statement{}, err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('commission_statements'))`); err != nil {
		return Statement{}, err
	}
	rows, err := tx.Query(ctx,
		`SELECT e.id, e.kind, e.base_amount, e.commission_amount, e.mdr_amount, (e.created_at AT TIME ZONE 'Asia/Jakarta')::date
		 FROM commission_entries e WHERE `+unbilledBefore+` ORDER BY e.id FOR UPDATE`, periodEnd)
	if err != nil {
		return Statement{}, err
	}
	entries, err := collectUnbilled(rows)
	if err != nil {
		return Statement{}, err
	}
	if len(entries) == 0 {
		return Statement{}, ErrNothingToBill
	}
	totals := totalsOf(entries)

	var id int64
	if err := tx.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('commission_statements', 'id'))`).Scan(&id); err != nil {
		return Statement{}, err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO commission_statements (id, number, status, period_start, period_end, base_amount, commission_amount, mdr_amount,
		        accrued_commission, reversed_commission, entries, issued_by, due_date)
		 VALUES ($1, $2, 'issued', $3, $4, $5, $6, $12, $7, $8, $9, $10, $11)`,
		id, fmt.Sprintf("CS-%05d", id), totals.start, periodEnd, totals.base, totals.commission,
		totals.accrued, totals.reversed, len(entries), actorID, dueDate, totals.mdr)
	if err != nil {
		return Statement{}, err
	}
	ids := make([]int64, len(entries))
	for index, entry := range entries {
		ids[index] = entry.id
	}
	if _, err := tx.Exec(ctx, `UPDATE commission_entries SET statement_id = $1 WHERE id = ANY($2)`, id, ids); err != nil {
		return Statement{}, err
	}
	statement, err := scanStatement(tx.QueryRow(ctx, `SELECT `+statementColumns+` FROM commission_statements s WHERE s.id = $1`, id))
	if err != nil {
		return Statement{}, err
	}
	return statement, tx.Commit(ctx)
}

func (r *Repository) MarkPaid(ctx context.Context, actorID int64, publicID string, reference *string) (Statement, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Statement{}, err
	}
	defer tx.Rollback(ctx)

	id, err := lockIssued(ctx, tx, publicID)
	if err != nil {
		return Statement{}, err
	}
	_, err = tx.Exec(ctx,
		`UPDATE commission_statements SET status = 'paid', paid_by = $2, paid_at = now(), payment_reference = $3 WHERE id = $1`,
		id, actorID, reference)
	if err != nil {
		return Statement{}, err
	}
	statement, err := scanStatement(tx.QueryRow(ctx, `SELECT `+statementColumns+` FROM commission_statements s WHERE s.id = $1`, id))
	if err != nil {
		return Statement{}, err
	}
	return statement, tx.Commit(ctx)
}

func (r *Repository) Void(ctx context.Context, actorID int64, publicID string, reason *string) (Statement, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Statement{}, err
	}
	defer tx.Rollback(ctx)

	id, err := lockIssued(ctx, tx, publicID)
	if err != nil {
		return Statement{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE commission_entries SET statement_id = NULL WHERE statement_id = $1`, id); err != nil {
		return Statement{}, err
	}
	_, err = tx.Exec(ctx,
		`UPDATE commission_statements SET status = 'void', voided_by = $2, voided_at = now(), void_reason = $3 WHERE id = $1`,
		id, actorID, reason)
	if err != nil {
		return Statement{}, err
	}
	statement, err := scanStatement(tx.QueryRow(ctx, `SELECT `+statementColumns+` FROM commission_statements s WHERE s.id = $1`, id))
	if err != nil {
		return Statement{}, err
	}
	return statement, tx.Commit(ctx)
}

func (r *Repository) FindStatement(ctx context.Context, publicID string) (Statement, error) {
	statement, err := scanStatement(r.db.QueryRow(ctx, `SELECT `+statementColumns+` FROM commission_statements s WHERE s.public_id = $1`, publicID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Statement{}, ErrNotFound
	}
	return statement, err
}

func (r *Repository) Statements(ctx context.Context, status *string, limit, offset int) ([]Statement, int, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+statementColumns+`, count(*) OVER()
		 FROM commission_statements s WHERE ($1::text IS NULL OR s.status = $1)
		 ORDER BY s.issued_at DESC, s.id DESC LIMIT $2 OFFSET $3`, status, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	statements := []Statement{}
	total := 0
	for rows.Next() {
		var statement Statement
		if err := rows.Scan(&statement.ID, &statement.Number, &statement.Status, &statement.periodStart, &statement.periodEnd,
			&statement.BaseAmount, &statement.CommissionAmount, &statement.MdrAmount, &statement.AccruedCommission, &statement.ReversedCommission,
			&statement.Entries, &statement.IssuedAt, &statement.dueDate, &statement.PaidAt, &statement.PaymentReference,
			&statement.VoidedAt, &statement.VoidReason, &statement.Overdue, &total); err != nil {
			return nil, 0, err
		}
		statement.finish()
		statements = append(statements, statement)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(statements) == 0 && offset > 0 {
		err = r.db.QueryRow(ctx, `SELECT count(*)::int FROM commission_statements s WHERE ($1::text IS NULL OR s.status = $1)`, status).Scan(&total)
	}
	return statements, total, err
}

func (r *Repository) StatementEntries(ctx context.Context, publicID string, limit, offset int) ([]Entry, int, error) {
	var statementID int64
	err := r.db.QueryRow(ctx, `SELECT id FROM commission_statements WHERE public_id = $1`, publicID).Scan(&statementID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT e.public_id::text, b.public_id::text, b.code, e.kind, e.base_amount, e.commission_amount,
		        e.base_amount - e.mdr_amount - e.commission_amount, e.mdr_amount, e.rate_bps, e.flat_fee, e.created_at, s.number, count(*) OVER()
		 FROM commission_entries e JOIN bookings b ON b.id = e.booking_id
		 JOIN commission_statements s ON s.id = e.statement_id
		 WHERE e.statement_id = $1
		 ORDER BY e.created_at, e.id LIMIT $2 OFFSET $3`, statementID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := []Entry{}
	total := 0
	for rows.Next() {
		var entry Entry
		if err := rows.Scan(&entry.ID, &entry.BookingID, &entry.BookingCode, &entry.Kind, &entry.BaseAmount,
			&entry.CommissionAmount, &entry.OperatorAmount, &entry.MdrAmount, &entry.RateBps, &entry.FlatFee, &entry.CreatedAt, &entry.Statement, &total); err != nil {
			return nil, 0, err
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(entries) == 0 && offset > 0 {
		err = r.db.QueryRow(ctx, `SELECT count(*)::int FROM commission_entries WHERE statement_id = $1`, statementID).Scan(&total)
	}
	return entries, total, err
}

func lockIssued(ctx context.Context, tx pgx.Tx, publicID string) (int64, error) {
	var id int64
	var status string
	err := tx.QueryRow(ctx, `SELECT id, status FROM commission_statements WHERE public_id = $1 FOR UPDATE`, publicID).Scan(&id, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if status != "issued" {
		return 0, ErrInvalidState
	}
	return id, nil
}

func collectUnbilled(rows pgx.Rows) ([]unbilledEntry, error) {
	defer rows.Close()
	entries := []unbilledEntry{}
	for rows.Next() {
		var entry unbilledEntry
		if err := rows.Scan(&entry.id, &entry.kind, &entry.base, &entry.commission, &entry.mdr, &entry.day); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

type unbilledTotals struct {
	start                                    time.Time
	base, commission, mdr, accrued, reversed int64
}

func totalsOf(entries []unbilledEntry) unbilledTotals {
	var totals unbilledTotals
	for index, entry := range entries {
		totals.base += entry.base
		totals.commission += entry.commission
		totals.mdr += entry.mdr
		if entry.kind == "accrual" {
			totals.accrued += entry.commission
		} else {
			totals.reversed -= entry.commission
		}
		if index == 0 || entry.day.Before(totals.start) {
			totals.start = entry.day
		}
	}
	return totals
}

func scanStatement(row pgx.Row) (Statement, error) {
	var statement Statement
	err := row.Scan(&statement.ID, &statement.Number, &statement.Status, &statement.periodStart, &statement.periodEnd,
		&statement.BaseAmount, &statement.CommissionAmount, &statement.MdrAmount, &statement.AccruedCommission, &statement.ReversedCommission,
		&statement.Entries, &statement.IssuedAt, &statement.dueDate, &statement.PaidAt, &statement.PaymentReference,
		&statement.VoidedAt, &statement.VoidReason, &statement.Overdue)
	statement.finish()
	return statement, err
}

func (s *Statement) finish() {
	s.PeriodStart = s.periodStart.Format(time.DateOnly)
	s.PeriodEnd = s.periodEnd.Format(time.DateOnly)
	s.DueDate = s.dueDate.Format(time.DateOnly)
	s.OperatorAmount = s.BaseAmount - s.MdrAmount - s.CommissionAmount
}
