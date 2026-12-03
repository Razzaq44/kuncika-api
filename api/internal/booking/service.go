package booking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
	"go-rent/api/internal/promotion"
)

const (
	maxRentalDays           = 30
	fullRefundMinDaysBefore = 3
	partialRefundPercent    = 50
	fullRefundPercent       = 100
	releaseTimeout          = 15 * time.Second
	idempotencyRetention    = 24 * time.Hour
	defaultCodePrefix       = "RC"
	defaultMemberDeposit    = 1000000
)

type CreateInput struct {
	CarID       string `json:"car_id" binding:"required"`
	RentalType  string `json:"rental_type" binding:"required,oneof=self_drive with_driver"`
	StartDate   string `json:"start_date" binding:"required,datetime=2006-01-02"`
	EndDate     string `json:"end_date" binding:"required,datetime=2006-01-02"`
	VoucherCode string `json:"voucher_code" binding:"omitempty,max=40"`
}

type ListQuery struct {
	Status  *string `form:"status" binding:"omitempty,oneof=held confirmed picked_up returned completed cancelled expired"`
	Page    int     `form:"page,default=1" binding:"gte=1"`
	PerPage int     `form:"per_page,default=20" binding:"gte=1,lte=100"`
}

type PaymentCanceller interface {
	CancelPending(ctx context.Context, bookingID int64)
}

type Notifier interface {
	BookingCancelled(ctx context.Context, bookingID int64, refund int64)
}

type RuleSource interface {
	BookingRules(ctx context.Context) (Rules, error)
}

type Service struct {
	repo      *Repository
	canceller PaymentCanceller
	notifier  Notifier
	rules     RuleSource
	private   PrivateStorage
}

var validIdempotencyKey = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

var wib = time.FixedZone("WIB", 7*60*60)

var (
	errCarUnavailable    = platform.NewError(http.StatusConflict, "car_unavailable", "The car is not available on those dates")
	errDriverUnavailable = platform.NewError(http.StatusConflict, "driver_unavailable", "No driver is free on those dates")
	errHoldLimit         = platform.NewError(http.StatusConflict, "hold_limit_reached", "Too many unpaid bookings")
	errInvalidState      = platform.NewError(http.StatusConflict, "invalid_state", "The booking status does not allow this action")
	errIdempotencyReuse  = platform.NewError(http.StatusUnprocessableEntity, "idempotency_key_reuse", "This Idempotency-Key was already used with a different request")
	errEmailNotVerified  = platform.NewError(http.StatusForbidden, "email_not_verified", "Verify your email address before booking")
	errStarted           = platform.NewError(http.StatusConflict, "invalid_state", "The rental has already started and can no longer be cancelled by the customer")
)

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, userID int64, idempotencyKey string, input CreateInput) (Booking, bool, error) {
	if idempotencyKey != "" && !validIdempotencyKey.MatchString(idempotencyKey) {
		return Booking{}, false, platform.InvalidRequest(gin.H{"Idempotency-Key": "must be 8 to 64 characters: letters, digits, '_' or '-'"})
	}
	carPublicID, ok := platform.ParsePublicID(input.CarID)
	if !ok {
		return Booking{}, false, platform.InvalidRequest(gin.H{"car_id": "must be a valid car id"})
	}
	start, err := time.Parse(time.DateOnly, input.StartDate)
	if err != nil {
		return Booking{}, false, platform.InvalidRequest(gin.H{"start_date": "must be a date in YYYY-MM-DD format"})
	}
	end, err := time.Parse(time.DateOnly, input.EndDate)
	if err != nil {
		return Booking{}, false, platform.InvalidRequest(gin.H{"end_date": "must be a date in YYYY-MM-DD format"})
	}
	if start.Before(todayWIB()) {
		return Booking{}, false, platform.InvalidRequest(gin.H{"start_date": "must not be in the past"})
	}
	if !end.After(start) {
		return Booking{}, false, platform.InvalidRequest(gin.H{"end_date": "must be after start_date"})
	}
	rules, err := s.currentRules(ctx)
	if err != nil {
		return Booking{}, false, err
	}
	if end.Sub(start) > time.Duration(rules.MaxRentalDays)*24*time.Hour {
		return Booking{}, false, platform.InvalidRequest(gin.H{"end_date": fmt.Sprintf("rental length is limited to %d days", rules.MaxRentalDays)})
	}

	created, replayed, err := s.repo.Create(ctx, CreateParams{
		UserID:         userID,
		CarPublicID:    carPublicID,
		RentalType:     input.RentalType,
		Start:          start,
		End:            end,
		IdempotencyKey: idempotencyKey,
		HoldMinutes:    rules.HoldMinutes,
		CodePrefix:     rules.CodePrefix,
		VoucherCode:    strings.TrimSpace(input.VoucherCode),
	})
	return created, replayed, mapError(err)
}

