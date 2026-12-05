package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const settingsPath = "/settings"

func settingValue(r response, key string) int64 {
	for index := 0; index < r.length("data"); index++ {
		if r.str("data", index, "key") == key {
			return r.num("data", index, "value")
		}
	}
	return -1
}

func newSuperadmin(t *testing.T) (int64, string) {
	t.Helper()
	return newUser(t, "owner@example.com", "superadmin")
}

func setSetting(t *testing.T, token string, values map[string]any) response {
	t.Helper()
	return call(t, "PUT", settingsPath, token, map[string]any{"values": values})
}

func auditRows(t *testing.T) int {
	t.Helper()
	return scalar[int](t, "SELECT count(*) FROM settings_audit")
}

func TestSettingsAreSuperadminOnly(t *testing.T) {
	resetDefaults(t)
	_, customer := newUser(t, "budi@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "management@example.com", "management")
	_, superadmin := newSuperadmin(t)
	body := map[string]any{"values": map[string]any{"booking.max_rental_days": 14}}

	for name, token := range map[string]string{"customer": customer, "admin": admin, "management": management} {
		t.Run(name+" is forbidden", func(t *testing.T) {
			expectError(t, call(t, "GET", settingsPath, token, nil), 403, "forbidden")
			expectError(t, call(t, "PUT", settingsPath, token, body), 403, "forbidden")
		})
	}
	t.Run("without a token", func(t *testing.T) {
		expectError(t, call(t, "GET", settingsPath, "", nil), 401, "unauthorized")
		expectError(t, call(t, "PUT", settingsPath, "", body), 401, "unauthorized")
	})
	t.Run("forbidden attempts change nothing", func(t *testing.T) {
		eq(t, scalar[int](t, "SELECT count(*) FROM settings"), 0, "stored settings")
		eq(t, auditRows(t), 0, "audit rows")
	})
	t.Run("the superadmin is allowed", func(t *testing.T) {
		expectStatus(t, call(t, "GET", settingsPath, superadmin, nil), 200)
		expectStatus(t, call(t, "PUT", settingsPath, superadmin, body), 200)
	})
	t.Run("the superadmin may also use the back office", func(t *testing.T) {
		expectStatus(t, call(t, "GET", "/admin/bookings", superadmin, nil), 200)
		expectStatus(t, call(t, "GET", "/reports/summary?from=2026-01-01&to=2026-02-01", superadmin, nil), 200)
	})
}

func TestSettingsListShowsDefaults(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)

	r := call(t, "GET", settingsPath, token, nil)
	expectStatus(t, r, 200)
	eq(t, r.length("data"), 16, "number of settings")
	integers := map[string][4]int64{
		"booking.max_rental_days":     {30, 30, 1, 365},
		"booking.hold_minutes":        {15, 15, 1, 1440},
		"refund.full_min_days_before": {3, 3, 1, 365},
		"refund.full_percent":         {100, 100, 0, 100},
		"refund.partial_percent":      {50, 50, 0, 100},
		"commission.rate_bps":         {0, 0, 0, 10000},
		"commission.flat_fee":         {0, 0, 0, 1000000000},
		"commission.due_days":         {14, 14, 0, 365},
		"driver.daily_wage":           {0, 0, 0, 10000000},
		"booking.member_deposit":      {1000000, 1000000, 0, 100000000},
	}
	texts := map[string]struct {
		value     string
		maxLength int64
	}{
		"booking.code_prefix":  {"RC", 6},
		"email.footer":         {"", 200},
		"general.partner_name": {"", 100},
		"general.address":      {"", 200},
		"general.phone":        {"", 30},
		"general.email":        {"", 100},
	}
	for index := 0; index < r.length("data"); index++ {
		key := r.str("data", index, "key")
		if expected, known := integers[key]; known {
			eq(t, r.str("data", index, "type"), "integer", key+" type")
			eq(t, r.num("data", index, "value"), expected[0], key+" value")
			eq(t, r.num("data", index, "default"), expected[1], key+" default")
			eq(t, r.num("data", index, "min"), expected[2], key+" min")
			eq(t, r.num("data", index, "max"), expected[3], key+" max")
			if r.get("data", index, "max_length") != nil || r.get("data", index, "pattern") != nil {
				t.Fatalf("%s: an integer has no length or pattern", key)
			}
		} else if expected, known := texts[key]; known {
			eq(t, r.str("data", index, "type"), "text", key+" type")
			eq(t, r.str("data", index, "value"), expected.value, key+" value")
			eq(t, r.str("data", index, "default"), expected.value, key+" default")
			eq(t, r.num("data", index, "max_length"), expected.maxLength, key+" max_length")
			if r.str("data", index, "pattern") == "" {
				t.Fatalf("%s: text shows its pattern", key)
			}
			if r.get("data", index, "min") != nil || r.get("data", index, "max") != nil {
				t.Fatalf("%s: text has no range", key)
			}
		} else {
			t.Fatalf("unexpected setting %q", key)
		}
		if r.str("data", index, "description") == "" {
			t.Fatalf("%s needs a description", key)
		}
	}
}

