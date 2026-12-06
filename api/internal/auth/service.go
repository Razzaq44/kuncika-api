package auth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"go-rent/api/internal/mailer"
	"go-rent/api/internal/platform"
)

type Service struct {
	repo       *Repository
	mailer     mailer.Sender
	appURL     string
	secret     string
	accessTTL  time.Duration
	refreshTTL time.Duration
	hashCost   int
}

type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	User         User   `json:"user"`
}

type RegisterInput struct {
	Email    string  `json:"email" binding:"required,email"`
	Password string  `json:"password" binding:"required,min=8,max=72"`
	FullName string  `json:"full_name" binding:"required"`
	Phone    *string `json:"phone"`
}

var errEmailTaken = platform.NewError(http.StatusConflict, "email_taken", "Email is already registered")
var errBadCredentials = platform.NewError(http.StatusUnauthorized, "unauthorized", "Invalid email or password")
var errInvalidToken = platform.NewError(http.StatusBadRequest, "invalid_token", "This link is invalid, expired or already used")
var errAlreadyVerified = platform.NewError(http.StatusConflict, "already_verified", "Email is already verified")

const (
	purposeVerifyEmail   = "verify_email"
	purposeResetPassword = "reset_password"
	verifyEmailTTL       = 24 * time.Hour
	resetPasswordTTL     = time.Hour
	emailCooldown        = time.Minute
)

func NewService(repo *Repository, secret string, accessTTL, refreshTTL time.Duration) *Service {
	return &Service{repo: repo, secret: secret, accessTTL: accessTTL, refreshTTL: refreshTTL}
}

func (s *Service) Register(ctx context.Context, input RegisterInput) (User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), s.passwordCost())
	if err != nil {
		return User{}, err
	}
	user, err := s.repo.CreateUser(ctx, input.Email, string(hash), input.FullName, input.Phone)
	if errors.Is(err, ErrEmailTaken) {
		return User{}, errEmailTaken
	}
	if err == nil {
		s.sendVerification(ctx, user)
	}
	return user, err
}

func (s *Service) Login(ctx context.Context, email, password string) (TokenPair, error) {
	user, err := s.repo.FindUserByEmail(ctx, email)
	if errors.Is(err, ErrNotFound) {
		return TokenPair{}, errBadCredentials
	}
	if err != nil {
		return TokenPair{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return TokenPair{}, errBadCredentials
	}
	return s.issueTokens(ctx, user)
}

func (s *Service) Refresh(ctx context.Context, refreshToken string) (TokenPair, error) {
	userID, err := s.repo.ConsumeRefreshToken(ctx, platform.HashToken(refreshToken))
	if errors.Is(err, ErrNotFound) {
		return TokenPair{}, platform.ErrUnauthorized
	}
	if err != nil {
		return TokenPair{}, err
	}
	user, err := s.repo.FindUserByID(ctx, userID)
	if err != nil {
		return TokenPair{}, err
	}
	return s.issueTokens(ctx, user)
}

func (s *Service) Logout(ctx context.Context, userID int64, refreshToken string) error {
	return s.repo.RevokeRefreshToken(ctx, userID, platform.HashToken(refreshToken))
}

func (s *Service) Me(ctx context.Context, userID int64) (User, error) {
	user, err := s.repo.FindUserByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return User{}, platform.ErrUnauthorized
	}
	return user, err
}

func (s *Service) issueTokens(ctx context.Context, user User) (TokenPair, error) {
	accessToken, err := platform.NewAccessToken(s.secret, user.PublicID, user.Role, s.accessTTL)
	if err != nil {
		return TokenPair{}, err
	}
	refreshToken, err := platform.NewRefreshToken()
	if err != nil {
		return TokenPair{}, err
	}
	expiresAt := time.Now().Add(s.refreshTTL)
	if err := s.repo.SaveRefreshToken(ctx, user.ID, platform.HashToken(refreshToken), expiresAt); err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int(s.accessTTL.Seconds()),
		User:         user,
	}, nil
}

type UpdateProfileInput struct {
	FullName *string `json:"full_name" binding:"omitempty,min=1,max=100"`
	Phone    *string `json:"phone" binding:"omitempty,max=20"`
}

type ChangePasswordInput struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required,min=8,max=72"`
}

func (s *Service) UpdateProfile(ctx context.Context, userID int64, input UpdateProfileInput) (User, error) {
	if input.FullName == nil && input.Phone == nil {
		return User{}, platform.InvalidRequest(gin.H{"body": "no fields to update"})
	}
	var fullName *string
	if input.FullName != nil {
		trimmed := strings.TrimSpace(*input.FullName)
		if trimmed == "" {
			return User{}, platform.InvalidRequest(gin.H{"full_name": "required"})
		}
		fullName = &trimmed
	}
	var phone *string
	if input.Phone != nil {
		if trimmed := strings.TrimSpace(*input.Phone); trimmed != "" {
			phone = &trimmed
		}
	}
	user, err := s.repo.UpdateProfile(ctx, userID, fullName, input.Phone != nil, phone)
	if errors.Is(err, ErrNotFound) {
		return User{}, platform.ErrUnauthorized
	}
	return user, err
}

