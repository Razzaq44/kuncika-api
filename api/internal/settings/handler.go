package settings

import (
	"net/http"
	"strings"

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

func (h *Handler) RegisterPublicRoutes(public *gin.RouterGroup) {
	public.GET("/business", h.business)
}

type businessProfile struct {
	Name    *string `json:"name"`
	Address *string `json:"address"`
	Phone   *string `json:"phone"`
	Email   *string `json:"email"`

	MemberDeposit int `json:"member_deposit"`
}

func (h *Handler) business(c *gin.Context) {
	values, err := h.service.Values(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	filled := func(key string) *string {
		if text := strings.TrimSpace(values.Text(key)); text != "" {
			return &text
		}
		return nil
	}
	platform.OK(c, http.StatusOK, businessProfile{Name: filled(KeyPartnerName), Address: filled(KeyPartnerAddress), Phone: filled(KeyPartnerPhone), Email: filled(KeyPartnerEmail), MemberDeposit: values.Int(KeyMemberDeposit)})
}
