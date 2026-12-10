package app

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/docs"
	"go-rent/api/internal/access"
	"go-rent/api/internal/audit"
	"go-rent/api/internal/auth"
	"go-rent/api/internal/booking"
	"go-rent/api/internal/car"
	"go-rent/api/internal/commission"
	"go-rent/api/internal/fleet"
	"go-rent/api/internal/mailer"
	"go-rent/api/internal/member"
	"go-rent/api/internal/notify"
	"go-rent/api/internal/payment"
	"go-rent/api/internal/platform"
	"go-rent/api/internal/promotion"
	"go-rent/api/internal/report"
	"go-rent/api/internal/settings"
	"go-rent/api/internal/theme"
	"go-rent/api/internal/today"
)

const loginLockoutWindow = 15 * time.Minute

func NewRouter(pool *pgxpool.Pool, config platform.Config) *gin.Engine {
	return NewRouterWithMailer(pool, config, mailer.New(mailer.Config{
		Host: config.SMTPHost, Port: config.SMTPPort, User: config.SMTPUser, Password: config.SMTPPassword, From: config.SMTPFrom,
	}))
}

func NewRouterWithMailer(pool *pgxpool.Pool, config platform.Config, sender mailer.Sender) *gin.Engine {
	platform.UseTagNames()

	router := gin.New()
	if err := router.SetTrustedProxies(config.TrustedProxies); err != nil {
		panic(err)
	}
	router.HandleMethodNotAllowed = true
	router.NoRoute(func(c *gin.Context) { platform.Fail(c, platform.ErrRouteNotFound) })
	router.NoMethod(func(c *gin.Context) { platform.Fail(c, platform.ErrMethodNotAllowed) })
	auditService := audit.NewService(pool)
	router.Use(
		platform.RequestID(),
		platform.RequestLogger(gin.DefaultWriter),
		platform.Recovery(gin.DefaultErrorWriter),
		platform.SecurityHeaders(),
		platform.CORS(config.CORSAllowedOrigins),
		platform.MaxBody(platform.MaxJSONBodyBytes),
		auditService.Middleware(),
	)
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "version": platform.Version})
	})
	router.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(200, "application/yaml; charset=utf-8", docs.Spec)
	})
	router.GET("/docs", func(c *gin.Context) {
		c.Data(200, "text/html; charset=utf-8", docs.Page)
	})
	sweepHolds := func(c *gin.Context) {
		secret := os.Getenv("CRON_SECRET")
		if secret == "" || (c.GetHeader("X-Cron-Secret") != secret && c.GetHeader("Authorization") != "Bearer "+secret) {
			c.Status(http.StatusUnauthorized)
			return
		}
		svc := booking.NewService(booking.NewRepository(pool))
		expired, err := svc.ExpireStaleHolds(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		_, _ = svc.PurgeIdempotencyKeys(c.Request.Context())
		_, _, _ = auditService.PurgeExpired(c.Request.Context())
		c.JSON(http.StatusOK, gin.H{"status": "ok", "expired": expired})
	}
	router.GET("/internal/sweep-holds", sweepHolds)
	router.POST("/internal/sweep-holds", sweepHolds)

	public := router.Group("/api/v1")
	authRepository := auth.NewRepository(pool)
	authed := public.Group("", platform.Auth(config.JWTSecret, authRepository.ResolveUser))
	settingsService := settings.NewService(settings.NewRepository(pool))
	sender = mailer.WithFooter(sender, emailFooter(settingsService))

	authLimit := platform.RateLimit(platform.NewRateLimiter(config.RateLimitAuthPerMinute, time.Minute), platform.KeyByIP)
	accountLimit := platform.RateLimit(platform.NewRateLimiter(config.RateLimitAuthPerMinute, time.Minute), platform.KeyByUser)
	writeLimit := platform.RateLimit(platform.NewRateLimiter(config.RateLimitWritePerMinute, time.Minute), platform.KeyByUser)

	authService := auth.NewService(authRepository, config.JWTSecret, config.AccessTTL, config.RefreshTTL).WithMailer(sender, config.AppURL).WithHashCost(config.BcryptCost)
	loginFailures := platform.NewFailureLimiter(config.LoginFailuresAllowed, loginLockoutWindow)
	auth.NewHandler(authService, loginFailures).RegisterRoutes(public, authed, authLimit, accountLimit)
	car.NewHandler(car.NewService(car.NewRepository(pool))).RegisterRoutes(public)
	promotion.NewHandler(promotion.NewService(pool)).RegisterRoutes(public)
	notifier := notify.New(pool, sender)
	midtrans := payment.NewMidtransClient(config.MidtransBaseURL, config.MidtransAPIURL, config.MidtransServerKey)
	paymentService := payment.NewService(payment.NewRepository(pool), midtrans, midtrans, config.MidtransServerKey, config.MidtransSignatureKey).
		WithNotifier(notifier).WithCommission(commissionRules{settings: settingsService})
	payment.NewHandler(paymentService).RegisterRoutes(public, authed, writeLimit)

	accessService := access.NewService(pool)
	if err := accessService.Load(context.Background()); err != nil {
		log.Printf("role permissions not loaded, the built-in defaults stay in force: %v", err)
	}
	access.NewHandler(accessService).RegisterRoutes(authed, writeLimit)
	audit.NewHandler(auditService).RegisterRoutes(authed, writeLimit)
	theme.NewHandler(theme.NewService(pool)).RegisterRoutes(public, authed, writeLimit)
	settingsHandler := settings.NewHandler(settingsService)
	settingsHandler.RegisterRoutes(authed, writeLimit)
	settingsHandler.RegisterPublicRoutes(public)
	promotionAdmin := promotion.NewAdminHandler(promotion.NewAdminService(pool, photoStorage(config)))
	promotionAdmin.RegisterRoutes(authed, writeLimit)
	promotionAdmin.RegisterPublicRoutes(public)
	commission.NewHandler(commission.NewService(commission.NewRepository(pool)).WithDueDays(commissionDueDays(settingsService))).RegisterRoutes(authed, writeLimit)

	bookingHandler := booking.NewHandler(booking.NewService(booking.NewRepository(pool)).WithPaymentCanceller(paymentService).WithNotifier(notifier).WithRules(bookingRules{settings: settingsService}).WithPrivateStorage(documentStorage(config)))
	bookingHandler.RegisterRoutes(authed, writeLimit)
	bookingHandler.RegisterAdminRoutes(authed)

	fleet.NewHandler(fleet.NewService(fleet.NewRepository(pool), photoStorage(config)).WithPrivateStorage(documentStorage(config))).RegisterRoutes(authed)
	member.NewHandler(member.NewService(pool, documentStorage(config), notifier, memberDeposit(settingsService))).RegisterRoutes(authed, writeLimit)
	report.NewHandler(report.NewService(report.NewRepository(pool))).RegisterRoutes(authed)
	today.NewHandler(today.NewService(pool)).RegisterRoutes(authed)

	return router
}

func photoStorage(config platform.Config) fleet.Storage {
	if config.SupabaseURL == "" || config.SupabaseServiceKey == "" {
		return nil
	}
	return fleet.NewSupabaseStorage(config.SupabaseURL, config.SupabaseServiceKey, config.SupabaseBucket)
}

func documentStorage(config platform.Config) fleet.PrivateStorage {
	if config.SupabaseURL == "" || config.SupabaseServiceKey == "" || config.SupabasePrivateBucket == "" {
		if config.PrivateStorageDir != "" {
			return fleet.NewLocalStorage(config.PrivateStorageDir)
		}
		return nil
	}
	return fleet.NewSupabaseStorage(config.SupabaseURL, config.SupabaseServiceKey, config.SupabasePrivateBucket)
}
