package booking

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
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

	DepositAmount *int64 `json:"deposit_amount" binding:"omitempty,gte=0,lte=100000000"`
}

type ReturnInput struct {
	OdometerKM        *int    `json:"odometer_km" binding:"required,gte=0,lte=2000000"`
	FuelLevel         *int    `json:"fuel_level" binding:"required,gte=0,lte=100"`
	Notes             *string `json:"notes" binding:"omitempty,max=1000"`
	LateDays          *int    `json:"late_days" binding:"omitempty,gte=0,lte=365"`
	DriverOvertimeFee *int64  `json:"driver_overtime_fee" binding:"omitempty,gte=0,lte=100000000"`

	DepositReturned *int64  `json:"deposit_returned" binding:"omitempty,gte=0,lte=100000000"`
	DepositNote     *string `json:"deposit_note" binding:"omitempty,max=500"`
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
	if err != nil {
		return detail, mapAdminError(err)
	}
	if detail.RentalType == "self_drive" && !detail.Member {
		rules, err := s.currentRules(ctx)
		if err != nil {
			return AdminDetail{}, err
		}
		detail.DepositDue = rules.MemberDeposit
	}
	return detail, nil
}

func (s *Service) Pickup(ctx context.Context, publicID string, adminID int64, input PickupInput) (Booking, error) {
	detail, err := s.AdminDetail(ctx, publicID)
	if err != nil {
		return Booking{}, err
	}
	if detail.Status == "confirmed" && detail.DepositDue > 0 && (input.DepositAmount == nil || *input.DepositAmount < detail.DepositDue) {
		return Booking{}, platform.InvalidRequest(gin.H{"deposit_amount": fmt.Sprintf("a renter who is not a member leaves a deposit of %d", detail.DepositDue)})
	}
	updated, err := s.repo.Pickup(ctx, publicID, adminID, HandoverParams{
		OdometerKM: *input.OdometerKM, FuelLevel: *input.FuelLevel, Notes: blankToNil(input.Notes),
		DepositAmount: input.DepositAmount,
	})
	return updated, mapAdminError(err)
}

func (s *Service) Return(ctx context.Context, publicID string, adminID int64, input ReturnInput) (ReturnResult, error) {
	params := HandoverParams{
		OdometerKM: *input.OdometerKM, FuelLevel: *input.FuelLevel, Notes: blankToNil(input.Notes),
		DepositAmount: input.DepositReturned, DepositNote: blankToNil(input.DepositNote),
	}
	if input.LateDays != nil {
		params.LateDays = *input.LateDays
	}
	if input.DriverOvertimeFee != nil {
		params.DriverOvertimeFee = *input.DriverOvertimeFee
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
	case errors.Is(err, ErrNoPickupNote):
		return platform.InvalidRequest(gin.H{"signed_note": "upload the photo of the note signed by the renter first"})
	case errors.Is(err, ErrDepositNotReturned):
		return platform.InvalidRequest(gin.H{"deposit_returned": "write how much of the deposit went back, 0 if none"})
	case errors.Is(err, ErrDepositTooLarge):
		return platform.InvalidRequest(gin.H{"deposit_returned": "exceeds the deposit received at pickup"})
	case errors.Is(err, ErrDepositNoteMissing):
		return platform.InvalidRequest(gin.H{"deposit_note": "write why part of the deposit is kept"})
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

const (
	MaxPickupNoteBytes = 5 << 20
	pickupNoteTimeout  = 20 * time.Second
)

var (
	pickupNoteContent = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}

	errNoteStorageUnavailable = platform.NewError(http.StatusServiceUnavailable, "storage_unavailable", "File storage is not configured")
	errNoteStorageFailed      = platform.NewError(http.StatusBadGateway, "storage_error", "The file storage did not accept the upload")
	errNoteTooLarge           = platform.NewError(http.StatusRequestEntityTooLarge, "file_too_large", "The image must be 5 MB or smaller")
	errNoNote                 = platform.NewError(http.StatusNotFound, "document_missing", "No file has been uploaded yet")
)

type PrivateStorage interface {
	Upload(ctx context.Context, objectPath, contentType string, data []byte) (string, error)
	Download(ctx context.Context, objectPath string) ([]byte, string, error)
	Delete(ctx context.Context, objectPath string) error
}

func (s *Service) WithPrivateStorage(private PrivateStorage) *Service {
	s.private = private
	return s
}

func (s *Service) UploadPickupNote(ctx context.Context, publicID string, data []byte) error {
	if s.private == nil {
		return errNoteStorageUnavailable
	}
	if len(data) == 0 {
		return platform.InvalidRequest(gin.H{"file": "required"})
	}
	if len(data) > MaxPickupNoteBytes {
		return errNoteTooLarge
	}
	contentType := http.DetectContentType(data)
	extension, allowed := pickupNoteContent[contentType]
	if !allowed {
		return platform.InvalidRequest(gin.H{"file": "must be a JPEG, PNG or WebP image"})
	}
	suffix := make([]byte, 12)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	objectPath := fmt.Sprintf("pickup-notes/%s/%s.%s", publicID, hex.EncodeToString(suffix), extension)
	if _, err := s.repo.PickupNotePath(ctx, publicID); err != nil {
		return mapAdminError(err)
	}
	if _, err := s.private.Upload(ctx, objectPath, contentType, data); err != nil {
		log.Printf("upload pickup note for booking %s: %v", publicID, err)
		return errNoteStorageFailed
	}
	previous, err := s.repo.SetPickupNote(ctx, publicID, objectPath)
	if err != nil {
		s.removeNote(ctx, objectPath)
		return mapAdminError(err)
	}
	if previous != nil {
		s.removeNote(ctx, *previous)
	}
	return nil
}

func (s *Service) PickupNote(ctx context.Context, publicID string) ([]byte, string, error) {
	path, err := s.repo.PickupNotePath(ctx, publicID)
	if err != nil {
		return nil, "", mapAdminError(err)
	}
	if path == nil {
		return nil, "", errNoNote
	}
	if s.private == nil {
		return nil, "", errNoteStorageUnavailable
	}
	data, contentType, err := s.private.Download(ctx, *path)
	if err != nil {
		log.Printf("download pickup note for booking %s: %v", publicID, err)
		return nil, "", errNoteStorageFailed
	}
	return data, contentType, nil
}

func (s *Service) removeNote(ctx context.Context, objectPath string) {
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), pickupNoteTimeout)
	defer cancel()
	if err := s.private.Delete(detached, objectPath); err != nil {
		log.Printf("delete stored object %s: %v", objectPath, err)
	}
}
