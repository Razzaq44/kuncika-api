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
	router.ServeHTTP(w, r)
}
