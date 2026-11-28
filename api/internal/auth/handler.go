package auth

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

type Handler struct {
	service  *Service
	failures *platform.FailureLimiter
}

type loginInput struct {
	Email    string `json:"email" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type forgotPasswordInput struct {
	Email string `json:"email" binding:"required,email"`
}

type resetPasswordInput struct {
	Token       string `json:"token" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=8,max=72"`
}

type tokenInput struct {
	Token string `json:"token" binding:"required"`
}

type refreshInput struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

func NewHandler(service *Service, failures *platform.FailureLimiter) *Handler {
	return &Handler{service: service, failures: failures}
}

func (h *Handler) RegisterRoutes(public, authed *gin.RouterGroup, publicLimit, userLimit gin.HandlerFunc) {
	public.POST("/auth/register", publicLimit, h.register)
	public.POST("/auth/login", publicLimit, h.login)
	public.POST("/auth/refresh", publicLimit, h.refresh)
	public.POST("/auth/forgot-password", publicLimit, h.forgotPassword)
	public.POST("/auth/reset-password", publicLimit, h.resetPassword)
	public.POST("/auth/verify-email", publicLimit, h.verifyEmail)
	authed.POST("/auth/resend-verification", userLimit, h.resendVerification)
	authed.POST("/auth/logout", h.logout)
	authed.GET("/me", h.me)
	authed.PATCH("/me", userLimit, h.updateProfile)
	authed.POST("/me/password", userLimit, h.changePassword)
}

func (h *Handler) register(c *gin.Context) {
	var input RegisterInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	user, err := h.service.Register(c.Request.Context(), input)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusCreated, user)
}

func (h *Handler) login(c *gin.Context) {
	var input loginInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	key := strings.ToLower(strings.TrimSpace(input.Email))
	if blocked, wait := h.failures.Blocked(key); blocked {
		c.Header("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		platform.Fail(c, platform.ErrRateLimited)
		return
	}
	tokens, err := h.service.Login(c.Request.Context(), input.Email, input.Password)
	if errors.Is(err, errBadCredentials) {
		h.failures.RecordFailure(key)
	}
	if err != nil {
		platform.Fail(c, err)
		return
	}
	h.failures.Reset(key)
	platform.OK(c, http.StatusOK, tokens)
}

func (h *Handler) refresh(c *gin.Context) {
	var input refreshInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	tokens, err := h.service.Refresh(c.Request.Context(), input.RefreshToken)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, tokens)
}

func (h *Handler) logout(c *gin.Context) {
	var input refreshInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if err := h.service.Logout(c.Request.Context(), platform.CurrentUser(c).ID, input.RefreshToken); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) me(c *gin.Context) {
	user, err := h.service.Me(c.Request.Context(), platform.CurrentUser(c).ID)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, profileResponse(user))
}

func (h *Handler) updateProfile(c *gin.Context) {
	var input UpdateProfileInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	user, err := h.service.UpdateProfile(c.Request.Context(), platform.CurrentUser(c).ID, input)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, profileResponse(user))
}

func (h *Handler) changePassword(c *gin.Context) {
	var input ChangePasswordInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if err := h.service.ChangePassword(c.Request.Context(), platform.CurrentUser(c).ID, input); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func profileResponse(user User) gin.H {
	return gin.H{
		"id":             user.PublicID,
		"email":          user.Email,
		"full_name":      user.FullName,
		"phone":          user.Phone,
		"role":           user.Role,
		"email_verified": user.EmailVerified,
		"permissions":    platform.PermissionsFor(user.Role),
	}
}

func (h *Handler) forgotPassword(c *gin.Context) {
	var input forgotPasswordInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if err := h.service.ForgotPassword(c.Request.Context(), input.Email); err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusAccepted, gin.H{"message": "If that email is registered, a reset link has been sent"})
}

func (h *Handler) resetPassword(c *gin.Context) {
	var input resetPasswordInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if err := h.service.ResetPassword(c.Request.Context(), input.Token, input.NewPassword); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) verifyEmail(c *gin.Context) {
	var input tokenInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if err := h.service.VerifyEmail(c.Request.Context(), input.Token); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) resendVerification(c *gin.Context) {
	if err := h.service.ResendVerification(c.Request.Context(), platform.CurrentUser(c).ID); err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusAccepted, gin.H{"message": "If the email is not verified yet, a new link has been sent"})
}
