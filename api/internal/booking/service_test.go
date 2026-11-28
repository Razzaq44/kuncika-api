package booking

import (
	"errors"
	"fmt"
	"regexp"
	"testing"
	"time"

	"go-rent/api/internal/platform"
)

func TestRefundPercent(t *testing.T) {
	cases := []struct {
		daysBefore int
		want       int
	}{
		{-5, 0}, {0, 0}, {1, 50}, {2, 50}, {3, 100}, {4, 100}, {30, 100},
	}
	for _, tc := range cases {
		if got := RefundPercent(tc.daysBefore); got != tc.want {
			t.Errorf("RefundPercent(%d) = %d, want %d", tc.daysBefore, got, tc.want)
		}
	}
}

func TestDateWIB(t *testing.T) {
	cases := []struct {
		name   string
		moment time.Time
		want   string
	}{
		{"midday UTC", time.Date(2026, 11, 27, 5, 0, 0, 0, time.UTC), "2026-11-27"},
		{"UTC 16:59 is still the same day in WIB", time.Date(2026, 11, 27, 16, 59, 0, 0, time.UTC), "2026-11-27"},
		{"UTC 17:00 is already tomorrow in WIB", time.Date(2026, 11, 27, 17, 0, 0, 0, time.UTC), "2026-11-28"},
		{"UTC 23:59 is already tomorrow in WIB", time.Date(2026, 11, 27, 23, 59, 0, 0, time.UTC), "2026-11-28"},
		{"year change", time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC), "2027-01-01"},
		{"leap year", time.Date(2028, 2, 28, 18, 0, 0, 0, time.UTC), "2028-02-29"},
		{"another zone is converted", time.Date(2026, 11, 27, 20, 0, 0, 0, time.FixedZone("PST", -8*3600)), "2026-11-28"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := dateWIB(tc.moment)
			if got.Format(time.DateOnly) != tc.want {
				t.Errorf("got %s, want %s", got.Format(time.DateOnly), tc.want)
			}
			if got.Location() != time.UTC || got.Hour() != 0 {
				t.Error("the result must be UTC midnight so it can be compared with a date column")
			}
		})
	}
}

func TestMapError(t *testing.T) {
	cases := []struct {
		name string
		in   error
		code string
	}{
		{"not found", ErrNotFound, "not_found"},
		{"car", ErrCarUnavailable, "car_unavailable"},
		{"driver", ErrDriverUnavailable, "driver_unavailable"},
		{"hold limit", ErrHoldLimit, "hold_limit_reached"},
		{"state", ErrInvalidState, "invalid_state"},
		{"started", ErrStarted, "invalid_state"},
		{"wrapped", fmt.Errorf("tx: %w", ErrCarUnavailable), "car_unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var appErr *platform.AppError
			if !errors.As(mapError(tc.in), &appErr) || appErr.Code != tc.code {
				t.Fatalf("want code %s, got %v", tc.code, mapError(tc.in))
			}
			if appErr.Status < 400 || appErr.Status > 499 {
				t.Errorf("status %d must be 4xx", appErr.Status)
			}
		})
	}
	if mapError(nil) != nil {
		t.Error("nil must stay nil")
	}
	unknown := errors.New("connection lost")
	if mapError(unknown) != unknown {
		t.Error("an unknown error must pass through unchanged so it becomes a 500")
	}
}

func TestDriverVisible(t *testing.T) {
	visible := map[string]bool{
		"held": false, "expired": false, "cancelled": false,
		"confirmed": true, "picked_up": true, "returned": true, "completed": true,
	}
	for status, want := range visible {
		if driverVisible(status) != want {
			t.Errorf("driverVisible(%q) = %v, want %v", status, !want, want)
		}
	}
}

func TestNewCode(t *testing.T) {
	pattern := regexp.MustCompile(`^RC-\d{8}-[A-HJ-NP-Z2-9]{6}$`)
	seen := map[string]bool{}
	for range 2000 {
		code := newCode("RC")
		if !pattern.MatchString(code) {
			t.Fatalf("wrong code format: %s", code)
		}
		if seen[code] {
			t.Fatalf("duplicate code: %s", code)
		}
		seen[code] = true
	}
}

func TestPeriodAt(t *testing.T) {
	want := "daterange($2::date, $3::date, '[)')"
	if got := periodAt(2, 3); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestNewCodeUsesThePrefix(t *testing.T) {
	for _, prefix := range []string{"AB", "ACME", "X9", "ABCDEF"} {
		if code := newCode(prefix); !regexp.MustCompile(`^` + prefix + `-\d{8}-[A-HJ-NP-Z2-9]{6}$`).MatchString(code) {
			t.Errorf("wrong code for prefix %s: %s", prefix, code)
		}
	}
}

func TestCodePrefixFallsBackToTheDefault(t *testing.T) {
	if got := codePrefixFor(CreateParams{}); got != "RC" {
		t.Errorf("got %q, want RC", got)
	}
	if got := codePrefixFor(CreateParams{CodePrefix: "ACME"}); got != "ACME" {
		t.Errorf("got %q, want ACME", got)
	}
	if got := DefaultRules().CodePrefix; got != "RC" {
		t.Errorf("the default rules use %q, want RC", got)
	}
}
