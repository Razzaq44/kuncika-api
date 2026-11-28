package payment

import (
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go-rent/api/internal/commission"
	"go-rent/api/internal/platform"
)

var wib = time.FixedZone("WIB", 7*60*60)

var (
	ErrBadSignature = errors.New("invalid signature")
	ErrBadPayload   = errors.New("invalid payload")

	errVerificationUnavailable = platform.NewError(http.StatusServiceUnavailable, "verification_unavailable", "Could not verify the payment status with Midtrans, try again")
	errUnavailable             = platform.NewError(http.StatusServiceUnavailable, "payment_unavailable", "Payments are not configured")
	errInvalidState            = platform.NewError(http.StatusConflict, "invalid_state", "The booking cannot be paid in its current status")
	errHoldExpired             = platform.NewError(http.StatusGone, "hold_expired", "The payment window has expired")
	errProviderFailed          = platform.NewError(http.StatusBadGateway, "payment_provider_error", "The payment provider did not respond correctly")
)

type Notifier interface {
	BookingConfirmed(ctx context.Context, bookingID int64)
}

type CommissionSource interface {
	CommissionRule(ctx context.Context) (commission.Rule, error)
}

type Service struct {
	notifier     Notifier
	commission   CommissionSource
	repo         *Repository
	snap         SnapClient
	core         CoreClient
	serverKey    string
	signatureKey string
}

func NewService(repo *Repository, snap SnapClient, core CoreClient, serverKey, signatureKey string) *Service {
	if signatureKey == "" {
		signatureKey = serverKey
	}
	return &Service{repo: repo, snap: snap, core: core, serverKey: serverKey, signatureKey: signatureKey}
}

func (s *Service) Pay(ctx context.Context, bookingPublicID string, userID int64) (PayResult, error) {
	if s.serverKey == "" {
		return PayResult{}, errUnavailable
	}
	result, err := s.repo.Pay(ctx, bookingPublicID, userID, s.createSnap)
	return result, mapPayError(err)
}

func (s *Service) HandleNotification(ctx context.Context, raw []byte) error {
	if s.signatureKey == "" {
		return errUnavailable
	}
	var notification Notification
	if err := json.Unmarshal(raw, &notification); err != nil || notification.OrderID == "" {
		return ErrBadPayload
	}
	if !validSignature(notification, s.signatureKey) {
		return ErrBadSignature
	}

	target := targetStatus(notification.TransactionStatus, notification.FraudStatus)
	if target == "paid" {
		confirmed, err := s.confirmedByMidtrans(ctx, notification)
		if err != nil {
			return err
		}
		if !confirmed {
			target = ""
		}
	}
	var rule commission.Rule
	if target == "paid" && s.commission != nil {
		var err error
		if rule, err = s.commission.CommissionRule(ctx); err != nil {
			return err
		}
	}
	confirmedID, err := s.repo.Apply(ctx, notification, raw, target, rule)
	if err == nil && confirmedID != 0 && s.notifier != nil {
		s.notifier.BookingConfirmed(ctx, confirmedID)
	}
	return err
}

func (s *Service) CancelPending(ctx context.Context, bookingID int64) {
	if s.serverKey == "" || s.core == nil {
		return
	}
	orderIDs, err := s.repo.PendingOrderIDs(ctx, bookingID)
	if err != nil {
		log.Printf("list pending payments of booking %d: %v", bookingID, err)
		return
	}
	for _, orderID := range orderIDs {
		if err := s.core.CancelTransaction(ctx, orderID); err != nil {
			log.Printf("cancel midtrans transaction %s: %v", orderID, err)
		}
	}
}

func (s *Service) confirmedByMidtrans(ctx context.Context, notification Notification) (bool, error) {
	known, seen, err := s.repo.NotificationState(ctx, notification)
	if err != nil {
		return false, err
	}
	if !known || seen {
		return true, nil
	}

	status, err := s.core.TransactionStatus(ctx, notification.OrderID)
	if err != nil {
		log.Printf("verify midtrans transaction %s: %v", notification.OrderID, err)
		return false, errVerificationUnavailable
	}
	reported, reportedOK := parseRupiah(status.GrossAmount)
	expected, expectedOK := parseRupiah(notification.GrossAmount)
	confirmed := targetStatus(status.TransactionStatus, status.FraudStatus) == "paid" &&
		reportedOK && expectedOK && reported == expected
	if !confirmed {
		log.Printf("midtrans notification for %s not confirmed by the status API (status %q, amount %q)",
			notification.OrderID, status.TransactionStatus, status.GrossAmount)
	}
	return confirmed, nil
}

func (s *Service) createSnap(ctx context.Context, order Order) (SnapResponse, error) {
	snap, err := s.snap.CreateTransaction(ctx, order)
	if err != nil {
		log.Printf("midtrans snap %s: %v", order.OrderID, err)
		return SnapResponse{}, errProviderFailed
	}
	return snap, nil
}

func mapPayError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return platform.ErrNotFound
	case errors.Is(err, ErrInvalidState):
		return errInvalidState
	case errors.Is(err, ErrHoldExpired):
		return errHoldExpired
	}
	return err
}

func validSignature(notification Notification, key string) bool {
	expected := computeSignature(notification, key)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(strings.ToLower(notification.SignatureKey))) == 1
}

func targetStatus(transactionStatus, fraudStatus string) string {
	fraud := strings.ToLower(fraudStatus)
	switch strings.ToLower(transactionStatus) {
	case "settlement":
		if fraud == "deny" {
			return "failed"
		}
		return "paid"
	case "capture":
		switch fraud {
		case "accept":
			return "paid"
		case "deny":
			return "failed"
		}
		return ""
	case "deny", "cancel", "failure":
		return "failed"
	case "expire":
		return "expired"
	}
	return ""
}

func parseRupiah(text string) (int64, bool) {
	whole, fraction, _ := strings.Cut(text, ".")
	if whole == "" || strings.Trim(fraction, "0") != "" {
		return 0, false
	}
	for _, char := range whole {
		if char < '0' || char > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

func orderID(bookingCode string, attempt int) string {
	return fmt.Sprintf("%s-%d", bookingCode, attempt)
}

func computeSignature(notification Notification, key string) string {
	sum := sha512.Sum512([]byte(notification.OrderID + notification.StatusCode + notification.GrossAmount + key))
	return hex.EncodeToString(sum[:])
}

func (s *Service) WithNotifier(notifier Notifier) *Service {
	s.notifier = notifier
	return s
}

func (s *Service) WithCommission(source CommissionSource) *Service {
	s.commission = source
	return s
}
