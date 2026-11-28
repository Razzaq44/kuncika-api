package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/booking"
	"go-rent/api/internal/platform"
)

const (
	shutdownTimeout   = 15 * time.Second
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 60 * time.Second

	defaultReadTimeout  = 30 * time.Second
	defaultWriteTimeout = 90 * time.Second
)

func Serve(ctx context.Context, listener net.Listener, pool *pgxpool.Pool, config platform.Config) error {
	sweeperContext, stopSweeper := context.WithCancel(ctx)
	var sweeper sync.WaitGroup
	sweeper.Add(1)
	go func() {
		defer sweeper.Done()
		booking.NewService(booking.NewRepository(pool)).RunHoldSweeper(sweeperContext, 0)
	}()

	server := &http.Server{
		Handler:           NewRouter(pool, config),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       orDefault(config.ReadTimeout, defaultReadTimeout),
		WriteTimeout:      orDefault(config.WriteTimeout, defaultWriteTimeout),
		IdleTimeout:       idleTimeout,
	}
	serveResult := make(chan error, 1)
	go func() { serveResult <- server.Serve(listener) }()

	select {
	case err := <-serveResult:
		stopSweeper()
		sweeper.Wait()
		return err
	case <-ctx.Done():
	}

	shutdownContext, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	err := server.Shutdown(shutdownContext)
	stopSweeper()
	sweeper.Wait()
	if serveErr := <-serveResult; err == nil && !errors.Is(serveErr, http.ErrServerClosed) {
		err = serveErr
	}
	return err
}

func orDefault(value, fallback time.Duration) time.Duration {
	if value <= 0 {
		return fallback
	}
	return value
}
