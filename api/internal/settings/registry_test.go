package settings

import "testing"

func TestValidate(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]int
		bad    []string
	}{
		{"nothing", map[string]int{}, nil},
		{"valid values", map[string]int{KeyMaxRentalDays: 14, KeyHoldMinutes: 20}, nil},
		{"the boundaries", map[string]int{KeyMaxRentalDays: 365, KeyHoldMinutes: 1, KeyFullRefundPercent: 0, KeyPartialRefundPercent: 0}, nil},
		{"unknown key", map[string]int{"booking.max_rentals": 5}, []string{"booking.max_rentals"}},
		{"below the minimum", map[string]int{KeyMaxRentalDays: 0}, []string{KeyMaxRentalDays}},
		{"above the maximum", map[string]int{KeyCommissionRateBps: 10001}, []string{KeyCommissionRateBps}},
		{"several problems", map[string]int{KeyHoldMinutes: 0, "nope": 1}, []string{KeyHoldMinutes, "nope"}},
		{"partial above the default full", map[string]int{KeyPartialRefundPercent: 80, KeyFullRefundPercent: 70}, []string{KeyPartialRefundPercent}},
		{"partial above the default full percent", map[string]int{KeyFullRefundPercent: 40}, []string{KeyPartialRefundPercent}},
		{"partial equal to full", map[string]int{KeyFullRefundPercent: 50}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := Validate(tc.values)
			if len(problems) != len(tc.bad) {
				t.Fatalf("got %v, want problems for %v", problems, tc.bad)
			}
			for _, key := range tc.bad {
				if problems[key] == "" {
					t.Errorf("missing a problem for %s: %v", key, problems)
				}
			}
		})
	}
}
