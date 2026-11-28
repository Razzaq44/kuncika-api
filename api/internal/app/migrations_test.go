package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
)

func TestInitialMigrationIsFrozen(t *testing.T) {
	frozen := map[string]string{
		"../../migrations/000001_init.up.sql":   "fb2eb32de39b04b3590d45dceb7a1a412c97ca55026fc6ccb268c8e9e4d3f497",
		"../../migrations/000001_init.down.sql": "f83931e5a10ba523d99ec949999fa34b2989d691ccfd2b282cedf4bc4cb3c43c",
	}
	for path, want := range frozen {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s changed (sha256 %s). Applied migrations are frozen: add 000002 or later for schema changes", path, got)
		}
	}
}

func TestMigrationsRoundTrip(t *testing.T) {
	ctx := context.Background()
	adminURL := os.Getenv("TEST_ADMIN_DATABASE_URL")
	if adminURL == "" {
		adminURL = "postgres://postgres@localhost:54330/postgres?sslmode=disable"
	}
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)

	name := fmt.Sprintf("rentcar_roundtrip_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")

	databaseURL, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	databaseURL.Path = "/" + name
	databaseURL.Scheme = "pgx5"
	runner, err := migrate.New("file://../../migrations", databaseURL.String())
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()

	for round := 1; round <= 2; round++ {
		if err := runner.Up(); err != nil {
			t.Fatalf("up, round %d: %v", round, err)
		}
		if err := runner.Down(); err != nil {
			t.Fatalf("down, round %d: %v", round, err)
		}
	}

	databaseURL.Scheme = "postgres"
	check, err := pgx.Connect(ctx, databaseURL.String())
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close(ctx)
	var tables int
	if err := check.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'schema_migrations'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatalf("%d tables left after migrating all the way down", tables)
	}
}
