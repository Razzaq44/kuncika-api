package booking

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

type AdminListQuery struct {
	Status  *string `form:"status" binding:"omitempty,oneof=held confirmed picked_up returned completed cancelled expired"`
	CarID   *string `form:"car_id"`
	From    string  `form:"from" binding:"omitempty,datetime=2006-01-02"`
	To      string  `form:"to" binding:"omitempty,datetime=2006-01-02"`
	Query   *string `form:"q" binding:"omitempty,max=100"`
	Review  bool    `form:"review"`
	Page    int     `form:"page,default=1" binding:"gte=1"`
	PerPage int     `form:"per_page,default=20" binding:"gte=1,lte=100"`
}

type PickupInput struct {
	OdometerKM *int    `json:"odometer_km" binding:"required,gte=0,lte=2000000"`
	FuelLevel  *int    `json:"fuel_level" binding:"required,gte=0,lte=100"`
	Notes      *string `json:"notes" binding:"omitempty,max=1000"`
}

type ReturnInput struct {
	OdometerKM *int    `json:"odometer_km" binding:"required,gte=0,lte=2000000"`
	FuelLevel  *int    `json:"fuel_level" binding:"required,gte=0,lte=100"`
	Notes      *string `json:"notes" binding:"omitempty,max=1000"`
	LateDays   *int    `json:"late_days" binding:"omitempty,gte=0,lte=365"`
}

type AdminCancelInput struct {
	Reason       *string `json:"reason" binding:"omitempty,max=500"`
	RefundAmount *int64  `json:"refund_amount" binding:"omitempty,gte=0"`
}

type ReassignInput struct {
	DriverID *string `json:"driver_id" binding:"required"`
}

type RefundInput struct {
	RefundAmount *int64  `json:"refund_amount" binding:"required,gt=0"`
	Note         *string `json:"note" binding:"omitempty,max=500"`
}

func (s *Service) AdminList(ctx context.Context, query AdminListQuery) ([]AdminListItem, int, error) {
	var carPublicID *string
	if query.CarID != nil {
		parsed, ok := platform.ParsePublicID(*query.CarID)
		if !ok {
			return nil, 0, platform.InvalidRequest(gin.H{"car_id": "must be a valid car id"})
		}
		carPublicID = &parsed
	}
	filter := AdminListFilter{
		Status: query.Status, CarID: carPublicID, Query: blankToNil(query.Query), Review: query.Review,
		Limit: query.PerPage, Offset: (query.Page - 1) * query.PerPage,
	}
	if (query.From == "") != (query.To == "") {
		return nil, 0, platform.InvalidRequest(gin.H{"from": "from and to must be provided together"})
	}
	if query.From != "" {
		from, err := time.Parse(time.DateOnly, query.From)
		if err != nil {
			return nil, 0, platform.InvalidRequest(gin.H{"from": "must be a date in YYYY-MM-DD format"})
		}
		to, err := time.Parse(time.DateOnly, query.To)
		if err != nil {
			return nil, 0, platform.InvalidRequest(gin.H{"to": "must be a date in YYYY-MM-DD format"})
		}
		if !to.After(from) {
			return nil, 0, platform.InvalidRequest(gin.H{"to": "must be after from"})
		}
		filter.From, filter.To = &from, &to
	}
	items, total, err := s.repo.AdminList(ctx, filter)
	return items, total, mapAdminError(err)
}

func (s *Service) AdminDetail(ctx context.Context, publicID string) (AdminDetail, error) {
	detail, err := s.repo.AdminFind(ctx, publicID)
	return detail, mapAdminError(err)
}

func (s *Service) Pickup(ctx context.Context, publicID string, adminID int64, input PickupInput) (Booking, error) {
	updated, err := s.repo.Pickup(ctx, publicID, adminID, HandoverParams{
		OdometerKM: *input.OdometerKM, FuelLevel: *input.FuelLevel, Notes: blankToNil(input.Notes),
	})
	return updated, mapAdminError(err)
}

func (s *Service) Return(ctx context.Context, publicID string, adminID int64, input ReturnInput) (ReturnResult, error) {
	params := HandoverParams{OdometerKM: *input.OdometerKM, FuelLevel: *input.FuelLevel, Notes: blankToNil(input.Notes)}
	if input.LateDays != nil {
		params.LateDays = *input.LateDays
	}
	result, err := s.repo.Return(ctx, publicID, adminID, params)
	return result, mapAdminError(err)
}

func (s *Service) Complete(ctx context.Context, publicID string, adminID int64) (Booking, error) {
	updated, err := s.repo.Complete(ctx, publicID, adminID)
	return updated, mapAdminError(err)
}

func (s *Service) AdminCancel(ctx context.Context, publicID string, adminID int64, input AdminCancelInput) (CancelResult, error) {
	rules, err := s.currentRules(ctx)
	if err != nil {
		return CancelResult{}, err
	}
	result, err := s.repo.AdminCancel(ctx, publicID, adminID,
		AdminCancelParams{Reason: blankToNil(input.Reason), RefundAmount: input.RefundAmount, Rules: rules}, todayWIB())
	if err == nil {
		s.releasePayments(ctx, result.ID)
		s.notifyCancelled(ctx, result)
	}
	return result, mapAdminError(err)
}

func (s *Service) ReassignDriver(ctx context.Context, publicID string, adminID int64, input ReassignInput) (Booking, error) {
	driverPublicID, ok := platform.ParsePublicID(*input.DriverID)
	if !ok {
		return Booking{}, platform.InvalidRequest(gin.H{"driver_id": "must be a valid driver id"})
	}
	updated, err := s.repo.ReassignDriver(ctx, publicID, adminID, driverPublicID)
	return updated, mapAdminError(err)
}

func (s *Service) RecordRefund(ctx context.Context, publicID string, adminID int64, input RefundInput) (RefundResult, error) {
	result, err := s.repo.RecordRefund(ctx, publicID, adminID, *input.RefundAmount, blankToNil(input.Note))
	return result, mapAdminError(err)
}

func mapAdminError(err error) error {
	switch {
	case errors.Is(err, ErrBadOdometer):
		return platform.InvalidRequest(gin.H{"odometer_km": "must not be lower than the odometer at pickup"})
	case errors.Is(err, ErrRefundTooLarge):
		return platform.InvalidRequest(gin.H{"refund_amount": "exceeds the amount paid"})
	}
	return mapError(err)
}

func blankToNil(text *string) *string {
	if text == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*text)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
