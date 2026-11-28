package app_test

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"go-rent/api/internal/platform"
)

func loginPair(t *testing.T, email string) (string, string) {
	t.Helper()
	r := call(t, "POST", "/auth/login", "", map[string]any{"email": email, "password": testPass})
	expectStatus(t, r, 200)
	return r.str("data", "access_token"), r.str("data", "refresh_token")
}

func TestRegister(t *testing.T) {
	reset(t)

	t.Run("succeeds, storing the hash without leaking it", func(t *testing.T) {
		r := call(t, "POST", "/auth/register", "", map[string]any{
			"email": "Budi@Example.com", "password": testPass, "full_name": "Budi", "phone": "0812",
		})
		expectStatus(t, r, 201)
		eq(t, r.str("data", "role"), "customer", "role")
		eq(t, r.str("data", "email"), "Budi@Example.com", "the email is stored as given")
		eq(t, r.str("data", "phone"), "0812", "phone")
		if r.get("data", "password_hash") != nil || r.get("data", "password") != nil {
			t.Fatal("the response must not contain a password or hash")
		}
		hash := scalar[string](t, "SELECT password_hash FROM users WHERE id = $1", r.dbID("users"))
		if hash == testPass || !strings.HasPrefix(hash, "$2") {
			t.Fatalf("the password must be stored as bcrypt, got %q", hash)
		}
	})

	t.Run("the role cannot be set through the body", func(t *testing.T) {
		r := call(t, "POST", "/auth/register", "", map[string]any{
			"email": "sneaky@example.com", "password": testPass, "full_name": "N", "role": "admin",
		})
		expectStatus(t, r, 201)
		eq(t, r.str("data", "role"), "customer", "role")
	})

	t.Run("a password of exactly 72 bytes is accepted", func(t *testing.T) {
		r := call(t, "POST", "/auth/register", "", map[string]any{
			"email": "long@example.com", "password": strings.Repeat("a", 72), "full_name": "P",
		})
		expectStatus(t, r, 201)
	})

	invalid := []struct {
		name  string
		body  any
		field string
	}{
		{"blank email", map[string]any{"password": testPass, "full_name": "A"}, "email"},
		{"email without @", map[string]any{"email": "not-an-email", "password": testPass, "full_name": "A"}, "email"},
		{"password of 7 characters", map[string]any{"email": "a@example.com", "password": "1234567", "full_name": "A"}, "password"},
		{"password of 73 characters (the bcrypt limit)", map[string]any{"email": "a@example.com", "password": strings.Repeat("a", 73), "full_name": "A"}, "password"},
		{"blank name", map[string]any{"email": "a@example.com", "password": testPass}, "full_name"},
		{"broken json", "{", "body"},
		{"body is not an object", "[]", "body"},
		{"wrong type", map[string]any{"email": 123, "password": testPass, "full_name": "A"}, "body"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			r := call(t, "POST", "/auth/register", "", tc.body)
			expectError(t, r, 400, "invalid_request")
			if r.get("error", "details", tc.field) == nil {
				t.Fatalf("details must contain %q, got %v", tc.field, r.get("error", "details"))
			}
		})
	}

	t.Run("a duplicate email in a different case is rejected", func(t *testing.T) {
		r := call(t, "POST", "/auth/register", "", map[string]any{
			"email": "budi@example.com", "password": testPass, "full_name": "Budi 2",
		})
		expectError(t, r, 409, "email_taken")
	})
	t.Run("a failure does not add a user", func(t *testing.T) {
		eq(t, scalar[int](t, "SELECT count(*) FROM users"), 3, "number of users")
	})
}