func (s *Service) ChangePassword(ctx context.Context, userID int64, input ChangePasswordInput) error {
	user, err := s.repo.FindUserByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return platform.ErrUnauthorized
	}
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(input.CurrentPassword)) != nil {
		return platform.InvalidRequest(gin.H{"current_password": "incorrect"})
	}
	if input.NewPassword == input.CurrentPassword {
		return platform.InvalidRequest(gin.H{"new_password": "must differ from the current password"})
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), s.passwordCost())
	if err != nil {
		return err
	}
	return s.repo.ChangePassword(ctx, userID, string(hash))
}

func (s *Service) CreateStaff(ctx context.Context, email, password, fullName, role string) (User, error) {
	if role != "admin" && role != "management" && role != "superadmin" {
		return User{}, fmt.Errorf("role must be admin, management or superadmin, got %q", role)
	}
	if address, err := mail.ParseAddress(email); err != nil || address.Address != email {
		return User{}, fmt.Errorf("invalid email %q", email)
	}
	if len(password) < 8 || len(password) > 72 {
		return User{}, errors.New("password must be 8 to 72 characters")
	}
	if strings.TrimSpace(fullName) == "" {
		return User{}, errors.New("name is required")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.passwordCost())
	if err != nil {
		return User{}, err
	}
	return s.repo.CreateStaff(ctx, email, string(hash), strings.TrimSpace(fullName), role)
}

func (s *Service) WithMailer(sender mailer.Sender, appURL string) *Service {
	s.mailer = sender
	s.appURL = strings.TrimRight(appURL, "/")
	return s
}

func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	user, err := s.repo.FindUserByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	recent, err := s.repo.HasRecentEmailToken(ctx, user.ID, purposeResetPassword, emailCooldown)
	if err != nil || recent {
		return err
	}
	token, err := s.issueEmailToken(ctx, user.ID, purposeResetPassword, resetPasswordTTL)
	if err != nil {
		return err
	}
	s.deliver(user, "Reset your password", fmt.Sprintf(
		"Hello %s,\n\nWe received a request to reset your password. Open this link within 1 hour to choose a new one:\n\n%s/reset-password?token=%s\n\nIf you did not ask for this, you can ignore this email; your password stays the same.\n",
		user.FullName, s.appURL, token))
	return nil
}

func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), s.passwordCost())
	if err != nil {
		return err
	}
	err = s.repo.ResetPassword(ctx, platform.HashToken(token), string(hash))
	if errors.Is(err, ErrNotFound) {
		return errInvalidToken
	}
	return err
}

func (s *Service) VerifyEmail(ctx context.Context, token string) error {
	err := s.repo.VerifyEmail(ctx, platform.HashToken(token))
	if errors.Is(err, ErrNotFound) {
		return errInvalidToken
	}
	return err
}

func (s *Service) ResendVerification(ctx context.Context, userID int64) error {
	user, err := s.repo.FindUserByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return platform.ErrUnauthorized
	}
	if err != nil {
		return err
	}
	if user.EmailVerified {
		return errAlreadyVerified
	}
	recent, err := s.repo.HasRecentEmailToken(ctx, user.ID, purposeVerifyEmail, emailCooldown)
	if err != nil || recent {
		return err
	}
	s.sendVerification(ctx, user)
	return nil
}

func (s *Service) sendVerification(ctx context.Context, user User) {
	token, err := s.issueEmailToken(ctx, user.ID, purposeVerifyEmail, verifyEmailTTL)
	if err != nil {
		log.Printf("auth: creating verification token for user %d: %v", user.ID, err)
		return
	}
	s.deliver(user, "Verify your email", fmt.Sprintf(
		"Hello %s,\n\nConfirm your email address by opening this link within 24 hours:\n\n%s/verify-email?token=%s\n",
		user.FullName, s.appURL, token))
}

func (s *Service) issueEmailToken(ctx context.Context, userID int64, purpose string, ttl time.Duration) (string, error) {
	token, err := platform.NewRefreshToken()
	if err != nil {
		return "", err
	}
	return token, s.repo.SaveEmailToken(ctx, userID, purpose, platform.HashToken(token), time.Now().Add(ttl))
}

func (s *Service) deliver(user User, subject, text string) {
	if s.mailer == nil {
		return
	}
	mailer.Dispatch(s.mailer, mailer.Message{To: user.Email, Subject: subject, Text: text})
}

func (s *Service) WithHashCost(cost int) *Service {
	s.hashCost = cost
	return s
}

func (s *Service) passwordCost() int {
	if s.hashCost == 0 {
		return bcrypt.DefaultCost
	}
	return s.hashCost
}

func (s *Service) ListStaff(ctx context.Context) ([]User, error) {
	return s.repo.ListStaff(ctx)
}
