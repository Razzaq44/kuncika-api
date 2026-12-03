package report

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(authed *gin.RouterGroup) {
	reports := authed.Group("/reports")
	reports.GET("/summary", platform.Require("report.revenue.read"), h.summary)
	reports.GET("/revenue", platform.Require("report.revenue.read"), h.revenue)
	reports.GET("/top-cars", platform.Require("report.revenue.read"), h.topCars)
	reports.GET("/rental-type", platform.Require("report.revenue.read"), h.rentalType)
	reports.GET("/utilization", platform.Require("report.fleet.read"), h.utilization)
	reports.GET("/sales-details", platform.Require("report.revenue.read"), h.salesDetails)
	reports.GET("/operations", platform.Require("report.fleet.read"), h.operations)
}

func (h *Handler) summary(c *gin.Context) {
	var query RangeQuery
	if !bindQuery(c, &query) {
		return
	}
	result, err := h.service.Summary(c.Request.Context(), query)
	respond(c, result, err)
}

func (h *Handler) revenue(c *gin.Context) {
	var query RevenueQuery
	if !bindQuery(c, &query) {
		return
	}
	result, err := h.service.Revenue(c.Request.Context(), query)
	respond(c, result, err)
}

func (h *Handler) topCars(c *gin.Context) {
	var query TopCarsQuery
	if !bindQuery(c, &query) {
		return
	}
	result, err := h.service.TopCars(c.Request.Context(), query)
	respond(c, result, err)
}

func (h *Handler) rentalType(c *gin.Context) {
	var query RangeQuery
	if !bindQuery(c, &query) {
		return
	}
	result, err := h.service.RentalTypes(c.Request.Context(), query)
	respond(c, result, err)
}

func (h *Handler) utilization(c *gin.Context) {
	var query RangeQuery
	if !bindQuery(c, &query) {
		return
	}
	result, err := h.service.Utilization(c.Request.Context(), query)
	respond(c, result, err)
}

func bindQuery(c *gin.Context, target any) bool {
	if err := c.ShouldBindQuery(target); err != nil {
		platform.Fail(c, platform.BindError(err))
		return false
	}
	return true
}

func respond(c *gin.Context, data any, err error) {
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, data)
}

func (h *Handler) salesDetails(c *gin.Context) {
	var query RangeQuery
	if !bindQuery(c, &query) {
		return
	}
	result, err := h.service.SalesDetails(c.Request.Context(), query)
	respond(c, result, err)
}

func (h *Handler) operations(c *gin.Context) {
	var query RangeQuery
	if !bindQuery(c, &query) {
		return
	}
	result, err := h.service.Operations(c.Request.Context(), query)
	respond(c, result, err)
}
