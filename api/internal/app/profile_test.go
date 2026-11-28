package app_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go-rent/api/internal/settings"
)

type profile struct {
	Description string         `json:"description"`
	Settings    map[string]int `json:"settings"`
}

var (
	activeProfile     profile
	activeProfileName = "default"
	profileName       = regexp.MustCompile(`^[a-z0-9-]+$`)
	ciProfileList     = regexp.MustCompile(`profile:\s*\[([^\]]*)\]`)
)

func TestProfileFilesAreValid(t *testing.T) {
	files, err := filepath.Glob("testdata/profiles/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no profile files found: %v", err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		t.Run(name, func(t *testing.T) {
			loaded, err := loadProfile(name)
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Description == "" {
				t.Fatal("a profile needs a description")
			}
			if len(loaded.Settings) == 0 {
				t.Fatal("a profile that changes nothing only repeats the default run")
			}
		})
	}
}

func TestProfileLoaderRejectsBadProfiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bad := map[string]string{
		"unknown-key":     `{"description": "x", "settings": {"booking.max_rentals": 5}}`,
		"out-of-range":    `{"description": "x", "settings": {"booking.max_rental_days": 0}}`,
		"bad-combination": `{"description": "x", "settings": {"refund.full_percent": 40}}`,
		"extra-field":     `{"description": "x", "settings": {"booking.hold_minutes": 10}, "note": 1}`,
		"not-json":        `{`,
	}
	for name, content := range bad {
		write(name, content)
		if _, err := loadProfileFrom(dir, name); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
	valid := `{"description": "x", "settings": {"booking.hold_minutes": 10}}`
	sub := filepath.Join(dir, "profiles")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"strict", "Strict", "a b", ""} {
		if err := os.WriteFile(filepath.Join(sub, name+".json"), []byte(valid), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "outside.json"), []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadProfileFrom(sub, "strict"); err != nil {
		t.Fatalf("a valid profile must load: %v", err)
	}
	for _, name := range []string{"", "../outside", "Strict", "a b"} {
		if _, err := loadProfileFrom(sub, name); err == nil {
			t.Errorf("the name %q must be rejected even though its file exists", name)
		}
	}
	if _, err := loadProfileFrom(dir, "missing"); err == nil {
		t.Error("a missing profile must be rejected")
	}
}

func TestEveryProfileRunsInCI(t *testing.T) {
	workflow, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	match := ciProfileList.FindSubmatch(workflow)
	if match == nil {
		t.Fatal("ci.yml must list the profiles in a `profile: [...]` matrix")
	}
	listed := map[string]bool{}
	for _, name := range strings.Split(string(match[1]), ",") {
		listed[strings.TrimSpace(name)] = true
	}
	files, _ := filepath.Glob("testdata/profiles/*.json")
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		if !listed[name] {
			t.Errorf("profile %q is not in the CI matrix", name)
		}
		delete(listed, name)
	}
	for name := range listed {
		t.Errorf("the CI matrix lists %q, which has no profile file", name)
	}
}

func TestTheActiveProfileIsInForce(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	list := call(t, "GET", settingsPath, superadmin, nil)
	expectStatus(t, list, 200)
	for index := 0; index < list.length("data"); index++ {
		key := list.str("data", index, "key")
		want := list.num("data", index, "default")
		if override, set := activeProfile.Settings[key]; set {
			want = int64(override)
		}
		eq(t, list.num("data", index, "value"), want, activeProfileName+" profile, "+key)
	}
	t.Logf("profile %q is active", activeProfileName)
}

func TestACleanResetIgnoresTheProfile(t *testing.T) {
	resetDefaults(t)
	eq(t, scalar[int](t, "SELECT count(*) FROM settings"), 0, "stored settings")
}

func loadProfile(name string) (profile, error) {
	return loadProfileFrom("testdata/profiles", name)
}

func loadProfileFrom(dir, name string) (profile, error) {
	if !profileName.MatchString(name) {
		return profile{}, fmt.Errorf("profile name %q must be lower-case letters, digits and dashes", name)
	}
	file, err := os.Open(filepath.Join(dir, name+".json"))
	if err != nil {
		return profile{}, err
	}
	defer file.Close()

	var loaded profile
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&loaded); err != nil {
		return profile{}, fmt.Errorf("profile %s: %w", name, err)
	}
	return loaded, checkProfile(name, loaded)
}

func checkProfile(name string, loaded profile) error {
	values := map[string]int{}
	for _, definition := range settings.Definitions() {
		values[definition.Key] = definition.Default
	}
	for key, value := range loaded.Settings {
		definition, known := findDefinition(key)
		if !known {
			return fmt.Errorf("profile %s: unknown setting %q", name, key)
		}
		if value < definition.Min || value > definition.Max {
			return fmt.Errorf("profile %s: %s = %d is outside %d to %d", name, key, value, definition.Min, definition.Max)
		}
		values[key] = value
	}
	if values[settings.KeyPartialRefundPercent] > values[settings.KeyFullRefundPercent] {
		return fmt.Errorf("profile %s: the partial refund percent exceeds the full refund percent", name)
	}
	return nil
}

func findDefinition(key string) (settings.Definition, bool) {
	for _, definition := range settings.Definitions() {
		if definition.Key == key {
			return definition, true
		}
	}
	return settings.Definition{}, false
}

func applyProfile(t *testing.T) {
	t.Helper()
	for key, value := range activeProfile.Settings {
		mustExec(t, "INSERT INTO settings (key, value) VALUES ($1, $2)", key, value)
	}
}

func reset(t *testing.T) {
	t.Helper()
	resetDefaults(t)
	applyProfile(t)
}
