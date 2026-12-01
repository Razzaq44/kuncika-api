package commission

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

func (h *Handler) RegisterRoutes(authed *gin.RouterGroup, writeLimit gin.HandlerFunc) {
	read, bill := platform.Require("commission.read"), platform.Require("commission.bill")
	group := authed.Group("/commission")
	group.GET("/summary", read, h.summary)
	group.GET("/entries", read, h.entries)
	group.GET("/statements/preview", read, h.preview)
	group.GET("/statements", read, h.statements)
	group.GET("/statements/:id", read, h.statement)
	group.GET("/statements/:id/entries", read, h.statementEntries)
	manage := platform.Require("settings.manage")
	group.GET("/rates", manage, h.rates)
	group.PUT("/rates", manage, writeLimit, h.replaceRates)
	group.POST("/statements", bill, writeLimit, h.issue)
	group.POST("/statements/:id/paid", bill, writeLimit, h.markPaid)
	group.POST("/statements/:id/void", bill, writeLimit, h.void)
}

func (h *Handler) summary(c *gin.Context) {
	var query RangeQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	summary, err := h.service.Summary(c.Request.Context(), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, summary)
}

func (h *Handler) entries(c *gin.Context) {
	var query EntriesQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	entries, total, err := h.service.Entries(c.Request.Context(), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, entries, query.Page, query.PerPage, total)
}
