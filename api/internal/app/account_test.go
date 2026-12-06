package app_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"go-rent/api/internal/auth"
	"go-rent/api/internal/platform"
)

func TestUpdateProfile(t *testing.T) {
	reset(t)
	userID, token := newUser(t, "budi@example.com", "customer")
	_, other := newUser(t, "sari@example.com", "customer")

	t.Run("updates the name only", func(t *testing.T) {
		r := call(t, "PATCH", "/me", token, map[string]any{"full_name": "  Budi Santoso  "})
		expectStatus(t, r, 200)
		eq(t, r.str("data", "full_name"), "Budi Santoso", "trimmed name")
		eq(t, r.str("data", "email"), "budi@example.com", "email is untouched")
		if len(r.get("data", "permissions").([]any)) == 0 {
			t.Fatal("the response carries the permissions like GET /me")
		}
	})
	t.Run("updates the phone only and keeps the name", func(t *testing.T) {
		r := call(t, "PATCH", "/me", token, map[string]any{"phone": " 0812 3456 "})
		expectStatus(t, r, 200)
		eq(t, r.str("data", "phone"), "0812 3456", "trimmed phone")
		eq(t, r.str("data", "full_name"), "Budi Santoso", "name is untouched")
	})
	t.Run("an empty or blank phone clears it", func(t *testing.T) {
		for _, blank := range []string{"", "   "} {
			expectStatus(t, call(t, "PATCH", "/me", token, map[string]any{"phone": "0811"}), 200)
			r := call(t, "PATCH", "/me", token, map[string]any{"phone": blank})
			expectStatus(t, r, 200)
			if r.get("data", "phone") != nil {
				t.Fatalf("phone %q must be cleared to null, got %v", blank, r.get("data", "phone"))
			}
		}
	})
	t.Run("persists and is visible in GET /me", func(t *testing.T) {
		expectStatus(t, call(t, "PATCH", "/me", token, map[string]any{"full_name": "Budi S", "phone": "0899"}), 200)
		me := call(t, "GET", "/me", token, nil)
		eq(t, me.str("data", "full_name"), "Budi S", "name")
		eq(t, me.str("data", "phone"), "0899", "phone")
		eq(t, scalar[string](t, "SELECT full_name FROM users WHERE id = $1", userID), "Budi S", "database")
	})
	t.Run("does not change other users", func(t *testing.T) {
		eq(t, call(t, "GET", "/me", other, nil).str("data", "full_name"), "Test sari@example.com", "other user")
	})
	t.Run("rejects invalid input", func(t *testing.T) {
		bad := []any{
			map[string]any{}, map[string]any{"full_name": nil}, map[string]any{"full_name": ""},
			map[string]any{"full_name": "   "}, map[string]any{"full_name": strings.Repeat("a", 101)},
			map[string]any{"phone": strings.Repeat("1", 21)}, map[string]any{"full_name": 12}, "{",
		}
		for _, body := range bad {
			expectError(t, call(t, "PATCH", "/me", token, body), 400, "invalid_request")
		}
		eq(t, call(t, "GET", "/me", token, nil).str("data", "full_name"), "Budi S", "nothing changed")
	})
	t.Run("ignores attempts to change role or email", func(t *testing.T) {
		r := call(t, "PATCH", "/me", token, map[string]any{"full_name": "Budi", "role": "admin", "email": "x@example.com"})
		expectStatus(t, r, 200)
		eq(t, r.str("data", "role"), "customer", "role")
		eq(t, r.str("data", "email"), "budi@example.com", "email")
	})
	t.Run("requires authentication", func(t *testing.T) {
		expectError(t, call(t, "PATCH", "/me", "", map[string]any{"full_name": "X"}), 401, "unauthorized")
	})
}