func (s *Service) List(ctx context.Context, userID int64, query ListQuery) ([]ListItem, int, error) {
	items, total, err := s.repo.ListForUser(ctx, userID, query.Status, query.PerPage, (query.Page-1)*query.PerPage)
	return items, total, mapError(err)
}

func (s *Service) Detail(ctx context.Context, publicID string, userID int64) (Detail, error) {
	detail, err := s.repo.FindForUser(ctx, publicID, userID)
	return detail, mapError(err)
}

func (s *Service) Cancel(ctx context.Context, publicID string, userID int64) (CancelResult, error) {
	rules, err := s.currentRules(ctx)
	if err != nil {
		return CancelResult{}, err
	}
	result, err := s.repo.Cancel(ctx, publicID, userID, todayWIB(), rules)
	if err == nil {
		s.releasePayments(ctx, result.ID)
		s.notifyCancelled(ctx, result)
	}
	return result, mapError(err)
}

func mapError(err error) error {
	var invalidVoucher *promotion.InvalidVoucher
	switch {
	case err == nil:
		return nil
	case errors.As(err, &invalidVoucher):
		return platform.InvalidRequest(gin.H{"voucher_code": invalidVoucher.Reason})
	case errors.Is(err, ErrNotFound):
		return platform.ErrNotFound
	case errors.Is(err, ErrCarUnavailable):
		return errCarUnavailable
	case errors.Is(err, ErrDriverUnavailable):
		return errDriverUnavailable
	case errors.Is(err, ErrHoldLimit):
		return errHoldLimit
	case errors.Is(err, ErrInvalidState):
		return errInvalidState
	case errors.Is(err, ErrStarted):
		return errStarted
	case errors.Is(err, ErrIdempotencyReuse):
		return errIdempotencyReuse
	case errors.Is(err, ErrEmailNotVerified):
		return errEmailNotVerified
	}
	return err
}

func RefundPercent(daysBeforeStart int) int {
	return DefaultRules().RefundPercent(daysBeforeStart)
}

func todayWIB() time.Time {
	return dateWIB(time.Now())
}

func dateWIB(moment time.Time) time.Time {
	local := moment.In(wib)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) WithPaymentCanceller(canceller PaymentCanceller) *Service {
	s.canceller = canceller
	return s
}

func (s *Service) releasePayments(ctx context.Context, bookingID int64) {
	if s.canceller == nil {
		return
	}
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	s.canceller.CancelPending(detached, bookingID)
}

func (s *Service) PurgeIdempotencyKeys(ctx context.Context) (int, error) {
	return s.repo.PurgeIdempotencyKeys(ctx, idempotencyRetention)
}

func (s *Service) WithNotifier(notifier Notifier) *Service {
	s.notifier = notifier
	return s
}

func (s *Service) notifyCancelled(ctx context.Context, result CancelResult) {
	if s.notifier == nil {
		return
	}
	s.notifier.BookingCancelled(context.WithoutCancel(ctx), result.ID, result.RefundAmount)
}

type Rules struct {
	MaxRentalDays        int
	HoldMinutes          int
	FullRefundMinDays    int
	FullRefundPercent    int
	PartialRefundPercent int
	CodePrefix           string
	MemberDeposit        int64
}

func DefaultRules() Rules {
	return Rules{
		MaxRentalDays:        maxRentalDays,
		HoldMinutes:          holdMinutes,
		FullRefundMinDays:    fullRefundMinDaysBefore,
		FullRefundPercent:    fullRefundPercent,
		PartialRefundPercent: partialRefundPercent,
		CodePrefix:           defaultCodePrefix,
		MemberDeposit:        defaultMemberDeposit,
	}
}

func (r Rules) RefundPercent(daysBeforeStart int) int {
	switch {
	case daysBeforeStart >= r.FullRefundMinDays:
		return r.FullRefundPercent
	case daysBeforeStart >= 1:
		return r.PartialRefundPercent
	}
	return 0
}

func (s *Service) WithRules(source RuleSource) *Service {
	s.rules = source
	return s
}

func (s *Service) currentRules(ctx context.Context) (Rules, error) {
	if s.rules == nil {
		return DefaultRules(), nil
	}
	return s.rules.BookingRules(ctx)
}
