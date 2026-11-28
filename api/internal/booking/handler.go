package booking

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(authed *gin.RouterGroup, writeLimit gin.HandlerFunc) {
	authed.POST("/bookings", platform.Require("booking.create"), writeLimit, h.create)
	authed.GET("/bookings", platform.Require("booking.read_own"), h.list)
	authed.GET("/bookings/:id", platform.Require("booking.read_own"), h.detail)
	authed.POST("/bookings/:id/cancel", platform.Require("booking.cancel_own"), h.cancel)
}

func (h *Handler) create(c *gin.Context) {
	var input CreateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	created, replayed, err := h.service.Create(c.Request.Context(), platform.CurrentUser(c).ID, c.GetHeader("Idempotency-Key"), input)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	if replayed {
		c.Header("Idempotent-Replayed", "true")
	}
	platform.OK(c, http.StatusCreated, created)
}

func (h *Handler) list(c *gin.Context) {
	var query ListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	items, total, err := h.service.List(c.Request.Context(), platform.CurrentUser(c).ID, query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, items, query.Page, query.PerPage, total)
}

func (h *Handler) detail(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	detail, err := h.service.Detail(c.Request.Context(), id, platform.CurrentUser(c).ID)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, detail)
}

func (h *Handler) cancel(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	result, err := h.service.Cancel(c.Request.Context(), id, platform.CurrentUser(c).ID)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, result)
}

func bookingID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		platform.Fail(c, platform.ErrNotFound)
		return 0, false
	}
	return id, true
}
