package promotion

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	TypePercent = "percent"
	TypeFixed   = "fixed"
)

const redeemedNow = `(SELECT count(*) FROM bookings rb
	    WHERE (rb.promotion_id = p.id OR rb.voucher_id = p.id) AND rb.status NOT IN ('cancelled', 'expired')
	      AND NOT (rb.status = 'held' AND rb.hold_expires_at <= now()))`

const ActiveNow = `p.status = 'active' AND p.starts_at <= now() AND (p.ends_at IS NULL OR p.ends_at > now())
	AND (p.max_redemptions IS NULL OR ` + redeemedNow + ` < p.max_redemptions)`

const LeftNow = `(CASE WHEN p.max_redemptions IS NULL THEN NULL ELSE p.max_redemptions - ` + redeemedNow + ` END)`

const AppliesToCar = `(p.scope = 'all'
	OR (p.scope = 'selected' AND (c.category = ANY(p.categories)
	    OR EXISTS (SELECT 1 FROM promotion_cars pc WHERE pc.promotion_id = p.id AND pc.car_id = c.id))))`

type Brief struct {
	Name          string     `json:"name"`
	Code          *string    `json:"code"`
	DiscountType  string     `json:"discount_type"`
	DiscountValue int64      `json:"discount_value"`
	EndsAt        *time.Time `json:"ends_at"`
	MinDays       *int       `json:"min_days"`
	FlashSale     bool       `json:"flash_sale"`
	Left          *int       `json:"left"`
}

type Part struct {
	ID       int64
	Brief    Brief
	Discount int64
}

type Chosen struct {
	ID             int64
	Brief          Brief
	Discount       int64
	MainDiscount   int64
	VoucherApplied bool
	Voucher        *Part
}

type ChooseInput struct {
	CarID    int64
	Days     int
	Subtotal int64
	Code     string
	Lock     bool
}

type InvalidVoucher struct {
	Reason string
}

func (e *InvalidVoucher) Error() string {
	return "invalid voucher: " + e.Reason
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func Discount(discountType string, value, subtotal int64) int64 {
	var amount int64
	switch discountType {
	case TypePercent:
		amount = subtotal * value / 100
	case TypeFixed:
		amount = value
	}
	return max(0, min(amount, subtotal))
}

func Choose(ctx context.Context, q querier, in ChooseInput) (*Chosen, error) {
	lock := ""
	if in.Lock {
		lock = " FOR UPDATE OF p"
	}
	rows, err := q.Query(ctx,
		`SELECT p.id, p.name, p.code, p.discount_type, p.discount_value, p.ends_at, p.min_days, p.combinable, p.flash_sale, `+LeftNow+`
		 FROM promotions p JOIN cars c ON c.id = $1
		 WHERE `+ActiveNow+`
		   AND (p.min_days IS NULL OR p.min_days <= $2)
		   AND `+AppliesToCar+`
		   AND (p.code IS NULL OR lower(p.code) = lower($3))
		 ORDER BY p.id`+lock,
		in.CarID, in.Days, in.Code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type candidate struct {
		part       Part
		combinable bool
	}
	var autos []candidate
	var voucher *candidate
	for rows.Next() {
		var found candidate
		if err := rows.Scan(&found.part.ID, &found.part.Brief.Name, &found.part.Brief.Code, &found.part.Brief.DiscountType,
			&found.part.Brief.DiscountValue, &found.part.Brief.EndsAt, &found.part.Brief.MinDays, &found.combinable, &found.part.Brief.FlashSale, &found.part.Brief.Left); err != nil {
			return nil, err
		}
		found.part.Discount = Discount(found.part.Brief.DiscountType, found.part.Brief.DiscountValue, in.Subtotal)
		if found.part.Brief.Code != nil {
			c := found
			voucher = &c
			continue
		}
		if found.part.Discount > 0 {
			autos = append(autos, found)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	if in.Code != "" {
		if voucher == nil {
			reason, err := explain(ctx, q, in)
			if err != nil {
				return nil, err
			}
			return nil, &InvalidVoucher{Reason: reason}
		}
		if voucher.part.Discount == 0 {
			return nil, &InvalidVoucher{Reason: "this code does not reduce the price of this rental"}
		}
	}

	var best *Chosen
	consider := func(option Chosen) {
		if best == nil || option.Discount > best.Discount {
			best = &option
		}
	}
	if voucher != nil {
		consider(Chosen{ID: voucher.part.ID, Brief: voucher.part.Brief, Discount: voucher.part.Discount, MainDiscount: voucher.part.Discount, VoucherApplied: true})
	}
	for _, auto := range autos {
		if voucher != nil && auto.combinable && voucher.combinable {
			second := Discount(voucher.part.Brief.DiscountType, voucher.part.Brief.DiscountValue, in.Subtotal-auto.part.Discount)
			if second > 0 {
				consider(Chosen{ID: auto.part.ID, Brief: auto.part.Brief, Discount: auto.part.Discount + second, MainDiscount: auto.part.Discount, VoucherApplied: true,
					Voucher: &Part{ID: voucher.part.ID, Brief: voucher.part.Brief, Discount: second}})
			}
		}
		consider(Chosen{ID: auto.part.ID, Brief: auto.part.Brief, Discount: auto.part.Discount, MainDiscount: auto.part.Discount})
	}
	return best, nil
}

func explain(ctx context.Context, q querier, in ChooseInput) (string, error) {
	var status string
	var startsAt time.Time
	var endsAt *time.Time
	var minDays *int
	var redeemed, limit *int
	err := q.QueryRow(ctx,
		`SELECT p.status, p.starts_at, p.ends_at, p.min_days, p.max_redemptions,
		        (SELECT count(*)::int FROM bookings rb WHERE (rb.promotion_id = p.id OR rb.voucher_id = p.id) AND rb.status NOT IN ('cancelled', 'expired')
		          AND NOT (rb.status = 'held' AND rb.hold_expires_at <= now()))
		 FROM promotions p, cars c WHERE lower(p.code) = lower($1) AND c.id = $2`,
		in.Code, in.CarID).Scan(&status, &startsAt, &endsAt, &minDays, &limit, &redeemed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "this code does not exist", nil
	}
	if err != nil {
		return "", err
	}
	now := time.Now()
	switch {
	case status != "active":
		return "this code is not active", nil
	case startsAt.After(now):
		return "this code is not valid yet", nil
	case endsAt != nil && !endsAt.After(now):
		return "this code has expired", nil
	case limit != nil && redeemed != nil && *redeemed >= *limit:
		return "this code has been used up", nil
	case minDays != nil && in.Days < *minDays:
		return fmt.Sprintf("this code needs a rental of at least %d days", *minDays), nil
	}
	return "this code does not apply to this car", nil
}
