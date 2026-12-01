package commission

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"go-rent/api/internal/platform"
)

type PaymentType struct {
	Key   string
	Label string
}

var PaymentTypes = []PaymentType{
	{"bank_transfer", "Bank transfer"},
	{"echannel", "Mandiri bill"},
	{"qris", "QRIS"},
	{"gopay", "GoPay"},
	{"shopeepay", "ShopeePay"},
	{"credit_card", "Credit card"},
	{"cstore", "Convenience store"},
	{"akulaku", "Akulaku"},
}

type Rate struct {
	PaymentType   string `json:"payment_type"`
	Label         string `json:"label"`
	MdrBps        int    `json:"mdr_bps"`
	CommissionBps *int   `json:"commission_bps"`
}

type RateInput struct {
	PaymentType   string `json:"payment_type" binding:"required"`
	MdrBps        int    `json:"mdr_bps" binding:"gte=0,lte=10000"`
	CommissionBps *int   `json:"commission_bps" binding:"omitempty,gte=0,lte=10000"`
}

type ReplaceRatesInput struct {
	Rates []RateInput `json:"rates" binding:"required,dive"`
}

func ratesFor(ctx context.Context, tx pgx.Tx, paymentType *string) (int, *int, error) {
	if paymentType == nil {
		return 0, nil, nil
	}
	var mdrBps int
	var commissionBps *int
	err := tx.QueryRow(ctx, `SELECT mdr_bps, commission_bps FROM commission_rates WHERE payment_type = $1`, *paymentType).Scan(&mdrBps, &commissionBps)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil
	}
	return mdrBps, commissionBps, err
}

func (r *Repository) Rates(ctx context.Context) ([]Rate, error) {
	rows, err := r.db.Query(ctx, `SELECT payment_type, mdr_bps, commission_bps FROM commission_rates`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stored := map[string]Rate{}
	for rows.Next() {
		var rate Rate
		if err := rows.Scan(&rate.PaymentType, &rate.MdrBps, &rate.CommissionBps); err != nil {
			return nil, err
		}
		stored[rate.PaymentType] = rate
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rates := make([]Rate, 0, len(PaymentTypes))
	for _, kind := range PaymentTypes {
		rate := stored[kind.Key]
		rate.PaymentType, rate.Label = kind.Key, kind.Label
		rates = append(rates, rate)
	}
	return rates, nil
}

func (r *Repository) ReplaceRates(ctx context.Context, inputs []RateInput) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `DELETE FROM commission_rates`); err != nil {
		return err
	}
	for _, input := range inputs {
		if input.MdrBps == 0 && input.CommissionBps == nil {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO commission_rates (payment_type, mdr_bps, commission_bps) VALUES ($1, $2, $3)`,
			input.PaymentType, input.MdrBps, input.CommissionBps); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (h *Handler) rates(c *gin.Context) {
	rates, err := h.service.repo.Rates(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, rates)
}

func (h *Handler) replaceRates(c *gin.Context) {
	var input ReplaceRatesInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	known := map[string]bool{}
	for _, kind := range PaymentTypes {
		known[kind.Key] = true
	}
	seen := map[string]bool{}
	for _, rate := range input.Rates {
		if !known[rate.PaymentType] {
			platform.Fail(c, platform.InvalidRequest(gin.H{"payment_type": "unknown payment type " + rate.PaymentType}))
			return
		}
		if seen[rate.PaymentType] {
			platform.Fail(c, platform.InvalidRequest(gin.H{"payment_type": "listed twice: " + rate.PaymentType}))
			return
		}
		seen[rate.PaymentType] = true
	}
	if err := h.service.repo.ReplaceRates(c.Request.Context(), input.Rates); err != nil {
		platform.Fail(c, err)
		return
	}
	h.rates(c)
}