func TestChangePassword(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	_, refresh := loginPair(t, "budi@example.com")
	_, secondDeviceRefresh := loginPair(t, "budi@example.com")
	change := func(current, next string) response {
		return call(t, "POST", "/me/password", token, map[string]any{"current_password": current, "new_password": next})
	}

	t.Run("rejects a wrong current password without changing anything", func(t *testing.T) {
		r := change("wrong-password", "brand-new-pass")
		expectError(t, r, 400, "invalid_request")
		if r.get("error", "details", "current_password") == nil {
			t.Fatal("details must name current_password")
		}
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": testPass}), 200)
	})
	t.Run("rejects an unusable new password", func(t *testing.T) {
		for _, next := range []string{testPass, "short", strings.Repeat("a", 73), ""} {
			expectError(t, change(testPass, next), 400, "invalid_request")
		}
		expectError(t, call(t, "POST", "/me/password", token, map[string]any{"new_password": "brand-new-pass"}), 400, "invalid_request")
		expectError(t, call(t, "POST", "/me/password", token, map[string]any{"current_password": testPass}), 400, "invalid_request")
		expectError(t, call(t, "POST", "/me/password", token, "{"), 400, "invalid_request")
		eq(t, scalar[int](t, "SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NOT NULL"), 0, "failed attempts revoke nothing")
	})
	t.Run("requires authentication", func(t *testing.T) {
		expectError(t, call(t, "POST", "/me/password", "", map[string]any{"current_password": testPass, "new_password": "brand-new-pass"}), 401, "unauthorized")
	})
	t.Run("succeeds, switches the password and signs out every session", func(t *testing.T) {
		expectStatus(t, change(testPass, "brand-new-pass"), 204)

		expectError(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": testPass}), 401, "unauthorized")
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": "brand-new-pass"}), 200)
		expectError(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": refresh}), 401, "unauthorized")
		expectError(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": secondDeviceRefresh}), 401, "unauthorized")
		eq(t, scalar[int](t, "SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NULL"), 1, "only the token from the new login is active")
	})
	t.Run("the stored hash is bcrypt and the new password works for a second change", func(t *testing.T) {
		hash := scalar[string](t, "SELECT password_hash FROM users WHERE email = 'budi@example.com'")
		if !strings.HasPrefix(hash, "$2") || strings.Contains(hash, "brand-new-pass") {
			t.Fatalf("unexpected hash %q", hash)
		}
		expectStatus(t, change("brand-new-pass", "another-new-pass"), 204)
	})
}

func TestCreateStaff(t *testing.T) {
	reset(t)
	service := auth.NewService(auth.NewRepository(testPool), "", 0, 0)
	ctx := context.Background()

	t.Run("creates admin, management and superadmin users who can sign in with the right permissions", func(t *testing.T) {
		for _, role := range []string{"admin", "management", "superadmin"} {
			user, err := service.CreateStaff(ctx, role+"@example.com", "staff-pass-1", "  Staff "+role+"  ", role)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, user.Role, role, "role")
			eq(t, user.FullName, "Staff "+role, "trimmed name")
			r := call(t, "POST", "/auth/login", "", map[string]any{"email": role + "@example.com", "password": "staff-pass-1"})
			expectStatus(t, r, 200)
			eq(t, r.str("data", "user", "role"), role, "role in the login response")
			me := call(t, "GET", "/me", r.str("data", "access_token"), nil)
			eq(t, me.str("data", "role"), role, "role in /me")
		}
		eq(t, scalar[string](t, "SELECT left(password_hash, 2) FROM users WHERE email = 'admin@example.com'"), "$2", "bcrypt")
	})
	t.Run("rejects invalid arguments", func(t *testing.T) {
		cases := []struct{ name, email, password, fullName, role string }{
			{"customer role", "a@example.com", "staff-pass-1", "A", "customer"},
			{"unknown role", "a@example.com", "staff-pass-1", "A", "root"},
			{"empty role", "a@example.com", "staff-pass-1", "A", ""},
			{"email without domain", "a", "staff-pass-1", "A", "admin"},
			{"email with display name", "A <a@example.com>", "staff-pass-1", "A", "admin"},
			{"email with spaces", " a@example.com ", "staff-pass-1", "A", "admin"},
			{"password too short", "a@example.com", "short", "A", "admin"},
			{"password longer than bcrypt allows", "a@example.com", strings.Repeat("a", 73), "A", "admin"},
			{"blank name", "a@example.com", "staff-pass-1", "   ", "admin"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := service.CreateStaff(ctx, tc.email, tc.password, tc.fullName, tc.role); err == nil {
					t.Fatal("must be rejected")
				}
			})
		}
		eq(t, scalar[int](t, "SELECT count(*) FROM users"), 3, "no extra users were created")
	})
	t.Run("rejects a duplicate email regardless of case", func(t *testing.T) {
		_, err := service.CreateStaff(ctx, "ADMIN@example.com", "staff-pass-1", "Dup", "admin")
		if !errors.Is(err, auth.ErrEmailTaken) {
			t.Fatalf("want ErrEmailTaken, got %v", err)
		}
	})
}

func TestCreateUserCommand(t *testing.T) {
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on PATH")
	}
	reset(t)
	binary := t.TempDir() + "/createuser.exe"
	build := exec.Command(goBinary, "build", "-o", binary, "../../cmd/createuser")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, output)
	}
	run := func(env []string, args ...string) (string, int) {
		command := exec.Command(binary, args...)
		command.Env = append(os.Environ(), env...)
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
	databaseEnv := []string{"DATABASE_URL=" + testDatabaseURL, "STAFF_PASSWORD="}

	t.Run("prints usage and exits with 2 when arguments are missing", func(t *testing.T) {
		output, code := run(databaseEnv, "-email", "a@example.com")
		eq(t, code, 2, "exit code")
		if !strings.Contains(output, "usage:") {
			t.Fatalf("expected usage, got %q", output)
		}
	})
	t.Run("generates a password and shows it once", func(t *testing.T) {
		output, code := run(databaseEnv, "-email", "gen@example.com", "-name", "Generated Admin", "-role", "admin")
		eq(t, code, 0, "exit code")
		const marker = "generated password (shown once): "
		index := strings.Index(output, marker)
		if index < 0 {
			t.Fatalf("expected the generated password in %q", output)
		}
		password := strings.TrimSpace(output[index+len(marker):])
		if len(password) < 20 {
			t.Fatalf("generated password too short: %q", password)
		}
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "gen@example.com", "password": password}), 200)
	})
	t.Run("uses STAFF_PASSWORD and never prints it", func(t *testing.T) {
		output, code := run([]string{"DATABASE_URL=" + testDatabaseURL, "STAFF_PASSWORD=my-chosen-pass"},
			"-email", "own@example.com", "-name", "Own Password", "-role", "management")
		eq(t, code, 0, "exit code")
		if strings.Contains(output, "my-chosen-pass") || strings.Contains(output, "generated password") {
			t.Fatalf("the password must not be printed: %q", output)
		}
		r := call(t, "POST", "/auth/login", "", map[string]any{"email": "own@example.com", "password": "my-chosen-pass"})
		expectStatus(t, r, 200)
		eq(t, r.str("data", "user", "role"), "management", "role")
	})
	t.Run("creates a superadmin who can open the settings", func(t *testing.T) {
		_, code := run([]string{"DATABASE_URL=" + testDatabaseURL, "STAFF_PASSWORD=owner-chosen-pass"},
			"-email", "owner@example.com", "-name", "Owner", "-role", "superadmin")
		eq(t, code, 0, "exit code")
		token := call(t, "POST", "/auth/login", "", map[string]any{"email": "owner@example.com", "password": "owner-chosen-pass"}).str("data", "access_token")
		expectStatus(t, call(t, "GET", "/settings", token, nil), 200)
	})
	t.Run("fails with exit code 1 on an invalid role or duplicate email", func(t *testing.T) {
		_, code := run(databaseEnv, "-email", "x@example.com", "-name", "X", "-role", "customer")
		eq(t, code, 1, "invalid role")
		_, code = run(databaseEnv, "-email", "gen@example.com", "-name", "Dup", "-role", "admin")
		eq(t, code, 1, "duplicate email")
		eq(t, scalar[int](t, "SELECT count(*) FROM users"), 3, "only the three valid users exist")
	})
}