func TestLogin(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")

	t.Run("succeeds, the email is case-insensitive", func(t *testing.T) {
		r := call(t, "POST", "/auth/login", "", map[string]any{"email": "BUDI@EXAMPLE.COM", "password": testPass})
		expectStatus(t, r, 200)
		eq(t, r.num("data", "expires_in"), 900, "expires_in")
		if r.str("data", "access_token") == "" || r.str("data", "refresh_token") == "" {
			t.Fatal("the token must be filled in")
		}
		if r.get("data", "user", "password_hash") != nil {
			t.Fatal("the hash must not leak")
		}
	})

	t.Run("a wrong password and an unknown email cannot be told apart", func(t *testing.T) {
		wrongPassword := call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": "wrongwrong"})
		unknownEmail := call(t, "POST", "/auth/login", "", map[string]any{"email": "nobody@nowhere.com", "password": "wrongwrong"})
		expectError(t, wrongPassword, 401, "unauthorized")
		expectError(t, unknownEmail, 401, "unauthorized")
		eq(t, wrongPassword.str("error", "message"), unknownEmail.str("error", "message"), "message")
	})

	t.Run("incomplete body", func(t *testing.T) {
		expectError(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com"}), 400, "invalid_request")
		expectError(t, call(t, "POST", "/auth/login", "", "{"), 400, "invalid_request")
	})

	t.Run("every login creates a new refresh token", func(t *testing.T) {
		_, first := loginPair(t, "budi@example.com")
		_, second := loginPair(t, "budi@example.com")
		if first == second {
			t.Fatal("the refresh token must be unique per login")
		}
	})

	t.Run("the refresh token is stored as a hash", func(t *testing.T) {
		_, refresh := loginPair(t, "budi@example.com")
		eq(t, scalar[int](t, "SELECT count(*) FROM refresh_tokens WHERE token_hash = $1", refresh), 0, "the raw token must not be in the database")
		eq(t, scalar[int](t, "SELECT count(*) FROM refresh_tokens WHERE token_hash = $1", platform.HashToken(refresh)), 1, "token hash")
	})
}

func TestAccessTokenValidation(t *testing.T) {
	reset(t)
	id, valid := newUser(t, "budi@example.com", "customer")

	expired, _ := platform.NewAccessToken(testSecret, publicOf("users", id), "customer", -time.Minute)
	otherSecret, _ := platform.NewAccessToken("other-secret", publicOf("users", id), "customer", time.Minute)
	noneAlg, _ := jwt.NewWithClaims(jwt.SigningMethodNone, platform.Claims{
		Role: "admin", RegisteredClaims: jwt.RegisteredClaims{Subject: "1"},
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	unknownUser, _ := platform.NewAccessToken(testSecret, "0b9c3b0e-6f0b-4c6f-8a52-3d2f9a1e7c11", "admin", time.Minute)
	numericSubject, _ := platform.NewAccessToken(testSecret, strconv.FormatInt(id, 10), "customer", time.Minute)
	badSubject, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, platform.Claims{
		Role: "customer", RegisteredClaims: jwt.RegisteredClaims{Subject: "abc", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString([]byte(testSecret))

	rejected := map[string]string{
		"without a token":      "",
		"expired":              expired,
		"different secret":     otherSecret,
		"alg none":             noneAlg,
		"subject is not an id": badSubject,
		"a well formed id that belongs to nobody": unknownUser,
		"an old style numeric subject":            numericSubject,
		"garbage":                                 "not-a-token",
	}
	for name, token := range rejected {
		t.Run(name, func(t *testing.T) {
			expectError(t, call(t, "GET", "/me", token, nil), 401, "unauthorized")
		})
	}

	t.Run("the Authorization scheme must be exactly Bearer", func(t *testing.T) {
		for _, header := range []string{"bearer " + valid, "Token " + valid, valid, "Bearer"} {
			r := callWithRawAuth(t, header)
			expectError(t, r, 401, "unauthorized")
		}
	})

	t.Run("a valid token for a deleted user is rejected", func(t *testing.T) {
		goneID, goneToken := newUser(t, "gone@example.com", "customer")
		expectStatus(t, call(t, "GET", "/me", goneToken, nil), 200)
		mustExec(t, "DELETE FROM users WHERE id = $1", goneID)
		expectError(t, call(t, "GET", "/me", goneToken, nil), 401, "unauthorized")
	})

	t.Run("a valid token is accepted", func(t *testing.T) {
		r := call(t, "GET", "/me", valid, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "id"), publicOf("users", id), "id")
	})
}

func TestMePermissionsFollowRole(t *testing.T) {
	reset(t)
	cases := map[string]struct{ has, lacks string }{
		"customer":   {"booking.create", "car.write"},
		"admin":      {"car.write", "booking.create"},
		"management": {"report.revenue.read", "booking.cancel"},
	}
	for role, tc := range cases {
		t.Run(role, func(t *testing.T) {
			_, token := newUser(t, role+"@example.com", role)
			r := call(t, "GET", "/me", token, nil)
			expectStatus(t, r, 200)
			eq(t, r.str("data", "role"), role, "role")
			permissions, _ := r.get("data", "permissions").([]any)
			set := map[string]bool{}
			for _, permission := range permissions {
				set[permission.(string)] = true
			}
			if !set[tc.has] || set[tc.lacks] {
				t.Fatalf("wrong permissions for %s: %v", role, permissions)
			}
		})
	}
}

func TestRefreshAndLogout(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "budi@example.com", "customer")
	newUser(t, "sari@example.com", "customer")

	t.Run("rotation: the old token is dead, the new token works", func(t *testing.T) {
		_, refresh := loginPair(t, "budi@example.com")
		r := call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": refresh})
		expectStatus(t, r, 200)
		newRefresh := r.str("data", "refresh_token")
		if newRefresh == "" || newRefresh == refresh {
			t.Fatal("must return a new refresh token")
		}
		expectError(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": refresh}), 401, "unauthorized")
		expectStatus(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": newRefresh}), 200)
		expectStatus(t, call(t, "GET", "/me", r.str("data", "access_token"), nil), 200)
	})

	t.Run("an expired, unknown or empty token is rejected", func(t *testing.T) {
		_, refresh := loginPair(t, "budi@example.com")
		mustExec(t, "UPDATE refresh_tokens SET expires_at = now() - interval '1 second' WHERE token_hash = $1", platform.HashToken(refresh))
		expectError(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": refresh}), 401, "unauthorized")
		expectError(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": "unknown"}), 401, "unauthorized")
		expectError(t, call(t, "POST", "/auth/refresh", "", map[string]any{}), 400, "invalid_request")
	})

	t.Run("logout revokes the token", func(t *testing.T) {
		access, refresh := loginPair(t, "budi@example.com")
		expectStatus(t, call(t, "POST", "/auth/logout", access, map[string]any{"refresh_token": refresh}), 204)
		expectError(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": refresh}), 401, "unauthorized")
	})

	t.Run("logout is idempotent", func(t *testing.T) {
		access, refresh := loginPair(t, "budi@example.com")
		expectStatus(t, call(t, "POST", "/auth/logout", access, map[string]any{"refresh_token": refresh}), 204)
		expectStatus(t, call(t, "POST", "/auth/logout", access, map[string]any{"refresh_token": refresh}), 204)
	})

	t.Run("another user cannot revoke someone's token", func(t *testing.T) {
		_, budiRefresh := loginPair(t, "budi@example.com")
		sariAccess, _ := loginPair(t, "sari@example.com")
		expectStatus(t, call(t, "POST", "/auth/logout", sariAccess, map[string]any{"refresh_token": budiRefresh}), 204)
		expectStatus(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": budiRefresh}), 200)
	})

	t.Run("logout needs a login and a body", func(t *testing.T) {
		expectError(t, call(t, "POST", "/auth/logout", "", map[string]any{"refresh_token": "x"}), 401, "unauthorized")
		access, _ := loginPair(t, "budi@example.com")
		expectError(t, call(t, "POST", "/auth/logout", access, map[string]any{}), 400, "invalid_request")
	})

	t.Run("refresh uses the latest role from the database", func(t *testing.T) {
		_, refresh := loginPair(t, "budi@example.com")
		mustExec(t, "UPDATE users SET role = 'admin' WHERE id = $1", userID)
		r := call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": refresh})
		expectStatus(t, r, 200)
		eq(t, r.str("data", "user", "role"), "admin", "role in the response")
		eq(t, call(t, "GET", "/me", r.str("data", "access_token"), nil).str("data", "role"), "admin", "role in the new token")
	})
}

func TestRoleChangesApplyToExistingTokens(t *testing.T) {
	reset(t)
	id, token := newUser(t, "budi@example.com", "customer")
	expectError(t, call(t, "GET", "/admin/cars", token, nil), 403, "forbidden")

	mustExec(t, "UPDATE users SET role = 'admin' WHERE id = $1", id)
	expectStatus(t, call(t, "GET", "/admin/cars", token, nil), 200)
	eq(t, call(t, "GET", "/me", token, nil).str("data", "role"), "admin", "the role is read from the database, not the token")

	mustExec(t, "UPDATE users SET role = 'customer' WHERE id = $1", id)
	expectError(t, call(t, "GET", "/admin/cars", token, nil), 403, "forbidden")
}

func TestAccessTokenDoesNotContainTheDatabaseID(t *testing.T) {
	reset(t)
	id, _ := newUser(t, "budi@example.com", "customer")
	pair := call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": testPass})
	parts := strings.Split(pair.str("data", "access_token"), ".")
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	eq(t, claims["sub"], any(publicOf("users", id)), "the subject is the public id")
	if strings.Contains(string(payload), `"sub":"`+strconv.FormatInt(id, 10)+`"`) {
		t.Fatal("the token must not carry the sequential id")
	}
}
