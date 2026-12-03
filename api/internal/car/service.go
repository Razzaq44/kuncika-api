package car

import (
	"context"
	"errors"
	"time"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

const maxAvailabilityDays = 366

type ListQuery struct {
	Category     *string `form:"category" binding:"omitempty,oneof=city sedan suv mpv luxury"`
	Transmission *string `form:"transmission" binding:"omitempty,oneof=manual automatic"`
	SeatsMin     *int    `form:"seats_min" binding:"omitempty,gt=0"`
	PriceMax     *int64  `form:"price_max" binding:"omitempty,gt=0"`
	PriceMin     *int64  `form:"price_min" binding:"omitempty,gt=0"`
	From         string  `form:"from" binding:"omitempty,datetime=2006-01-02"`
	To           string  `form:"to" binding:"omitempty,datetime=2006-01-02"`
	FlashSale    bool    `form:"flash_sale"`
	OnPromo      bool    `form:"on_promo"`
	Sort         string  `form:"sort,default=newest" binding:"oneof=newest price_asc price_desc"`
	Page         int     `form:"page,default=1" binding:"gte=1"`
	PerPage      int     `form:"per_page,default=20" binding:"gte=1,lte=100"`
}

type AvailabilityQuery struct {
	From string `form:"from" binding:"required,datetime=2006-01-02"`
	To   string `form:"to" binding:"required,datetime=2006-01-02"`
}

type Availability struct {
	CarID       string             `json:"car_id"`
	Unavailable []UnavailableRange `json:"unavailable"`
}

type Service struct {
	repo *Repository
}

var orderByColumns = map[string]string{
	"newest":     "c.created_at DESC, c.id",
	"price_asc":  effectiveRate + " ASC, c.id",
	"price_desc": effectiveRate + " DESC, c.id",
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) List(ctx context.Context, query ListQuery) ([]Summary, int, error) {
	filter := ListFilter{
		Category:     query.Category,
		Transmission: query.Transmission,
		SeatsMin:     query.SeatsMin,
		PriceMax:     query.PriceMax,
		PriceMin:     query.PriceMin,
		FlashSale:    query.FlashSale,
		OnPromo:      query.OnPromo,
		OrderBy:      orderByColumns[query.Sort],
		Limit:        query.PerPage,
		Offset:       (query.Page - 1) * query.PerPage,
	}
	if err := applyRange(&filter, query); err != nil {
		return nil, 0, err
	}
	return s.repo.List(ctx, filter)
}

func (s *Service) Detail(ctx context.Context, slug string) (Detail, error) {
	car, err := s.repo.FindBySlug(ctx, slug)
	if errors.Is(err, ErrNotFound) {
		return Detail{}, platform.ErrNotFound
	}
	return car, err
}

func (s *Service) Availability(ctx context.Context, slug string, query AvailabilityQuery) (Availability, error) {
	from, to, err := parseRange(query.From, query.To)
	if err != nil {
		return Availability{}, err
	}
	if to.Sub(from) > maxAvailabilityDays*24*time.Hour {
		return Availability{}, platform.InvalidRequest(gin.H{"to": "range is limited to 366 days"})
	}
	carID, publicID, err := s.repo.FindIDBySlug(ctx, slug)
	if errors.Is(err, ErrNotFound) {
		return Availability{}, platform.ErrNotFound
	}
	if err != nil {
		return Availability{}, err
	}
	ranges, err := s.repo.Unavailable(ctx, carID, from, to)
	if err != nil {
		return Availability{}, err
	}
	return Availability{CarID: publicID, Unavailable: ranges}, nil
}

func parseRange(fromText, toText string) (time.Time, time.Time, error) {
	from, err := time.Parse(time.DateOnly, fromText)
	if err != nil {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"from": "must be a date in YYYY-MM-DD format"})
	}
	to, err := time.Parse(time.DateOnly, toText)
	if err != nil {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"to": "must be a date in YYYY-MM-DD format"})
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"to": "must be after from"})
	}
	return from, to, nil
}

func applyRange(filter *ListFilter, query ListQuery) error {
	if (query.From == "") != (query.To == "") {
		return platform.InvalidRequest(gin.H{"from": "from and to must be provided together"})
	}
	if query.From == "" {
		return nil
	}
	from, to, err := parseRange(query.From, query.To)
	if err != nil {
		return err
	}
	filter.From, filter.To = &from, &to
	days := int(to.Sub(from).Hours() / 24)
	filter.Days = &days
	return nil
}

func (s *Service) CategoryCounts(ctx context.Context, query ListQuery) (map[string]int, error) {
	filter := ListFilter{
		Transmission: query.Transmission,
		SeatsMin:     query.SeatsMin,
		PriceMax:     query.PriceMax,
		PriceMin:     query.PriceMin,
	}
	if err := applyRange(&filter, query); err != nil {
		return nil, err
	}
	return s.repo.CategoryCounts(ctx, filter)
}