func TestTextSettingsAreStoredAndAudited(t *testing.T) {
	resetDefaults(t)
	superadminID, token := newSuperadmin(t)

	r := setSetting(t, token, map[string]any{"booking.code_prefix": "ACME", "email.footer": "Acme Rentals, Jl. Merdeka 1"})
	expectStatus(t, r, 200)
	eq(t, settingAny(r, "booking.code_prefix"), any("ACME"), "returned prefix")
	eq(t, settingAny(r, "email.footer"), any("Acme Rentals, Jl. Merdeka 1"), "returned footer")
	eq(t, settingAny(call(t, "GET", settingsPath, token, nil), "booking.code_prefix"), any("ACME"), "read back")

	eq(t, scalar[string](t, "SELECT value FROM settings WHERE key = 'booking.code_prefix'"), "ACME", "stored text")
	eq(t, scalar[string](t, "SELECT old_value FROM settings_audit WHERE key = 'booking.code_prefix'"), "RC", "audit old value is the default")
	eq(t, scalar[string](t, "SELECT new_value FROM settings_audit WHERE key = 'booking.code_prefix'"), "ACME", "audit new value")
	eq(t, scalar[string](t, "SELECT old_value FROM settings_audit WHERE key = 'email.footer'"), "", "an empty default is audited as empty")
	eq(t, scalar[int64](t, "SELECT changed_by FROM settings_audit WHERE key = 'booking.code_prefix'"), superadminID, "audit actor")

	t.Run("the same text again records nothing", func(t *testing.T) {
		before := auditRows(t)
		expectStatus(t, setSetting(t, token, map[string]any{"booking.code_prefix": "ACME", "email.footer": "Acme Rentals, Jl. Merdeka 1"}), 200)
		eq(t, auditRows(t), before, "audit rows")
	})
	t.Run("changing the text back is a change", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"booking.code_prefix": "RC", "email.footer": ""}), 200)
		eq(t, scalar[string](t, "SELECT new_value FROM settings_audit WHERE key = 'email.footer' ORDER BY id DESC LIMIT 1"), "", "the footer is cleared")
		eq(t, scalar[string](t, "SELECT old_value FROM settings_audit WHERE key = 'email.footer' ORDER BY id DESC LIMIT 1"), "Acme Rentals, Jl. Merdeka 1", "the old footer")
		eq(t, settingAny(call(t, "GET", settingsPath, token, nil), "email.footer"), any(""), "cleared")
	})
	t.Run("text, accents and symbols survive unchanged", func(t *testing.T) {
		footer := "PT Rental Nusantara — Jl. Kebon Jeruk No. 5, Jakarta · ☎ 021-555 · 'quotes' & \"double\" <b>"
		expectStatus(t, setSetting(t, token, map[string]any{"email.footer": footer}), 200)
		eq(t, settingAny(call(t, "GET", settingsPath, token, nil), "email.footer"), any(footer), "footer")
	})
	t.Run("the boundaries are allowed", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"booking.code_prefix": "AB", "email.footer": strings.Repeat("x", 200)}), 200)
		expectStatus(t, setSetting(t, token, map[string]any{"booking.code_prefix": "ABC123", "email.footer": strings.Repeat("é", 200)}), 200)
	})
}

