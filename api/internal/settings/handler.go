package settings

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
	authed.GET("/settings", platform.Require("settings.manage"), h.list)
	authed.PUT("/settings", platform.Require("settings.manage"), writeLimit, h.update)
}

func (h *Handler) RegisterPublicRoutes(public *gin.RouterGroup) {
	public.GET("/storefront", h.storefront)
}

func (h *Handler) storefront(c *gin.Context) {
	banner, err := h.service.Banner(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, gin.H{"banner": banner})
}

func (h *Handler) list(c *gin.Context) {
	list, err := h.service.List(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, list)
}

func (h *Handler) update(c *gin.Context) {
	var input UpdateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	list, err := h.service.Update(c.Request.Context(), platform.CurrentUser(c).ID, input)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, list)
}
