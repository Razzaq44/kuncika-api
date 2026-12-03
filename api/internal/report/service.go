package report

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

type RevenueQuery struct {
	RangeQuery
	GroupBy string `form:"group_by,default=day" binding:"oneof=day week month"`
}

type TopCarsQuery struct {
	RangeQuery
	Limit int `form:"limit,default=10" binding:"gte=1,lte=50"`
}

type RevenueReport struct {
	From    string         `json:"from"`
	To      string         `json:"to"`
	GroupBy string         `json:"group_by"`
	Points  []RevenuePoint `json:"points"`
}

type Service struct {
	repo *Repository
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

func (s *Service) Revenue(ctx context.Context, query RevenueQuery) (RevenueReport, error) {
	from, to, err := parseRange(query.RangeQuery)
	if err != nil {
		return RevenueReport{}, err
	}
	points, err := s.repo.Revenue(ctx, from, to, query.GroupBy)
	if err != nil {
		return RevenueReport{}, err
	}
	return RevenueReport{From: query.From, To: query.To, GroupBy: query.GroupBy, Points: points}, nil
}

func (s *Service) Utilization(ctx context.Context, query RangeQuery) (Utilization, error) {
	from, to, err := parseRange(query)
	if err != nil {
		return Utilization{}, err
	}
	return s.repo.Utilization(ctx, from, to)
}

func (s *Service) TopCars(ctx context.Context, query TopCarsQuery) ([]TopCar, error) {
	from, to, err := parseRange(query.RangeQuery)
	if err != nil {
		return nil, err
	}
	return s.repo.TopCars(ctx, from, to, query.Limit)
}

func (s *Service) RentalTypes(ctx context.Context, query RangeQuery) ([]RentalTypeRow, error) {
	from, to, err := parseRange(query)
	if err != nil {
		return nil, err
	}
	return s.repo.RentalTypes(ctx, from, to)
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

func (s *Service) SalesDetails(ctx context.Context, query RangeQuery) (SalesDetails, error) {
	from, to, err := parseRange(query)
	if err != nil {
		return SalesDetails{}, err
	}
	return s.repo.SalesDetails(ctx, from, to)
}

func (s *Service) Operations(ctx context.Context, query RangeQuery) (OperationsReport, error) {
	from, to, err := parseRange(query)
	if err != nil {
		return OperationsReport{}, err
	}
	return s.repo.Operations(ctx, from, to)
}