func TestTextSettingsRejectInvalidInput(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	invalid := map[string]map[string]any{
		"a prefix of one character":       {"booking.code_prefix": "A"},
		"a prefix of seven characters":    {"booking.code_prefix": "ABCDEFG"},
		"a lower-case prefix":             {"booking.code_prefix": "acme"},
		"a prefix with a dash":            {"booking.code_prefix": "AC-ME"},
		"a prefix with a space":           {"booking.code_prefix": "AC ME"},
		"an empty prefix":                 {"booking.code_prefix": ""},
		"a prefix with a newline":         {"booking.code_prefix": "AB\n"},
		"a prefix with an accent":         {"booking.code_prefix": "ÁB"},
		"a number for the prefix":         {"booking.code_prefix": 12},
		"null for the prefix":             {"booking.code_prefix": nil},
		"a list for the prefix":           {"booking.code_prefix": []string{"AB"}},
		"a footer of 201 characters":      {"email.footer": strings.Repeat("a", 201)},
		"a footer with a newline":         {"email.footer": "line one\nline two"},
		"a footer with a carriage return": {"email.footer": "one\rtwo"},
		"a footer with a tab":             {"email.footer": "one\ttwo"},
		"a number for the footer":         {"email.footer": 5},
		"a boolean for the footer":        {"email.footer": true},
		"text for a number":               {"booking.max_rental_days": "14"},
		"a boolean for a number":          {"booking.max_rental_days": true},
		"a fraction for a number":         {"booking.max_rental_days": 14.5},
	}
	for name, values := range invalid {
		t.Run(name, func(t *testing.T) {
			before, audits := scalar[int](t, "SELECT count(*) FROM settings"), auditRows(t)
			r := setSetting(t, token, values)
			expectError(t, r, 400, "invalid_request")
			for key := range values {
				if r.str("error", "details", key) == "" {
					t.Fatalf("the error must name %s: %v", key, r.get("error", "details"))
				}
			}
			eq(t, scalar[int](t, "SELECT count(*) FROM settings"), before, "nothing is stored")
			eq(t, auditRows(t), audits, "nothing is audited")
		})
	}
	t.Run("one bad text rejects a valid number too", func(t *testing.T) {
		expectError(t, setSetting(t, token, map[string]any{"booking.hold_minutes": 30, "booking.code_prefix": "bad"}), 400, "invalid_request")
		eq(t, scalar[int](t, "SELECT count(*) FROM settings WHERE key = 'booking.hold_minutes'"), 0, "the valid value is not applied")
	})
	t.Run("a text for an unknown key is unknown", func(t *testing.T) {
		expectError(t, setSetting(t, token, map[string]any{"brand.name": "Acme"}), 400, "invalid_request")
	})
}

func TestSettingsUpdate(t *testing.T) {
	resetDefaults(t)
	superadminID, token := newSuperadmin(t)

	t.Run("a change is returned, stored and audited", func(t *testing.T) {
		r := setSetting(t, token, map[string]any{"booking.max_rental_days": 14, "refund.partial_percent": 25})
		expectStatus(t, r, 200)
		eq(t, settingValue(r, "booking.max_rental_days"), 14, "returned value")
		eq(t, settingValue(r, "refund.partial_percent"), 25, "returned value")
		eq(t, settingValue(r, "booking.hold_minutes"), 15, "untouched setting keeps its default")

		again := call(t, "GET", settingsPath, token, nil)
		eq(t, settingValue(again, "booking.max_rental_days"), 14, "read back")
		eq(t, scalar[int64](t, "SELECT updated_by FROM settings WHERE key = 'booking.max_rental_days'"), superadminID, "updated_by")
		eq(t, auditRows(t), 2, "one audit row per changed setting")
		eq(t, scalar[int](t, "SELECT old_value::int FROM settings_audit WHERE key = 'booking.max_rental_days'"), 30, "audit old value is the default")
		eq(t, scalar[int](t, "SELECT new_value::int FROM settings_audit WHERE key = 'booking.max_rental_days'"), 14, "audit new value")
		eq(t, scalar[int64](t, "SELECT changed_by FROM settings_audit WHERE key = 'booking.max_rental_days'"), superadminID, "audit actor")
	})
	t.Run("the audit remembers the previous override", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"booking.max_rental_days": 7}), 200)
		eq(t, scalar[int](t, "SELECT old_value::int FROM settings_audit WHERE key = 'booking.max_rental_days' ORDER BY id DESC LIMIT 1"), 14, "old value")
		eq(t, scalar[int](t, "SELECT new_value::int FROM settings_audit WHERE key = 'booking.max_rental_days' ORDER BY id DESC LIMIT 1"), 7, "new value")
	})
	t.Run("sending the current value records nothing", func(t *testing.T) {
		before := auditRows(t)
		expectStatus(t, setSetting(t, token, map[string]any{"booking.max_rental_days": 7, "booking.hold_minutes": 15}), 200)
		eq(t, auditRows(t), before, "audit rows")
		eq(t, scalar[int](t, "SELECT count(*) FROM settings WHERE key = 'booking.hold_minutes'"), 0, "a default is not stored as an override")
	})
	t.Run("changing back to the default is a change", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"booking.max_rental_days": 30}), 200)
		eq(t, scalar[int](t, "SELECT new_value::int FROM settings_audit WHERE key = 'booking.max_rental_days' ORDER BY id DESC LIMIT 1"), 30, "new value")
	})
	t.Run("the boundaries are allowed", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{
			"booking.max_rental_days": 365, "booking.hold_minutes": 1440, "refund.full_min_days_before": 1,
			"refund.full_percent": 0, "refund.partial_percent": 0, "commission.rate_bps": 10000, "commission.flat_fee": 1000000000,
		}), 200)
		expectStatus(t, setSetting(t, token, map[string]any{
			"booking.max_rental_days": 1, "booking.hold_minutes": 1, "refund.full_min_days_before": 365,
			"refund.full_percent": 100, "refund.partial_percent": 100, "commission.rate_bps": 0, "commission.flat_fee": 0,
		}), 200)
	})
}

