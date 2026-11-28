package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/joho/godotenv"

	"go-rent/api/internal/app"
	"go-rent/api/internal/platform"
)

func main() {
	_ = godotenv.Load()
	platform.ApplyGinMode(os.Getenv("GIN_MODE"))
	config := platform.LoadConfig()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := platform.NewPool(ctx, config.DatabaseURL)
	if err != nil {
		log.Fatalf("connect database: %v", err)
	}
	defer pool.Close()

	listener, err := net.Listen("tcp", ":"+config.Port)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	log.Printf("listening on %s", listener.Addr())

	if err := app.Serve(ctx, listener, pool, config); err != nil {
		log.Fatalf("serve: %v", err)
	}
	log.Print("shut down cleanly")
}
