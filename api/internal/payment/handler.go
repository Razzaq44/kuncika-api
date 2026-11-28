package payment

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

const maxNotificationBytes = 1 << 20

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(public, authed *gin.RouterGroup, writeLimit gin.HandlerFunc) {
	authed.POST("/bookings/:id/pay", platform.Require("payment.create_own"), writeLimit, h.pay)
	public.POST("/webhooks/midtrans", h.webhook)
}

func (h *Handler) pay(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		platform.Fail(c, platform.ErrNotFound)
		return
	}
	result, err := h.service.Pay(c.Request.Context(), id, platform.CurrentUser(c).ID)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, result)
}

func (h *Handler) webhook(c *gin.Context) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxNotificationBytes))
	if err != nil {
		if platform.IsBodyTooLarge(err) {
			platform.Fail(c, platform.ErrPayloadTooLarge)
			return
		}
		platform.Fail(c, platform.InvalidRequest(gin.H{"body": "could not be read"}))
		return
	}
	err = h.service.HandleNotification(c.Request.Context(), raw)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	case errors.Is(err, ErrBadPayload):
		platform.Fail(c, platform.InvalidRequest(gin.H{"body": "invalid notification payload"}))
	case errors.Is(err, ErrBadSignature):
		platform.Fail(c, platform.ErrForbidden)
	default:
		platform.Fail(c, err)
	}
}
