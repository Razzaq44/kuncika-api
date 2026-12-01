package commission

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

const basisPoints = 10000

type Rule struct {
	RateBps int
	FlatFee int64
}

func Calculate(base int64, rule Rule) int64 {
	return min(base*int64(rule.RateBps)/basisPoints+rule.FlatFee, base)
}

func Accrue(ctx context.Context, tx pgx.Tx, paymentID int64, rule Rule) error {
	var bookingID, base int64
	var paymentType *string
	err := tx.QueryRow(ctx, `SELECT booking_id, gross_amount, payment_type FROM payments WHERE id = $1`, paymentID).Scan(&bookingID, &base, &paymentType)
	if err != nil {
		return err
	}
	mdrBps, commissionBps, err := ratesFor(ctx, tx, paymentType)
	if err != nil {
		return err
	}
	mdr := base * int64(mdrBps) / basisPoints
	if commissionBps != nil {
		rule.RateBps = *commissionBps
	}
	amount := Calculate(base-mdr, rule)
	if amount == 0 {
		return nil
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO commission_entries (booking_id, payment_id, kind, base_amount, commission_amount, rate_bps, flat_fee, mdr_bps, mdr_amount)
		 VALUES ($1, $2, 'accrual', $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (payment_id, kind) DO NOTHING`,
		bookingID, paymentID, base, amount, rule.RateBps, rule.FlatFee, mdrBps, mdr)
	return err
}

func Reverse(ctx context.Context, tx pgx.Tx, paymentID, refund int64) error {
	if refund <= 0 {
		return nil
	}
	var bookingID, base, amount, flatFee int64
	var rateBps int
	err := tx.QueryRow(ctx,
		`SELECT booking_id, base_amount, commission_amount, rate_bps, flat_fee
		 FROM commission_entries WHERE payment_id = $1 AND kind = 'accrual'`, paymentID).
		Scan(&bookingID, &base, &amount, &rateBps, &flatFee)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	reversedBase := min(refund, base)
	_, err = tx.Exec(ctx,
		`INSERT INTO commission_entries (booking_id, payment_id, kind, base_amount, commission_amount, rate_bps, flat_fee)
		 VALUES ($1, $2, 'reversal', $3, $4, $5, $6)
		 ON CONFLICT (payment_id, kind) DO NOTHING`,
		bookingID, paymentID, -reversedBase, -(amount * reversedBase / base), rateBps, flatFee)
	return err
}
