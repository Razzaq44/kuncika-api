package promotion

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

var wib = time.FixedZone("WIB", 7*60*60)

type Quote struct {
	Days           int    `json:"days"`
	DailyRate      int64  `json:"daily_rate"`
	DriverDailyFee int64  `json:"driver_daily_fee"`
	SubtotalAmount int64  `json:"subtotal_amount"`
	DiscountAmount int64  `json:"discount_amount"`
	TotalAmount    int64  `json:"total_amount"`
	Promotion      *Brief `json:"promotion"`
	Voucher        *Brief `json:"voucher"`
	VoucherApplied bool   `json:"voucher_applied"`

	PromotionDiscountAmount int64 `json:"promotion_discount_amount"`
	VoucherDiscountAmount   int64 `json:"voucher_discount_amount"`
}

type QuoteQuery struct {
	StartDate   string `form:"start_date" binding:"required,datetime=2006-01-02"`
	EndDate     string `form:"end_date" binding:"required,datetime=2006-01-02"`
	RentalType  string `form:"rental_type,default=self_drive" binding:"oneof=self_drive with_driver"`
	VoucherCode string `form:"voucher_code" binding:"omitempty,max=40"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) Quote(ctx context.Context, slug string, query QuoteQuery) (Quote, error) {
	start, _ := time.Parse(time.DateOnly, query.StartDate)
	end, _ := time.Parse(time.DateOnly, query.EndDate)
	now := time.Now().In(wib)
	if start.Before(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)) {
		return Quote{}, platform.InvalidRequest(gin.H{"start_date": "must not be in the past"})
	}
	if !end.After(start) {
		return Quote{}, platform.InvalidRequest(gin.H{"end_date": "must be after start_date"})
	}

	var carID, dailyRate, driverFee, withDriverRate int64
	err := s.db.QueryRow(ctx, `SELECT id, daily_rate, driver_daily_fee, COALESCE(with_driver_daily_rate, daily_rate + driver_daily_fee) FROM cars WHERE slug = $1 AND status = 'active'`, slug).Scan(&carID, &dailyRate, &driverFee, &withDriverRate)
	if errors.Is(err, pgx.ErrNoRows) {
		return Quote{}, platform.ErrNotFound
	}
	if err != nil {
		return Quote{}, err
	}
	if query.RentalType != "with_driver" {
		driverFee = 0
	} else if withDriverRate >= dailyRate {
		driverFee = withDriverRate - dailyRate
	} else {
		dailyRate = withDriverRate
		driverFee = 0
	}

	days := int(end.Sub(start).Hours() / 24)
	quote := Quote{Days: days, DailyRate: dailyRate, DriverDailyFee: driverFee, SubtotalAmount: int64(days) * (dailyRate + driverFee)}
	chosen, err := Choose(ctx, s.db, ChooseInput{CarID: carID, Days: days, Subtotal: quote.SubtotalAmount, Code: query.VoucherCode})
	var invalid *InvalidVoucher
	if errors.As(err, &invalid) {
		return Quote{}, platform.InvalidRequest(gin.H{"voucher_code": invalid.Reason})
	}
	if err != nil {
		return Quote{}, err
	}
	if chosen != nil {
		quote.DiscountAmount = chosen.Discount
		quote.Promotion = &chosen.Brief
		quote.VoucherApplied = chosen.VoucherApplied
		quote.PromotionDiscountAmount = chosen.MainDiscount
		if chosen.Voucher != nil {
			quote.Voucher = &chosen.Voucher.Brief
			quote.VoucherDiscountAmount = chosen.Voucher.Discount
		}
	}
	quote.TotalAmount = quote.SubtotalAmount - quote.DiscountAmount
	return quote, nil
}

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(public *gin.RouterGroup) {
	public.GET("/cars/:slug/quote", h.quote)
}

func (h *Handler) quote(c *gin.Context) {
	var query QuoteQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	quote, err := h.service.Quote(c.Request.Context(), c.Param("slug"), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	platform.OK(c, http.StatusOK, quote)
}
