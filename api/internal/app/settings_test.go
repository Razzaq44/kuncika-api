package app_test

import (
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
	t.Run("the superadmin cannot use the back office", func(t *testing.T) {
		expectError(t, call(t, "GET", "/admin/bookings", superadmin, nil), 403, "forbidden")
		expectError(t, call(t, "GET", "/reports/summary?from=2026-01-01&to=2026-02-01", superadmin, nil), 403, "forbidden")
	})
}

func TestSettingsListShowsDefaults(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)

	r := call(t, "GET", settingsPath, token, nil)
	expectStatus(t, r, 200)
	eq(t, r.length("data"), 7, "number of settings")
	want := map[string][4]int64{
		"booking.max_rental_days":     {30, 30, 1, 365},
		"booking.hold_minutes":        {15, 15, 1, 1440},
		"refund.full_min_days_before": {3, 3, 1, 365},
		"refund.full_percent":         {100, 100, 0, 100},
		"refund.partial_percent":      {50, 50, 0, 100},
		"commission.rate_bps":         {0, 0, 0, 10000},
		"commission.flat_fee":         {0, 0, 0, 1000000000},
	}
	for index := 0; index < r.length("data"); index++ {
		key := r.str("data", index, "key")
		expected, known := want[key]
		if !known {
			t.Fatalf("unexpected setting %q", key)
		}
		eq(t, r.num("data", index, "value"), expected[0], key+" value")
		eq(t, r.num("data", index, "default"), expected[1], key+" default")
		eq(t, r.num("data", index, "min"), expected[2], key+" min")
		eq(t, r.num("data", index, "max"), expected[3], key+" max")
		if r.str("data", index, "description") == "" {
			t.Fatalf("%s needs a description", key)
		}
	}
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
		eq(t, scalar[int](t, "SELECT old_value FROM settings_audit WHERE key = 'booking.max_rental_days'"), 30, "audit old value is the default")
		eq(t, scalar[int](t, "SELECT new_value FROM settings_audit WHERE key = 'booking.max_rental_days'"), 14, "audit new value")
		eq(t, scalar[int64](t, "SELECT changed_by FROM settings_audit WHERE key = 'booking.max_rental_days'"), superadminID, "audit actor")
	})
	t.Run("the audit remembers the previous override", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"booking.max_rental_days": 7}), 200)
		eq(t, scalar[int](t, "SELECT old_value FROM settings_audit WHERE key = 'booking.max_rental_days' ORDER BY id DESC LIMIT 1"), 14, "old value")
		eq(t, scalar[int](t, "SELECT new_value FROM settings_audit WHERE key = 'booking.max_rental_days' ORDER BY id DESC LIMIT 1"), 7, "new value")
	})
	t.Run("sending the current value records nothing", func(t *testing.T) {
		before := auditRows(t)
		expectStatus(t, setSetting(t, token, map[string]any{"booking.max_rental_days": 7, "booking.hold_minutes": 15}), 200)
		eq(t, auditRows(t), before, "audit rows")
		eq(t, scalar[int](t, "SELECT count(*) FROM settings WHERE key = 'booking.hold_minutes'"), 0, "a default is not stored as an override")
	})
	t.Run("changing back to the default is a change", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"booking.max_rental_days": 30}), 200)
		eq(t, scalar[int](t, "SELECT new_value FROM settings_audit WHERE key = 'booking.max_rental_days' ORDER BY id DESC LIMIT 1"), 30, "new value")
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
