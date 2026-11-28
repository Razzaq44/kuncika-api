package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"

	"github.com/joho/godotenv"

	"go-rent/api/internal/auth"
	"go-rent/api/internal/platform"
	"go-rent/api/internal/settings"
)

type profile struct {
	Description string         `json:"description"`
	Settings    map[string]any `json:"settings"`
}

func main() {
	_ = godotenv.Load()
	email := flag.String("superadmin-email", "", "email address of the superadmin")
	name := flag.String("superadmin-name", "Superadmin", "full name of the superadmin")
	settingsPath := flag.String("settings", "", "JSON profile with the initial settings (optional)")
	flag.Parse()

	databaseURL, password := os.Getenv("DATABASE_URL"), os.Getenv("STAFF_PASSWORD")
	if databaseURL == "" || password == "" || *email == "" {
		fmt.Fprintln(os.Stderr, "usage: DATABASE_URL=... STAFF_PASSWORD=... bootstrap -superadmin-email a@b.c [-superadmin-name \"Full Name\"] [-settings profile.json]")
		os.Exit(2)
	}

	var values map[string]any
	if *settingsPath != "" {
		var err error
		if values, err = readSettings(*settingsPath); err != nil {
			log.Fatal(err)
		}
	}

	ctx := context.Background()
	pool, err := platform.NewPool(ctx, databaseURL)
	if err != nil {
		log.Fatalf("connect database: %v", err)
	}
	defer pool.Close()

	user, err := auth.NewService(auth.NewRepository(pool), "", 0, 0).CreateStaff(ctx, *email, password, *name, "superadmin")
	if err != nil {
		log.Fatalf("create superadmin: %v", err)
	}
	fmt.Printf("created superadmin %s\n", user.Email)

	if len(values) == 0 {
		return
	}
	if _, err := settings.NewService(settings.NewRepository(pool)).Update(ctx, user.ID, settings.UpdateInput{Values: values}); err != nil {
		log.Fatalf("apply settings: %v", err)
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Printf("setting %s = %v\n", key, values[key])
	}
}

func readSettings(path string) (map[string]any, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var loaded profile
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if err := decoder.Decode(&loaded); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(loaded.Settings) == 0 {
		return nil, fmt.Errorf("%s has no settings", path)
	}
	if problems := settings.Validate(loaded.Settings); len(problems) > 0 {
		return nil, fmt.Errorf("%s is invalid: %v", path, problems)
	}
	return loaded.Settings, nil
}
