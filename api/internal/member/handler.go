package member

import (
	"errors"
	"io"
	"net/http"
	"slices"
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
	mine := authed.Group("/me/membership", platform.Require("member.apply"))
	mine.GET("", h.mine)
	mine.PUT("", writeLimit, h.saveDetails)
	mine.PUT("/documents/:kind", writeLimit, h.upload)
	mine.GET("/documents/:kind", h.myDocument)
	mine.POST("/submit", writeLimit, h.submit)

	admin := authed.Group("/admin/members")
	admin.GET("", platform.Require("member.read"), h.list)
	admin.GET("/:id", platform.Require("member.read"), h.detail)
	admin.GET("/:id/documents/:kind", platform.Require("member.read"), h.document)
	admin.POST("/:id/status", platform.Require("member.review"), writeLimit, h.decide)
}

func (h *Handler) mine(c *gin.Context) {
	result, err := h.service.Mine(c.Request.Context(), platform.CurrentUser(c).ID)
	respond(c, result, err)
}

func (h *Handler) saveDetails(c *gin.Context) {
	var input DetailsInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	result, err := h.service.SaveDetails(c.Request.Context(), platform.CurrentUser(c).ID, input)
	respond(c, result, err)
}

func (h *Handler) upload(c *gin.Context) {
	kind, ok := documentKind(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxDocumentBytes+(1<<20))
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge), strings.Contains(err.Error(), "request body too large"):
			platform.Fail(c, errTooLarge)
		case errors.Is(err, http.ErrMissingFile):
			platform.Fail(c, platform.InvalidRequest(gin.H{"file": "required"}))
		default:
			platform.Fail(c, platform.InvalidRequest(gin.H{"body": "invalid multipart form"}))
		}
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxDocumentBytes+1))
	if err != nil {
		platform.Fail(c, platform.InvalidRequest(gin.H{"file": "could not be read"}))
		return
	}
	result, err := h.service.UploadDocument(c.Request.Context(), platform.CurrentUser(c).ID, kind, data)
	respond(c, result, err)
}

func (h *Handler) myDocument(c *gin.Context) {
	kind, ok := documentKind(c)
	if !ok {
		return
	}
	data, contentType, err := h.service.MyDocument(c.Request.Context(), platform.CurrentUser(c).ID, kind)
	sendImage(c, data, contentType, err)
}

func (h *Handler) submit(c *gin.Context) {
	result, err := h.service.Submit(c.Request.Context(), platform.CurrentUser(c).ID)
	respond(c, result, err)
}

func (h *Handler) list(c *gin.Context) {
	var query ListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	items, total, err := h.service.List(c.Request.Context(), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, items, query.Page, query.PerPage, total)
}

func (h *Handler) detail(c *gin.Context) {
	id, ok := membershipID(c)
	if !ok {
		return
	}
	result, err := h.service.Detail(c.Request.Context(), id)
	respond(c, result, err)
}

func (h *Handler) document(c *gin.Context) {
	id, ok := membershipID(c)
	if !ok {
		return
	}
	kind, ok := documentKind(c)
	if !ok {
		return
	}
	data, contentType, err := h.service.Document(c.Request.Context(), id, kind)
	sendImage(c, data, contentType, err)
}

func (h *Handler) decide(c *gin.Context) {
	id, ok := membershipID(c)
	if !ok {
		return
	}
	var input DecisionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	result, err := h.service.Decide(c.Request.Context(), id, platform.CurrentUser(c).ID, input)
	respond(c, result, err)
}

func respond(c *gin.Context, result any, err error) {
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, result)
}

func sendImage(c *gin.Context, data []byte, contentType string, err error) {
	if err != nil {
		platform.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, contentType, data)
}

func membershipID(c *gin.Context) (string, bool) {
	id, ok := platform.ParsePublicID(c.Param("id"))
	if !ok {
		platform.Fail(c, platform.ErrNotFound)
	}
	return id, ok
}

func documentKind(c *gin.Context) (string, bool) {
	kind := c.Param("kind")
	if !slices.Contains(documentKinds, kind) {
		platform.Fail(c, platform.ErrNotFound)
		return "", false
	}
	return kind, true
}