func TestSettingsRejectInvalidInput(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	invalid := map[string]map[string]any{
		"unknown key":                    {"booking.max_rentals": 5},
		"below the minimum":              {"booking.max_rental_days": 0},
		"above the maximum":              {"booking.max_rental_days": 366},
		"negative":                       {"refund.full_percent": -1},
		"percent above 100":              {"refund.full_percent": 101},
		"hold of zero minutes":           {"booking.hold_minutes": 0},
		"hold longer than a day":         {"booking.hold_minutes": 1441},
		"commission above 100 percent":   {"commission.rate_bps": 10001},
		"negative commission rate":       {"commission.rate_bps": -1},
		"negative flat fee":              {"commission.flat_fee": -1},
		"flat fee above the maximum":     {"commission.flat_fee": 1000000001},
		"partial above full":             {"refund.full_percent": 40, "refund.partial_percent": 60},
		"partial above the default full": {"refund.partial_percent": 101},
	}
	for name, values := range invalid {
		t.Run(name, func(t *testing.T) {
			expectError(t, setSetting(t, token, values), 400, "invalid_request")
			eq(t, scalar[int](t, "SELECT count(*) FROM settings"), 0, "nothing is stored")
			eq(t, auditRows(t), 0, "nothing is audited")
		})
	}

	t.Run("one bad value rejects the whole request", func(t *testing.T) {
		r := setSetting(t, token, map[string]any{"booking.hold_minutes": 30, "booking.max_rental_days": 9999})
		expectError(t, r, 400, "invalid_request")
		if r.str("error", "details", "booking.max_rental_days") == "" {
			t.Fatal("the error must name the offending key")
		}
		eq(t, scalar[int](t, "SELECT count(*) FROM settings"), 0, "the valid value is not applied either")
	})
	t.Run("a combination error names the key to fix", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"refund.full_percent": 60}), 200)
		bad := setSetting(t, token, map[string]any{"refund.partial_percent": 70})
		expectError(t, bad, 400, "invalid_request")
		if !strings.Contains(bad.str("error", "details", "refund.partial_percent"), "refund.full_percent") {
			t.Fatalf("details: %v", bad.get("error", "details"))
		}
	})
	malformed := map[string]any{
		"empty values":     map[string]any{"values": map[string]any{}},
		"missing values":   map[string]any{},
		"values is a list": map[string]any{"values": []int{1}},
		"text value":       map[string]any{"values": map[string]any{"booking.max_rental_days": "14"}},
		"fractional value": map[string]any{"values": map[string]any{"booking.max_rental_days": 14.5}},
		"null value":       map[string]any{"values": map[string]any{"booking.max_rental_days": nil}},
		"broken json":      "{",
	}
	for name, body := range malformed {
		t.Run("malformed: "+name, func(t *testing.T) {
			before := scalar[int](t, "SELECT count(*) FROM settings")
			expectError(t, call(t, "PUT", settingsPath, token, body), 400, "invalid_request")
			eq(t, scalar[int](t, "SELECT count(*) FROM settings"), before, "nothing is stored")
		})
	}
}

