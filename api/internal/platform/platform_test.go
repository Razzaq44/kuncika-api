package platform

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const unitSecret = "unit-secret"
const subjectID = "0b9c3b0e-6f0b-4c6f-8a52-3d2f9a1e7c11"

func TestPermissionsFor(t *testing.T) {
	cases := []struct {
		role    string
		has     []string
		missing []string
	}{
		{"customer", []string{"booking.create", "booking.cancel_own"}, []string{"car.write", "report.revenue.read", "settings.manage"}},
		{"admin", []string{"car.write", "booking.pickup", "refund.override"}, []string{"booking.create", "report.revenue.read", "report.fleet.read", "settings.manage"}},
		{"management", []string{"report.revenue.read", "report.fleet.read"}, []string{"booking.cancel", "car.write", "booking.create", "settings.manage", "commission.read", "commission.bill"}},
		{"superadmin", []string{"settings.manage", "commission.read", "commission.bill", "car.write", "report.revenue.read", "refund.override", "appearance.manage"}, []string{"booking.create"}},
	}
	for _, tc := range cases {
		t.Run(tc.role, func(t *testing.T) {
			for _, permission := range tc.has {
				if !HasPermission(tc.role, permission) {
					t.Errorf("%s must have %s", tc.role, permission)
				}
			}
			for _, permission := range tc.missing {
				if HasPermission(tc.role, permission) {
					t.Errorf("%s must not have %s", tc.role, permission)
				}
			}
		})
	}
}

func TestUnknownRoleHasNoPermissions(t *testing.T) {
	for _, role := range []string{"", "root", "Admin", "ADMIN"} {
		if HasPermission(role, "car.write") {
			t.Errorf("role %q must not have the permission", role)
		}
		if len(PermissionsFor(role)) != 0 {
			t.Errorf("role %q must have no permissions", role)
		}
	}
}

func TestPermissionsForReturnsCopy(t *testing.T) {
	first := PermissionsFor("customer")
	first[0] = "tampered"
	if slices.Contains(PermissionsFor("customer"), "tampered") {
		t.Fatal("changing the result of PermissionsFor must not change the original map")
	}
}

func TestRolePermissionsHaveNoDuplicatesAndFollowNaming(t *testing.T) {
	for role, permissions := range rolePermissions {
		seen := map[string]bool{}
		for _, permission := range permissions {
			if seen[permission] {
				t.Errorf("%s: duplicate permission %s", role, permission)
			}
			seen[permission] = true
			if !slices.Contains([]byte(permission), '.') {
				t.Errorf("%s: %s does not follow resource.action", role, permission)
			}
		}
	}
}

func TestAccessTokenRoundTrip(t *testing.T) {
	token, err := NewAccessToken(unitSecret, subjectID, "admin", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ParseAccessToken(unitSecret, token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != subjectID || claims.Role != "admin" {
		t.Fatalf("wrong claims: %+v", claims)
	}
}

func TestAccessTokenRejected(t *testing.T) {
	expired, _ := NewAccessToken(unitSecret, subjectID, "admin", -time.Minute)
	otherSecret, _ := NewAccessToken("other-secret", subjectID, "admin", time.Minute)
	valid, _ := NewAccessToken(unitSecret, subjectID, "admin", time.Minute)
	noneAlg, _ := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{Role: "admin"}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	hs512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, Claims{Role: "admin"}).SignedString([]byte(unitSecret))

	cases := map[string]string{
		"expired":          expired,
		"different secret": otherSecret,
		"alg none":         noneAlg,
		"alg HS512":        hs512,
		"empty":            "",
		"garbage":          "not.a.token.at.all",
		"payload changed":  valid[:len(valid)-3] + "abc",
		"only two parts":   "a.b",
	}
	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseAccessToken(unitSecret, token); err == nil {
				t.Fatal("the token should be rejected")
			}
		})
	}
}

func TestRefreshTokens(t *testing.T) {
	seen := map[string]bool{}
	for range 500 {
		token, err := NewRefreshToken()
		if err != nil {
			t.Fatal(err)
		}
		if len(token) != 43 {
			t.Fatalf("token length %d, want 43 (32 bytes base64url)", len(token))
		}
		if seen[token] {
			t.Fatal("duplicate refresh token")
		}
		seen[token] = true
	}
}

func TestHashToken(t *testing.T) {
	if HashToken("abc") != HashToken("abc") {
		t.Fatal("the hash must be deterministic")
	}
	if HashToken("abc") == HashToken("abd") {
		t.Fatal("different inputs must produce different hashes")
	}
	if len(HashToken("abc")) != 64 {
		t.Fatal("the hash must be 64 hex characters")
	}
	if HashToken("abc") == "abc" {
		t.Fatal("the hash must not equal the token")
	}
}

func TestBindErrorFallsBackForNonValidationErrors(t *testing.T) {
	appErr := BindError(errors.New("unexpected EOF"))
	if appErr.Status != 400 || appErr.Code != "invalid_request" {
		t.Fatalf("got %d %s", appErr.Status, appErr.Code)
	}
}

func TestNewErrorHasEmptyDetailsObject(t *testing.T) {
	if NewError(404, "not_found", "x").Details == nil {
		t.Fatal("details must be an empty object, not nil, so the JSON is {}")
	}
}
