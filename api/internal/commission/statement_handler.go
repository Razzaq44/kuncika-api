package commission

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

func (h *Handler) preview(c *gin.Context) {
	var query PeriodQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	preview, err := h.service.Preview(c.Request.Context(), query)
	respond(c, http.StatusOK, preview, err)
}

func (h *Handler) issue(c *gin.Context) {
	var input IssueInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	statement, err := h.service.Issue(c.Request.Context(), platform.CurrentUser(c).ID, input)
	respond(c, http.StatusCreated, statement, err)
}

func (h *Handler) markPaid(c *gin.Context) {
	id, ok := statementID(c)
	if !ok {
		return
	}
	var input PaidInput
	if c.Request.ContentLength != 0 && !bindOptional(c, &input) {
		return
	}
	statement, err := h.service.MarkPaid(c.Request.Context(), platform.CurrentUser(c).ID, id, input)
	respond(c, http.StatusOK, statement, err)
}

func (h *Handler) void(c *gin.Context) {
	id, ok := statementID(c)
	if !ok {
		return
	}
	var input VoidInput
	if c.Request.ContentLength != 0 && !bindOptional(c, &input) {
		return
	}
	statement, err := h.service.Void(c.Request.Context(), platform.CurrentUser(c).ID, id, input)
	respond(c, http.StatusOK, statement, err)
}

func (h *Handler) statement(c *gin.Context) {
	id, ok := statementID(c)
	if !ok {
		return
	}
	statement, err := h.service.Statement(c.Request.Context(), id)
	respond(c, http.StatusOK, statement, err)
}

func (h *Handler) statements(c *gin.Context) {
	var query StatementsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	statements, total, err := h.service.Statements(c.Request.Context(), query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, statements, query.Page, query.PerPage, total)
}

func (h *Handler) statementEntries(c *gin.Context) {
	id, ok := statementID(c)
	if !ok {
		return
	}
	var query PageQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	entries, total, err := h.service.StatementEntries(c.Request.Context(), id, query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, entries, query.Page, query.PerPage, total)
}

func statementID(c *gin.Context) (string, bool) {
	id, ok := platform.ParsePublicID(c.Param("id"))
	if !ok {
		platform.Fail(c, platform.ErrNotFound)
	}
	return id, ok
}

func bindOptional(c *gin.Context, target any) bool {
	if err := c.ShouldBindJSON(target); err != nil {
		platform.Fail(c, platform.BindError(err))
		return false
	}
	return true
}

func respond(c *gin.Context, status int, data any, err error) {
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, status, data)
}