func TestPasswordHashCost(t *testing.T) {
	reset(t)
	storedCost := func(email string) int {
		hash := scalar[string](t, "SELECT password_hash FROM users WHERE email = $1", email)
		cost, err := bcrypt.Cost([]byte(hash))
		if err != nil {
			t.Fatal(err)
		}
		return cost
	}
	register := func(router http.Handler, email string) {
		recorder, _ := send(router, "POST", "/auth/register", "", "10.0.0.1:1000", nil,
			map[string]any{"email": email, "password": testPass, "full_name": "Cost"})
		eq(t, recorder.Code, 201, "register status")
	}

	t.Run("without configuration the bcrypt default is used", func(t *testing.T) {
		register(routerWith(func(config *platform.Config) { config.BcryptCost = 0 }), "default@example.com")
		eq(t, storedCost("default@example.com"), bcrypt.DefaultCost, "cost")
	})
	t.Run("a configured cost is used", func(t *testing.T) {
		register(routerWith(func(config *platform.Config) { config.BcryptCost = 6 }), "six@example.com")
		eq(t, storedCost("six@example.com"), 6, "cost")
	})
	t.Run("the test configuration uses the cheap cost", func(t *testing.T) {
		newUser(t, "cheap@example.com", "customer")
		eq(t, storedCost("cheap@example.com"), bcrypt.MinCost, "cost")
	})
	t.Run("a hash of any cost still verifies", func(t *testing.T) {
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "default@example.com", "password": testPass}), 200)
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "six@example.com", "password": testPass}), 200)
	})
}