func TestSettingsCombinationIsCheckedAgainstStoredValues(t *testing.T) {
	reset(t)
	_, token := newSuperadmin(t)
	expectStatus(t, setSetting(t, token, map[string]any{"refund.partial_percent": 80}), 200)
	expectError(t, setSetting(t, token, map[string]any{"refund.full_percent": 70}), 400, "invalid_request")
	expectStatus(t, setSetting(t, token, map[string]any{"refund.full_percent": 80}), 200)
}

func TestSettingsChangeTheBookingRules(t *testing.T) {
	resetDefaults(t)
	_, superadmin := newSuperadmin(t)
	_, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)

	t.Run("max rental days", func(t *testing.T) {
		expectStatus(t, book(t, customer, carID, "self_drive", 100, 130), 201)
		expectStatus(t, setSetting(t, superadmin, map[string]any{"booking.max_rental_days": 10}), 200)

		tooLong := book(t, customer, carID, "self_drive", 200, 211)
		expectError(t, tooLong, 400, "invalid_request")
		if got := tooLong.str("error", "details", "end_date"); got != "rental length is limited to 10 days" {
			t.Fatalf("the message must show the configured limit, got %q", got)
		}
		expectStatus(t, book(t, customer, carID, "self_drive", 200, 210), 201)

		expectStatus(t, setSetting(t, superadmin, map[string]any{"booking.max_rental_days": 45}), 200)
		expectStatus(t, book(t, customer, carID, "self_drive", 300, 345), 201)
		expectError(t, book(t, customer, carID, "self_drive", 400, 446), 400, "invalid_request")
	})

	t.Run("hold minutes", func(t *testing.T) {
		resetDefaults(t)
		_, superadmin := newSuperadmin(t)
		_, customer := newUser(t, "budi@example.com", "customer")
		carID := newCar(t, "avanza", 350000, 0)

		defaultHold := book(t, customer, carID, "self_drive", 5, 8)
		expectStatus(t, defaultHold, 201)
		eq(t, scalar[int](t, "SELECT round(extract(epoch FROM hold_expires_at - created_at) / 60)::int FROM bookings WHERE id = $1", defaultHold.dbID("bookings")), 15, "default hold")

		expectStatus(t, setSetting(t, superadmin, map[string]any{"booking.hold_minutes": 60}), 200)
		longer := book(t, customer, carID, "self_drive", 20, 23)
		expectStatus(t, longer, 201)
		eq(t, scalar[int](t, "SELECT round(extract(epoch FROM hold_expires_at - created_at) / 60)::int FROM bookings WHERE id = $1", longer.dbID("bookings")), 60, "configured hold")
		eq(t, scalar[int](t, "SELECT round(extract(epoch FROM hold_expires_at - created_at) / 60)::int FROM bookings WHERE id = $1", defaultHold.dbID("bookings")), 15, "an existing hold is not changed")
	})

	t.Run("refund percentages follow the settings", func(t *testing.T) {
		resetDefaults(t)
		_, superadmin := newSuperadmin(t)
		_, customer := newUser(t, "budi@example.com", "customer")
		expectStatus(t, setSetting(t, superadmin, map[string]any{
			"refund.full_min_days_before": 10, "refund.full_percent": 90, "refund.partial_percent": 20,
		}), 200)

		cases := []struct {
			daysBefore int
			want       int64
		}{{30, 900000}, {10, 900000}, {9, 200000}, {1, 200000}}
		for _, tc := range cases {
			t.Run(fmt.Sprintf("%d days before", tc.daysBefore), func(t *testing.T) {
				id := confirmedBooking(t, customer, newCar(t, fmt.Sprintf("refund-%d", tc.daysBefore), 100000, 0), tc.daysBefore, tc.daysBefore+2, 1000000)
				r := call(t, "POST", cancelPath(id), customer, nil)
				expectStatus(t, r, 200)
				eq(t, r.num("data", "refund_amount"), tc.want, "refund")
			})
		}
	})

	t.Run("an admin cancellation follows the same settings", func(t *testing.T) {
		resetDefaults(t)
		_, superadmin := newSuperadmin(t)
		_, admin := newUser(t, "admin@example.com", "admin")
		userID, _ := newUser(t, "budi@example.com", "customer")
		expectStatus(t, setSetting(t, superadmin, map[string]any{"refund.full_percent": 80, "refund.partial_percent": 10}), 200)

		id := insertBooking(t, userID, newCar(t, "admin-rule", 100000, 0), 20, 22, "confirmed")
		addPayment(t, id, 1000000, "paid")
		r := call(t, "POST", adminBookingPath(id, "cancel"), admin, nil)
		expectStatus(t, r, 200)
		eq(t, r.num("data", "refund_amount"), 800000, "refund")
	})

	t.Run("restoring the defaults restores the old behaviour", func(t *testing.T) {
		resetDefaults(t)
		_, superadmin := newSuperadmin(t)
		_, customer := newUser(t, "budi@example.com", "customer")
		expectStatus(t, setSetting(t, superadmin, map[string]any{"refund.full_percent": 50, "refund.partial_percent": 0}), 200)
		expectStatus(t, setSetting(t, superadmin, map[string]any{"refund.full_percent": 100, "refund.partial_percent": 50}), 200)
		id := confirmedBooking(t, customer, newCar(t, "restored", 100000, 0), 7, 9, 1000000)
		r := call(t, "POST", cancelPath(id), customer, nil)
		expectStatus(t, r, 200)
		eq(t, r.num("data", "refund_amount"), 1000000, "refund")
	})
}

