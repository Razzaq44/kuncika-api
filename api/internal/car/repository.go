package car

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/promotion"
)

var ErrNotFound = errors.New("not found")

type Summary struct {
	ID                  int64            `json:"-"`
	PublicID            string           `json:"id"`
	Slug                string           `json:"slug"`
	Brand               string           `json:"brand"`
	Model               string           `json:"model"`
	Year                int              `json:"year"`
	Category            string           `json:"category"`
	Transmission        string           `json:"transmission"`
	Seats               int              `json:"seats"`
	FuelType            string           `json:"fuel_type"`
	DailyRate           int64            `json:"daily_rate"`
	DriverDailyFee      int64            `json:"driver_daily_fee"`
	WithDriverDailyRate int64            `json:"with_driver_daily_rate"`
	ThumbnailURL        *string          `json:"thumbnail_url"`
	Promotion           *promotion.Brief `json:"promotion"`
}

type Photo struct {
	URL      string `json:"url"`
	Position int    `json:"position"`
}

type Detail struct {
	Summary
	Description *string `json:"description"`
	Photos      []Photo `json:"photos"`
}

type UnavailableRange struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

type ListFilter struct {
	Category     *string
	Transmission *string
	SeatsMin     *int
	PriceMax     *int64
	PriceMin     *int64
	From         *time.Time
	To           *time.Time
	Days         *int
	FlashSale    bool
	OnPromo      bool
	OrderBy      string
	Limit        int
	Offset       int
}

type Repository struct {
	db *pgxpool.Pool
}

const summaryColumns = `c.id, c.public_id::text, c.slug, c.brand, c.model, c.year, c.category, c.transmission,
	c.seats, c.fuel_type, c.daily_rate, c.driver_daily_fee, COALESCE(c.with_driver_daily_rate, c.daily_rate + c.driver_daily_fee),
	(SELECT p.url FROM car_photos p WHERE p.car_id = c.id ORDER BY p.position, p.id LIMIT 1),
	(SELECT row_to_json(x) FROM (
	    SELECT p.name, p.code, p.discount_type, p.discount_value, p.ends_at, p.min_days, p.flash_sale, ` + promotion.LeftNow + ` AS "left"
	    FROM promotions p
	    WHERE p.code IS NULL AND ` + promotion.ActiveNow + `
	      AND ` + promotion.AppliesToCar + `
	    ORDER BY CASE WHEN p.discount_type = 'percent' THEN c.daily_rate * p.discount_value / 100 ELSE p.discount_value END DESC, p.id
	    LIMIT 1) x)`

const flashOnly = `
	AND EXISTS (
	    SELECT 1 FROM promotions p
	    WHERE p.code IS NULL AND p.flash_sale AND ` + promotion.ActiveNow + `
	      AND ` + promotion.AppliesToCar + `)`

const onPromoOnly = `
	AND EXISTS (
	    SELECT 1 FROM promotions p
	    WHERE p.code IS NULL AND ` + promotion.ActiveNow + `
	      AND ` + promotion.AppliesToCar + `)`

const blockingBookings = `(b.status IN ('confirmed', 'picked_up')
	OR (b.status = 'held' AND b.hold_expires_at > now()))`

const effectiveRate = `(c.daily_rate - COALESCE((
	SELECT max(c.daily_rate * p.discount_value / 100) FROM promotions p
	WHERE p.code IS NULL AND p.discount_type = 'percent' AND ` + promotion.ActiveNow + `
	  AND ` + promotion.AppliesToCar + `
	  AND (p.min_days IS NULL OR p.min_days <= COALESCE($8::int, 0))), 0))`

