package today

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

const (
	defaultQueueLimit = 20
	maxQueueLimit     = 100
)

const jakartaToday = `(now() AT TIME ZONE 'Asia/Jakarta')::date`

type Fleet struct {
	Date        string `json:"date"`
	Active      int    `json:"active"`
	Out         int    `json:"out"`
	Maintenance int    `json:"maintenance"`
	Available   int    `json:"available"`
}

type Job struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Car        string `json:"car"`
	Customer   string `json:"customer"`
	RentalType string `json:"rental_type"`
	StartDate  string `json:"start_date"`
	EndDate    string `json:"end_date"`
	DaysLate   int    `json:"days_late"`
}

type Queues struct {
	Date         string `json:"date"`
	Pickups      []Job  `json:"pickups"`
	PickupsTotal int    `json:"pickups_total"`
	Returns      []Job  `json:"returns"`
	ReturnsTotal int    `json:"returns_total"`
	ReturnsLate  int    `json:"returns_late"`
	PickupsLate  int    `json:"pickups_late"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) Fleet(ctx context.Context) (Fleet, error) {
	var fleet Fleet
	err := s.db.QueryRow(ctx,
		`WITH out AS (SELECT DISTINCT car_id FROM bookings WHERE status = 'picked_up'),
		 repair AS (SELECT DISTINCT car_id FROM maintenance_blocks WHERE period @> `+jakartaToday+`)
		 SELECT `+jakartaToday+`::text,
		        count(*) FILTER (WHERE c.status = 'active')::int,
		        count(*) FILTER (WHERE c.status = 'active' AND c.id IN (SELECT car_id FROM out))::int,
		        count(*) FILTER (WHERE c.status = 'active' AND c.id NOT IN (SELECT car_id FROM out) AND c.id IN (SELECT car_id FROM repair))::int
		 FROM cars c`).Scan(&fleet.Date, &fleet.Active, &fleet.Out, &fleet.Maintenance)
	fleet.Available = fleet.Active - fleet.Out - fleet.Maintenance
	return fleet, err
}

func (s *Service) Queues(ctx context.Context, limit int, scope string) (Queues, error) {
	queues := Queues{Pickups: []Job{}, Returns: []Job{}}
	if err := s.db.QueryRow(ctx, `SELECT `+jakartaToday+`::text`).Scan(&queues.Date); err != nil {
		return Queues{}, err
	}
	var err error
	if queues.Pickups, queues.PickupsTotal, err = s.jobs(ctx, "confirmed", "lower(b.period)", limit, scope); err != nil {
		return Queues{}, err
	}
	if queues.Returns, queues.ReturnsTotal, err = s.jobs(ctx, "picked_up", "upper(b.period)", limit, scope); err != nil {
		return Queues{}, err
	}
	err = s.db.QueryRow(ctx,
		`SELECT count(*) FILTER (WHERE b.status = 'picked_up' AND upper(b.period) < `+jakartaToday+`)::int,
		        count(*) FILTER (WHERE b.status = 'confirmed' AND lower(b.period) < `+jakartaToday+`)::int
		 FROM bookings b`).Scan(&queues.ReturnsLate, &queues.PickupsLate)
	return queues, err
}

func (s *Service) jobs(ctx context.Context, status, dueDate string, limit int, scope string) ([]Job, int, error) {
	due := dueDate + ` <= ` + jakartaToday
	switch scope {
	case "today":
		due = dueDate + ` = ` + jakartaToday
	case "late":
		due = dueDate + ` < ` + jakartaToday
	}
	rows, err := s.db.Query(ctx,
		`SELECT b.public_id::text, b.code, c.brand || ' ' || c.model, u.full_name, b.rental_type,
		        lower(b.period)::text, upper(b.period)::text, GREATEST(`+jakartaToday+` - `+dueDate+`, 0)::int, count(*) OVER()
		 FROM bookings b
		 JOIN cars c ON c.id = b.car_id
		 JOIN users u ON u.id = b.user_id
		 WHERE b.status = $1 AND `+due+`
		 ORDER BY `+dueDate+`, b.id
		 LIMIT $2`, status, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	jobs := []Job{}
	total := 0
	for rows.Next() {
		var job Job
		if err := rows.Scan(&job.ID, &job.Code, &job.Car, &job.Customer, &job.RentalType, &job.StartDate, &job.EndDate, &job.DaysLate, &total); err != nil {
			return nil, 0, err
		}
		jobs = append(jobs, job)
	}
	return jobs, total, rows.Err()
}

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(authed *gin.RouterGroup) {
	today := authed.Group("/admin/today")
	today.GET("/fleet", platform.Require("car.read"), h.fleet)
	today.GET("/queues", platform.Require("booking.read"), h.queues)
}

func (h *Handler) fleet(c *gin.Context) {
	fleet, err := h.service.Fleet(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, fleet)
}

func (h *Handler) queues(c *gin.Context) {
	var query struct {
		Limit int    `form:"limit,default=20" binding:"gte=1,lte=100"`
		Scope string `form:"scope,default=all" binding:"oneof=all today late"`
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	queues, err := h.service.Queues(c.Request.Context(), query.Limit, query.Scope)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, queues)
}
