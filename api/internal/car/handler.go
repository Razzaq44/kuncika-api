package car

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

const publicCacheControl = "public, max-age=60"

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(public *gin.RouterGroup) {
	public.GET("/cars", h.list)
	public.GET("/cars/category-counts", h.categoryCounts)
	public.GET("/cars/:slug", h.detail)
	public.GET("/cars/:slug/availability", h.availability)
}

func (h *Handler) list(c *gin.Context) {
	var query ListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	cars, total, err := h.service.List(c.Request.Context(), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Header("Cache-Control", publicCacheControl)
	platform.Page(c, cars, query.Page, query.PerPage, total)
}

func (h *Handler) detail(c *gin.Context) {
	car, err := h.service.Detail(c.Request.Context(), c.Param("slug"))
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Header("Cache-Control", publicCacheControl)
	platform.OK(c, http.StatusOK, car)
}

func (h *Handler) availability(c *gin.Context) {
	var query AvailabilityQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	result, err := h.service.Availability(c.Request.Context(), c.Param("slug"), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Header("Cache-Control", publicCacheControl)
	platform.OK(c, http.StatusOK, result)
}

func (h *Handler) categoryCounts(c *gin.Context) {
	var query ListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	counts, err := h.service.CategoryCounts(c.Request.Context(), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Header("Cache-Control", publicCacheControl)
	platform.OK(c, http.StatusOK, counts)
}