func TestAdminStaffEndpoints(t *testing.T) {
	reset(t)
	_, superToken := newSuperadmin(t)
	_, adminToken := newUser(t, "admin@example.com", "admin")
	_, customerToken := newUser(t, "cust@example.com", "customer")

	t.Run("requires superadmin permission", func(t *testing.T) {
		expectStatus(t, call(t, "GET", "/admin/staff", "", nil), 401)
		expectStatus(t, call(t, "GET", "/admin/staff", customerToken, nil), 403)
		expectStatus(t, call(t, "GET", "/admin/staff", adminToken, nil), 403)
		expectStatus(t, call(t, "POST", "/admin/staff", adminToken, map[string]any{
			"email": "x@example.com", "password": testPass, "full_name": "X", "role": "admin",
		}), 403)
	})

	t.Run("creates and lists staff accounts", func(t *testing.T) {
		created := call(t, "POST", "/admin/staff", superToken, map[string]any{
			"email":     "mgr@example.com",
			"password":  testPass,
			"full_name": "Manager User",
			"role":      "management",
		})
		expectStatus(t, created, 201)
		eq(t, created.str("data", "email"), "mgr@example.com", "email")
		eq(t, created.str("data", "role"), "management", "role")

		dup := call(t, "POST", "/admin/staff", superToken, map[string]any{
			"email":     "mgr@example.com",
			"password":  testPass,
			"full_name": "Manager Dup",
			"role":      "admin",
		})
		expectStatus(t, dup, 409)

		badRole := call(t, "POST", "/admin/staff", superToken, map[string]any{
			"email":     "bad@example.com",
			"password":  testPass,
			"full_name": "Bad Role",
			"role":      "customer",
		})
		expectStatus(t, badRole, 400)

		list := call(t, "GET", "/admin/staff", superToken, nil)
		expectStatus(t, list, 200)
		if list.length("data") < 3 {
			t.Fatalf("expected at least 3 staff accounts, got %d", list.length("data"))
		}
	})
}
