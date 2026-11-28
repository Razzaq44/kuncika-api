package commission

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

const maxRangeDays = 366

type RangeQuery struct {
	From string `form:"from" binding:"required,datetime=2006-01-02"`
	To   string `form:"to" binding:"required,datetime=2006-01-02"`
}

type EntriesQuery struct {
	RangeQuery
	Page    int `form:"page,default=1" binding:"gte=1"`
	PerPage int `form:"per_page,default=50" binding:"gte=1,lte=200"`
}

type Service struct {
	repo    *Repository
	dueDays DueDaysSource
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Summary(ctx context.Context, query RangeQuery) (Summary, error) {
	from, to, err := parseRange(query)
	if err != nil {
		return Summary{}, err
	}
	return s.repo.Summary(ctx, from, to)
}

func (s *Service) Entries(ctx context.Context, query EntriesQuery) ([]Entry, int, error) {
	from, to, err := parseRange(query.RangeQuery)
	if err != nil {
		return nil, 0, err
	}
	return s.repo.Entries(ctx, from, to, query.PerPage, (query.Page-1)*query.PerPage)
}

func parseRange(query RangeQuery) (time.Time, time.Time, error) {
	from, err := time.Parse(time.DateOnly, query.From)
	if err != nil {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"from": "must be a date in YYYY-MM-DD format"})
	}
	to, err := time.Parse(time.DateOnly, query.To)
	if err != nil {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"to": "must be a date in YYYY-MM-DD format"})
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"to": "must be after from"})
	}
	if to.Sub(from) > maxRangeDays*24*time.Hour {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"to": "range is limited to 366 days"})
	}
	return from, to, nil
}
