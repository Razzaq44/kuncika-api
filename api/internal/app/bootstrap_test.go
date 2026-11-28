package app_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootstrapCommand(t *testing.T) {
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on PATH")
	}
	binary := filepath.Join(t.TempDir(), "bootstrap.exe")
	build := exec.Command(goBinary, "build", "-o", binary, "../../cmd/bootstrap")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, output)
	}
	run := func(password string, args ...string) (string, int) {
		command := exec.Command(binary, args...)
		command.Env = append(os.Environ(), "DATABASE_URL="+testDatabaseURL, "STAFF_PASSWORD="+password)
		output, err := command.CombinedOutput()
		code := 0
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(output), code
	}
	profileFile := func(name string) string { return filepath.Join("testdata", "profiles", name+".json") }
	writeFile := func(content string) string {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("prints usage and exits with 2 when arguments are missing", func(t *testing.T) {
		resetDefaults(t)
		for name, args := range map[string][]string{
			"no email":    {},
			"blank email": {"-superadmin-email", ""},
		} {
			output, code := run("bootstrap-pass", args...)
			eq(t, code, 2, name+": exit code")
			if !strings.Contains(output, "usage:") {
				t.Fatalf("%s: expected usage, got %q", name, output)
			}
		}
		output, code := run("", "-superadmin-email", "owner@example.com")
		eq(t, code, 2, "no password: exit code")
		if !strings.Contains(output, "usage:") {
			t.Fatalf("expected usage, got %q", output)
		}
		eq(t, scalar[int](t, "SELECT count(*) FROM users"), 0, "nothing was created")
	})

	t.Run("creates a verified superadmin who can open the settings", func(t *testing.T) {
		resetDefaults(t)
		output, code := run("bootstrap-pass", "-superadmin-email", "owner@example.com", "-superadmin-name", "The Owner")
		eq(t, code, 0, "exit code")
		if !strings.Contains(output, "created superadmin owner@example.com") {
			t.Fatalf("unexpected output %q", output)
		}
		if strings.Contains(output, "bootstrap-pass") {
			t.Fatalf("the password must not be printed: %q", output)
		}
		eq(t, scalar[string](t, "SELECT role FROM users WHERE email = 'owner@example.com'"), "superadmin", "role")
		eq(t, scalar[string](t, "SELECT full_name FROM users WHERE email = 'owner@example.com'"), "The Owner", "name")
		eq(t, scalar[bool](t, "SELECT email_verified_at IS NOT NULL FROM users WHERE email = 'owner@example.com'"), true, "verified")
		eq(t, scalar[int](t, "SELECT count(*) FROM settings"), 0, "no settings without a profile")

		login := call(t, "POST", "/auth/login", "", map[string]any{"email": "owner@example.com", "password": "bootstrap-pass"})
		expectStatus(t, login, 200)
		list := call(t, "GET", settingsPath, login.str("data", "access_token"), nil)
		expectStatus(t, list, 200)
		eq(t, settingValue(list, "booking.max_rental_days"), 30, "the defaults apply")
	})

	for _, name := range []string{"strict", "commission", "branded"} {
		t.Run("applies the "+name+" profile, audited as the superadmin", func(t *testing.T) {
			resetDefaults(t)
			output, code := run("bootstrap-pass", "-superadmin-email", "owner@example.com", "-settings", profileFile(name))
			eq(t, code, 0, "exit code")
			if !strings.Contains(output, "setting ") {
				t.Fatalf("expected the applied settings in %q", output)
			}
			stored := scalar[int](t, "SELECT count(*) FROM settings")
			eq(t, scalar[int](t, "SELECT count(*) FROM settings_audit"), stored, "one audit row per setting")
			eq(t, scalar[int](t, "SELECT count(DISTINCT changed_by) FROM settings_audit WHERE changed_by = (SELECT id FROM users WHERE email = 'owner@example.com')"), 1, "audited as the superadmin")

			token := call(t, "POST", "/auth/login", "", map[string]any{"email": "owner@example.com", "password": "bootstrap-pass"}).str("data", "access_token")
			list := call(t, "GET", settingsPath, token, nil)
			loaded, err := loadProfile(name)
			if err != nil {
				t.Fatal(err)
			}
			for key, value := range loaded.Settings {
				eq(t, fmt.Sprint(settingAny(list, key)), fmt.Sprint(jsonValue(value)), key)
			}
		})
	}

	t.Run("the applied settings change the behaviour of the next request", func(t *testing.T) {
		resetDefaults(t)
		_, code := run("bootstrap-pass", "-superadmin-email", "owner@example.com", "-settings", profileFile("strict"))
		eq(t, code, 0, "exit code")
		_, customer := newUser(t, "budi@example.com", "customer")
		carID := newCar(t, "avanza", 350000, 0)
		expectError(t, book(t, customer, carID, "self_drive", 5, 20), 400, "invalid_request")
		expectStatus(t, book(t, customer, carID, "self_drive", 5, 19), 201)
	})

	t.Run("an invalid profile is rejected before anything is created", func(t *testing.T) {
		bad := map[string]string{
			"unknown key":      `{"settings": {"booking.max_rentals": 5}}`,
			"out of range":     `{"settings": {"booking.max_rental_days": 0}}`,
			"bad combination":  `{"settings": {"refund.full_percent": 40}}`,
			"extra field":      `{"settings": {"booking.hold_minutes": 10}, "note": 1}`,
			"no settings":      `{"description": "empty"}`,
			"empty settings":   `{"settings": {}}`,
			"fractional value": `{"settings": {"booking.hold_minutes": 10.5}}`,
			"not json":         `{`,
		}
		for name, content := range bad {
			t.Run(name, func(t *testing.T) {
				resetDefaults(t)
				_, code := run("bootstrap-pass", "-superadmin-email", "owner@example.com", "-settings", writeFile(content))
				eq(t, code, 1, "exit code")
				eq(t, scalar[int](t, "SELECT count(*) FROM users"), 0, "no superadmin was created")
				eq(t, scalar[int](t, "SELECT count(*) FROM settings"), 0, "no settings were stored")
			})
		}
		t.Run("a missing file", func(t *testing.T) {
			resetDefaults(t)
			_, code := run("bootstrap-pass", "-superadmin-email", "owner@example.com", "-settings", filepath.Join(t.TempDir(), "nope.json"))
			eq(t, code, 1, "exit code")
			eq(t, scalar[int](t, "SELECT count(*) FROM users"), 0, "no superadmin was created")
		})
	})

	t.Run("fails on an invalid email, a short password or a duplicate", func(t *testing.T) {
		resetDefaults(t)
		_, code := run("bootstrap-pass", "-superadmin-email", "not-an-email")
		eq(t, code, 1, "invalid email")
		_, code = run("short", "-superadmin-email", "owner@example.com")
		eq(t, code, 1, "short password")
		eq(t, scalar[int](t, "SELECT count(*) FROM users"), 0, "nothing was created")

		_, code = run("bootstrap-pass", "-superadmin-email", "owner@example.com")
		eq(t, code, 0, "first run")
		_, code = run("bootstrap-pass", "-superadmin-email", "OWNER@example.com", "-settings", profileFile("strict"))
		eq(t, code, 1, "duplicate email in any case")
		eq(t, scalar[int](t, "SELECT count(*) FROM users"), 1, "still one user")
		eq(t, scalar[int](t, "SELECT count(*) FROM settings"), 0, "the second run applied nothing")
	})
}
