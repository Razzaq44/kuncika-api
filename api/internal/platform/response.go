package platform

import (
	"errors"
	"log"
	"net/http"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

type AppError struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *AppError) Error() string {
	return e.Message
}

var (
	ErrUnauthorized = NewError(http.StatusUnauthorized, "unauthorized", "Invalid or expired token")
	ErrForbidden    = NewError(http.StatusForbidden, "forbidden", "You are not allowed to access this resource")
	ErrNotFound     = NewError(http.StatusNotFound, "not_found", "Resource not found")
	ErrInternal     = NewError(http.StatusInternalServerError, "internal", "Something went wrong on our side")

	ErrRouteNotFound    = NewError(http.StatusNotFound, "not_found", "No such route")
	ErrMethodNotAllowed = NewError(http.StatusMethodNotAllowed, "method_not_allowed", "This method is not allowed for this route")
	ErrPayloadTooLarge  = NewError(http.StatusRequestEntityTooLarge, "payload_too_large", "The request body is too large")
)

func NewError(status int, code, message string) *AppError {
	return &AppError{Status: status, Code: code, Message: message, Details: gin.H{}}
}

func OK(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"data": data})
}

func Page(c *gin.Context, data any, page, perPage, total int) {
	c.JSON(http.StatusOK, gin.H{
		"data": data,
		"meta": gin.H{"page": page, "per_page": perPage, "total": total},
	})
}

func Fail(c *gin.Context, err error) {
	var appErr *AppError
	if !errors.As(err, &appErr) {
		log.Printf("internal error [%s]: %v", RequestIDOf(c), err)
		appErr = ErrInternal
	}
	c.Set("error_code", appErr.Code)
	if err != nil {
		c.Set("error_message", err.Error())
	} else {
		c.Set("error_message", appErr.Message)
	}
	c.AbortWithStatusJSON(appErr.Status, gin.H{"error": gin.H{
		"code":    appErr.Code,
		"message": appErr.Message,
		"details": appErr.Details,
	}})
}

func InvalidRequest(details any) *AppError {
	err := NewError(http.StatusBadRequest, "invalid_request", "The request data is invalid")
	err.Details = details
	return err
}

func BindError(err error) *AppError {
	if IsBodyTooLarge(err) {
		return ErrPayloadTooLarge
	}
	var fieldErrors validator.ValidationErrors
	if !errors.As(err, &fieldErrors) {
		return InvalidRequest(gin.H{"body": "invalid format"})
	}
	details := gin.H{}
	for _, fieldErr := range fieldErrors {
		details[fieldErr.Field()] = fieldErr.Tag()
	}
	return InvalidRequest(details)
}

func UseTagNames() {
	engine, ok := binding.Validator.Engine().(*validator.Validate)
	if !ok {
		return
	}
	engine.RegisterTagNameFunc(func(field reflect.StructField) string {
		for _, tag := range []string{"json", "form"} {
			name, _, _ := strings.Cut(field.Tag.Get(tag), ",")
			if name != "" && name != "-" {
				return name
			}
		}
		return field.Name
	})
}

func Respond(c *gin.Context, status int, data any, err error) {
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, status, data)
}

func RespondPage(c *gin.Context, data any, page, perPage, total int, err error) {
	if err != nil {
		Fail(c, err)
		return
	}
	Page(c, data, page, perPage, total)
}

func RespondEmpty(c *gin.Context, err error) {
	if err != nil {
		Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func BindJSON(c *gin.Context, target any) bool {
	if err := c.ShouldBindJSON(target); err != nil {
		Fail(c, BindError(err))
		return false
	}
	return true
}

func BindQuery(c *gin.Context, target any) bool {
	if err := c.ShouldBindQuery(target); err != nil {
		Fail(c, BindError(err))
		return false
	}
	return true
}

func PathID(c *gin.Context, name string) (string, bool) {
	id, ok := ParsePublicID(c.Param(name))
	if !ok {
		Fail(c, ErrNotFound)
		return "", false
	}
	return id, true
}