const listWhere = `c.status = 'active'
	AND ($1::text IS NULL OR c.category = $1)
	AND ($2::text IS NULL OR c.transmission = $2)
	AND ($3::int IS NULL OR c.seats >= $3)
	AND ($4::bigint IS NULL OR ` + effectiveRate + ` <= $4)
	AND ($5::bigint IS NULL OR ` + effectiveRate + ` >= $5)
	AND ($6::date IS NULL OR (
	    NOT EXISTS (
	        SELECT 1 FROM bookings b
	        WHERE b.car_id = c.id AND b.period && daterange($6::date, $7::date, '[)')
	          AND ` + blockingBookings + `)
	    AND NOT EXISTS (
	        SELECT 1 FROM maintenance_blocks m
	        WHERE m.car_id = c.id AND m.period && daterange($6::date, $7::date, '[)'))))`

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) List(ctx context.Context, filter ListFilter) ([]Summary, int, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+summaryColumns+`, count(*) OVER()
		 FROM cars c
		 WHERE `+listWhere+flashClause(filter)+`
		 ORDER BY `+filter.OrderBy+`
		 LIMIT $9 OFFSET $10`,
		filter.Category, filter.Transmission, filter.SeatsMin, filter.PriceMax, filter.PriceMin,
		filter.From, filter.To, filter.Days, filter.Limit, filter.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	cars := []Summary{}
	total := 0
	for rows.Next() {
		var car Summary
		if err := rows.Scan(&car.ID, &car.PublicID, &car.Slug, &car.Brand, &car.Model, &car.Year, &car.Category,
			&car.Transmission, &car.Seats, &car.FuelType, &car.DailyRate, &car.DriverDailyFee, &car.WithDriverDailyRate,
			&car.ThumbnailURL, &car.Promotion, &total); err != nil {
			return nil, 0, err
		}
		cars = append(cars, car)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(cars) == 0 && filter.Offset > 0 {
		total, err = r.countList(ctx, filter)
	}
	return cars, total, err
}

func (r *Repository) FindBySlug(ctx context.Context, slug string) (Detail, error) {
	var car Detail
	err := r.db.QueryRow(ctx,
		`SELECT `+summaryColumns+`, c.description
		 FROM cars c WHERE c.slug = $1 AND c.status = 'active'`, slug).
		Scan(&car.ID, &car.PublicID, &car.Slug, &car.Brand, &car.Model, &car.Year, &car.Category,
			&car.Transmission, &car.Seats, &car.FuelType, &car.DailyRate, &car.DriverDailyFee, &car.WithDriverDailyRate,
			&car.ThumbnailURL, &car.Promotion, &car.Description)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}

	rows, err := r.db.Query(ctx,
		`SELECT url, position FROM car_photos WHERE car_id = $1 ORDER BY position, id`, car.ID)
	if err != nil {
		return Detail{}, err
	}
	defer rows.Close()

	car.Photos = []Photo{}
	for rows.Next() {
		var photo Photo
		if err := rows.Scan(&photo.URL, &photo.Position); err != nil {
			return Detail{}, err
		}
		car.Photos = append(car.Photos, photo)
	}
	return car, rows.Err()
}

func (r *Repository) FindIDBySlug(ctx context.Context, slug string) (int64, string, error) {
	var id int64
	var publicID string
	err := r.db.QueryRow(ctx,
		`SELECT id, public_id::text FROM cars WHERE slug = $1 AND status = 'active'`, slug).Scan(&id, &publicID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return id, publicID, err
}

func (r *Repository) Unavailable(ctx context.Context, carID int64, from, to time.Time) ([]UnavailableRange, error) {
	rows, err := r.db.Query(ctx,
		`SELECT lower(b.period), upper(b.period) FROM bookings b
		 WHERE b.car_id = $1 AND b.period && daterange($2::date, $3::date, '[)')
		   AND `+blockingBookings+`
		 UNION ALL
		 SELECT lower(m.period), upper(m.period) FROM maintenance_blocks m
		 WHERE m.car_id = $1 AND m.period && daterange($2::date, $3::date, '[)')
		 ORDER BY 1`, carID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ranges := []UnavailableRange{}
	for rows.Next() {
		var start, end time.Time
		if err := rows.Scan(&start, &end); err != nil {
			return nil, err
		}
		ranges = append(ranges, UnavailableRange{
			StartDate: start.Format(time.DateOnly),
			EndDate:   end.Format(time.DateOnly),
		})
	}
	return ranges, rows.Err()
}

func (r *Repository) countList(ctx context.Context, filter ListFilter) (int, error) {
	var total int
	err := r.db.QueryRow(ctx,
		`SELECT count(*) FROM cars c WHERE `+listWhere+flashClause(filter),
		filter.Category, filter.Transmission, filter.SeatsMin, filter.PriceMax, filter.PriceMin,
		filter.From, filter.To, filter.Days).Scan(&total)
	return total, err
}

func (r *Repository) CategoryCounts(ctx context.Context, filter ListFilter) (map[string]int, error) {
	rows, err := r.db.Query(ctx,
		`SELECT c.category, count(*) FROM cars c WHERE `+listWhere+` GROUP BY c.category`,
		nil, filter.Transmission, filter.SeatsMin, filter.PriceMax, filter.PriceMin,
		filter.From, filter.To, filter.Days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := map[string]int{}
	for rows.Next() {
		var category string
		var count int
		if err := rows.Scan(&category, &count); err != nil {
			return nil, err
		}
		counts[category] = count
	}
	return counts, rows.Err()
}

func flashClause(filter ListFilter) string {
	if filter.FlashSale {
		return flashOnly
	}
	if filter.OnPromo {
		return onPromoOnly
	}
	return ""
}
