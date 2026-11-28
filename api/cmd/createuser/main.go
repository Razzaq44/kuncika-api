package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/joho/godotenv"

	"go-rent/api/internal/auth"
	"go-rent/api/internal/platform"
)

func main() {
	_ = godotenv.Load()
	email := flag.String("email", "", "email address of the new staff user")
	name := flag.String("name", "", "full name of the new staff user")
	role := flag.String("role", "", "role: admin, management or superadmin")
	flag.Parse()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" || *email == "" || *name == "" || *role == "" {
		fmt.Fprintln(os.Stderr, "usage: DATABASE_URL=... [STAFF_PASSWORD=...] createuser -email a@b.c -name \"Full Name\" -role admin|management|superadmin")
		os.Exit(2)
	}

	password, generated := os.Getenv("STAFF_PASSWORD"), false
	if password == "" {
		raw := make([]byte, 18)
		if _, err := rand.Read(raw); err != nil {
			log.Fatal(err)
		}
		password, generated = base64.RawURLEncoding.EncodeToString(raw), true
	}

	ctx := context.Background()
	pool, err := platform.NewPool(ctx, databaseURL)
	if err != nil {
		log.Fatalf("connect database: %v", err)
	}
	defer pool.Close()

	service := auth.NewService(auth.NewRepository(pool), "", 0, 0)
	user, err := service.CreateStaff(ctx, *email, password, *name, *role)
	if err != nil {
		log.Fatalf("create user: %v", err)
	}

	fmt.Printf("created %s user %s (id %d)\n", user.Role, user.Email, user.ID)
	if generated {
		fmt.Printf("generated password (shown once): %s\n", password)
	}
}
