package commission

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

const defaultDueDays = 14

var (
	errNothingToBill = platform.NewError(http.StatusConflict, "nothing_to_bill", "There is no unbilled commission before that date")
	errInvalidState  = platform.NewError(http.StatusConflict, "invalid_state", "The statement status does not allow this action")
)

var wib = time.FixedZone("WIB", 7*60*60)

type PeriodQuery struct {
	PeriodEnd string `form:"period_end" binding:"required,datetime=2006-01-02"`
}

type IssueInput struct {
	PeriodEnd string `json:"period_end" binding:"required,datetime=2006-01-02"`
}

type PaidInput struct {
	Reference *string `json:"reference" binding:"omitempty,max=100"`
}

type VoidInput struct {
	Reason *string `json:"reason" binding:"omitempty,max=200"`
}

type StatementsQuery struct {
	Status  *string `form:"status" binding:"omitempty,oneof=issued paid void"`
	Page    int     `form:"page,default=1" binding:"gte=1"`
	PerPage int     `form:"per_page,default=20" binding:"gte=1,lte=100"`
}

type PageQuery struct {
	Page    int `form:"page,default=1" binding:"gte=1"`
	PerPage int `form:"per_page,default=50" binding:"gte=1,lte=200"`
}

type DueDaysSource func(ctx context.Context) (int, error)

func (s *Service) WithDueDays(source DueDaysSource) *Service {
	s.dueDays = source
	return s
}

func (s *Service) Preview(ctx context.Context, query PeriodQuery) (Preview, error) {
	periodEnd, err := parsePeriodEnd(query.PeriodEnd, time.Now())
	if err != nil {
		return Preview{}, err
	}
	return s.repo.Preview(ctx, periodEnd)
}

func (s *Service) Issue(ctx context.Context, actorID int64, input IssueInput) (Statement, error) {
	now := time.Now()
	periodEnd, err := parsePeriodEnd(input.PeriodEnd, now)
	if err != nil {
		return Statement{}, err
	}
	days := defaultDueDays
	if s.dueDays != nil {
		if days, err = s.dueDays(ctx); err != nil {
			return Statement{}, err
		}
	}
	statement, err := s.repo.Issue(ctx, actorID, periodEnd, dateWIB(now).AddDate(0, 0, days))
	return statement, mapStatementError(err)
}

func (s *Service) MarkPaid(ctx context.Context, actorID int64, publicID string, input PaidInput) (Statement, error) {
	statement, err := s.repo.MarkPaid(ctx, actorID, publicID, blankToNil(input.Reference))
	return statement, mapStatementError(err)
}

func (s *Service) Void(ctx context.Context, actorID int64, publicID string, input VoidInput) (Statement, error) {
	statement, err := s.repo.Void(ctx, actorID, publicID, blankToNil(input.Reason))
	return statement, mapStatementError(err)
}

func (s *Service) Statement(ctx context.Context, publicID string) (Statement, error) {
	statement, err := s.repo.FindStatement(ctx, publicID)
	return statement, mapStatementError(err)
}

func (s *Service) Statements(ctx context.Context, query StatementsQuery) ([]Statement, int, error) {
	return s.repo.Statements(ctx, query.Status, query.PerPage, (query.Page-1)*query.PerPage)
}

func (s *Service) StatementEntries(ctx context.Context, publicID string, query PageQuery) ([]Entry, int, error) {
	entries, total, err := s.repo.StatementEntries(ctx, publicID, query.PerPage, (query.Page-1)*query.PerPage)
	return entries, total, mapStatementError(err)
}

func parsePeriodEnd(text string, now time.Time) (time.Time, error) {
	periodEnd, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return time.Time{}, platform.InvalidRequest(gin.H{"period_end": "must be a date in YYYY-MM-DD format"})
	}
	if periodEnd.After(dateWIB(now)) {
		return time.Time{}, platform.InvalidRequest(gin.H{"period_end": "must not be in the future"})
	}
	return periodEnd, nil
}

func dateWIB(moment time.Time) time.Time {
	local := moment.In(wib)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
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

func mapStatementError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return platform.ErrNotFound
	case errors.Is(err, ErrNothingToBill):
		return errNothingToBill
	case errors.Is(err, ErrInvalidState):
		return errInvalidState
	}
	return err
}
