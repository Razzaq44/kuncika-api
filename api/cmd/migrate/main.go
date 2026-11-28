package main

import (
	"errors"
	"log"
	"os"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" || len(os.Args) != 2 {
		log.Fatal("usage: DATABASE_URL=... migrate <up|down>")
	}

	runner, err := migrate.New("file://migrations", strings.Replace(databaseURL, "postgres://", "pgx5://", 1))
	if err != nil {
		log.Fatal(err)
	}

	switch os.Args[1] {
	case "up":
		err = runner.Up()
	case "down":
		err = runner.Steps(-1)
	default:
		log.Fatalf("unknown command %q", os.Args[1])
	}
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		log.Fatal(err)
	}
	log.Println("done")
}
