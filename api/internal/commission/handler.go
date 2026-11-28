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

func (h *Handler) RegisterRoutes(authed *gin.RouterGroup) {
	group := authed.Group("/commission", platform.Require("commission.read"))
	group.GET("/summary", h.summary)
	group.GET("/entries", h.entries)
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
