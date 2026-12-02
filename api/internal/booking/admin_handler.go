package booking

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

func (h *Handler) RegisterAdminRoutes(authed *gin.RouterGroup) {
	admin := authed.Group("/admin/bookings")
	admin.GET("", platform.Require("booking.read"), h.adminList)
	admin.GET("/:id", platform.Require("booking.read"), h.adminDetail)
	admin.POST("/:id/pickup", platform.Require("booking.pickup"), h.pickup)
	admin.PUT("/:id/pickup-note", platform.Require("booking.pickup"), h.putPickupNote)
	admin.GET("/:id/pickup-note", platform.Require("booking.read"), h.getPickupNote)
	admin.POST("/:id/return", platform.Require("booking.return"), h.returnCar)
	admin.POST("/:id/complete", platform.Require("booking.complete"), h.complete)
	admin.POST("/:id/cancel", platform.Require("booking.cancel"), h.adminCancel)
	admin.PATCH("/:id/driver", platform.Require("booking.reassign_driver"), h.reassignDriver)
	admin.POST("/:id/refund", platform.Require("refund.override"), h.recordRefund)
}

func (h *Handler) adminList(c *gin.Context) {
	var query AdminListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	items, total, err := h.service.AdminList(c.Request.Context(), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, items, query.Page, query.PerPage, total)
}

func (h *Handler) adminDetail(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	detail, err := h.service.AdminDetail(c.Request.Context(), id)
	respondAdmin(c, http.StatusOK, detail, err)
}

func (h *Handler) pickup(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	var input PickupInput
	if !bindBody(c, &input) {
		return
	}
	updated, err := h.service.Pickup(c.Request.Context(), id, platform.CurrentUser(c).ID, input)
	respondAdmin(c, http.StatusOK, updated, err)
}

func (h *Handler) returnCar(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	var input ReturnInput
	if !bindBody(c, &input) {
		return
	}
	result, err := h.service.Return(c.Request.Context(), id, platform.CurrentUser(c).ID, input)
	respondAdmin(c, http.StatusOK, result, err)
}

func (h *Handler) complete(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	updated, err := h.service.Complete(c.Request.Context(), id, platform.CurrentUser(c).ID)
	respondAdmin(c, http.StatusOK, updated, err)
}

func (h *Handler) adminCancel(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	var input AdminCancelInput
	if c.Request.ContentLength != 0 && !bindBody(c, &input) {
		return
	}
	user := platform.CurrentUser(c)
	if input.RefundAmount != nil && !platform.HasPermission(user.Role, "refund.override") {
		platform.Fail(c, platform.ErrForbidden)
		return
	}
	result, err := h.service.AdminCancel(c.Request.Context(), id, user.ID, input)
	respondAdmin(c, http.StatusOK, result, err)
}

func (h *Handler) reassignDriver(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	var input ReassignInput
	if !bindBody(c, &input) {
		return
	}
	updated, err := h.service.ReassignDriver(c.Request.Context(), id, platform.CurrentUser(c).ID, input)
	respondAdmin(c, http.StatusOK, updated, err)
}

func (h *Handler) recordRefund(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	var input RefundInput
	if !bindBody(c, &input) {
		return
	}
	result, err := h.service.RecordRefund(c.Request.Context(), id, platform.CurrentUser(c).ID, input)
	respondAdmin(c, http.StatusOK, result, err)
}

func bindBody(c *gin.Context, target any) bool {
	if err := c.ShouldBindJSON(target); err != nil {
		platform.Fail(c, platform.BindError(err))
		return false
	}
	return true
}

func respondAdmin(c *gin.Context, status int, data any, err error) {
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, status, data)
}

func (h *Handler) putPickupNote(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxPickupNoteBytes+(1<<20))
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge), strings.Contains(err.Error(), "request body too large"):
			platform.Fail(c, errNoteTooLarge)
		case errors.Is(err, http.ErrMissingFile):
			platform.Fail(c, platform.InvalidRequest(gin.H{"file": "required"}))
		default:
			platform.Fail(c, platform.InvalidRequest(gin.H{"body": "invalid multipart form"}))
		}
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxPickupNoteBytes+1))
	if err != nil {
		platform.Fail(c, platform.InvalidRequest(gin.H{"file": "could not be read"}))
		return
	}
	if err := h.service.UploadPickupNote(c.Request.Context(), id, data); err != nil {
		platform.Fail(c, err)
		return
	}
	detail, err := h.service.AdminDetail(c.Request.Context(), id)
	respondAdmin(c, http.StatusOK, detail, err)
}

func (h *Handler) getPickupNote(c *gin.Context) {
	id, ok := bookingID(c)
	if !ok {
		return
	}
	data, contentType, err := h.service.PickupNote(c.Request.Context(), id)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, contentType, data)
}
