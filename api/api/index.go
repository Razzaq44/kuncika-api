package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/app"
	"go-rent/api/internal/booking"
	"go-rent/api/internal/platform"
)

var (
	initOnce sync.Once
	pool     *pgxpool.Pool
	router   *gin.Engine
	initErr  error
)

func setup() {
	if os.Getenv("VERCEL") == "1" && os.Getenv("SYNC_MAILER") == "" {
		_ = os.Setenv("SYNC_MAILER", "true")
	}
	platform.ApplyGinMode(os.Getenv("GIN_MODE"))
	cfg := platform.LoadConfig()
	pool, initErr = platform.NewPool(context.Background(), cfg.DatabaseURL)
	if initErr != nil {
		return
	}
	router = app.NewRouter(pool, cfg)
}

func Handler(w http.ResponseWriter, r *http.Request) {
	initOnce.Do(setup)
	if initErr != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "server initialization failed"})
		return
	}
	if r.URL.Path == "/internal/sweep-holds" {
		handleSweep(w, r)
		return
	}
	router.ServeHTTP(w, r)
}

func handleSweep(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	secret := os.Getenv("CRON_SECRET")
	if secret == "" || (r.Header.Get("X-Cron-Secret") != secret && r.Header.Get("Authorization") != "Bearer "+secret) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	svc := booking.NewService(booking.NewRepository(pool))
	expired, err := svc.ExpireStaleHolds(r.Context())
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_, _ = svc.PurgeIdempotencyKeys(r.Context())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "expired": expired})
}