func TestConcurrentSettingsUpdatesStayConsistent(t *testing.T) {
	reset(t)
	_, token := newSuperadmin(t)

	for round := 0; round < 40; round++ {
		expectStatus(t, setSetting(t, token, map[string]any{"refund.full_percent": 100, "refund.partial_percent": 40}), 200)

		start := make(chan struct{})
		results := make(chan response, 2)
		for _, values := range []map[string]any{{"refund.full_percent": 40}, {"refund.partial_percent": 90}} {
			go func() {
				<-start
				results <- setSetting(t, token, values)
			}()
		}
		close(start)
		first, second := <-results, <-results

		final := call(t, "GET", settingsPath, token, nil)
		full, partial := settingValue(final, "refund.full_percent"), settingValue(final, "refund.partial_percent")
		if partial > full {
			t.Fatalf("round %d: the stored combination is invalid: partial %d, full %d", round, partial, full)
		}
		if first.status == 200 && second.status == 200 {
			t.Fatalf("round %d: both conflicting updates were accepted", round)
		}
	}
}

func TestSuperadminIsCreatedFromTheCLIOnly(t *testing.T) {
	reset(t)
	r := call(t, "POST", "/auth/register", "", map[string]any{
		"email": "sneaky@example.com", "password": testPass, "full_name": "Sneaky", "role": "superadmin",
	})
	expectStatus(t, r, 201)
	eq(t, scalar[string](t, "SELECT role FROM users WHERE email = 'sneaky@example.com'"), "customer", "registered role")
	expectError(t, call(t, "GET", settingsPath, login(t, "sneaky@example.com"), nil), 403, "forbidden")
}

func settingAny(r response, key string) any {
	for index := 0; index < r.length("data"); index++ {
		if r.str("data", index, "key") == key {
			return r.get("data", index, "value")
		}
	}
	return nil
}

func jsonValue(value any) any {
	if number, ok := value.(json.Number); ok {
		converted, _ := number.Float64()
		return converted
	}
	return value
}

func TestBusinessProfileIsPublicAndFollowsTheSettings(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)

	empty := call(t, "GET", "/business", "", nil)
	expectStatus(t, empty, 200)
	for _, field := range []string{"name", "address", "phone", "email"} {
		if empty.get("data", field) != nil {
			t.Fatalf("%s is null until the partner fills it: %v", field, empty.get("data"))
		}
	}

	expectStatus(t, setSetting(t, token, map[string]any{"general.partner_name": "  Acme Rentals ", "general.phone": "0811 2222", "general.email": "hello@acme.example"}), 200)
	filled := call(t, "GET", "/business", "", nil)
	expectStatus(t, filled, 200)
	eq(t, filled.str("data", "name"), "Acme Rentals", "the name is trimmed")
	eq(t, filled.str("data", "phone"), "0811 2222", "phone")
	eq(t, filled.str("data", "email"), "hello@acme.example", "email")
	if filled.get("data", "address") != nil {
		t.Fatal("an empty setting stays null")
	}

	expectStatus(t, setSetting(t, token, map[string]any{"general.partner_name": ""}), 200)
	if call(t, "GET", "/business", "", nil).get("data", "name") != nil {
		t.Fatal("clearing the name brings back the product name")
	}
}
