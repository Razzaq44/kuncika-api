package commission

import "testing"

func TestCalculate(t *testing.T) {
	cases := []struct {
		name string
		base int64
		rule Rule
		want int64
	}{
		{"no rule", 1000000, Rule{}, 0},
		{"percentage", 1050000, Rule{RateBps: 1000}, 105000},
		{"one basis point", 1000000, Rule{RateBps: 1}, 100},
		{"rounded down", 370371, Rule{RateBps: 1000}, 37037},
		{"less than one rupiah rounds to zero", 9999, Rule{RateBps: 1}, 0},
		{"flat fee", 1000000, Rule{FlatFee: 25000}, 25000},
		{"percentage and flat fee", 1000000, Rule{RateBps: 500, FlatFee: 25000}, 75000},
		{"capped at the base", 100000, Rule{FlatFee: 500000}, 100000},
		{"a whole percentage", 100000, Rule{RateBps: 10000}, 100000},
		{"capped when the sum exceeds the base", 100000, Rule{RateBps: 9000, FlatFee: 20000}, 100000},
		{"a zero base", 0, Rule{RateBps: 1000, FlatFee: 5000}, 0},
		{"a large base does not overflow", 2000000000, Rule{RateBps: 10000}, 2000000000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Calculate(tc.base, tc.rule); got != tc.want {
				t.Errorf("Calculate(%d, %+v) = %d, want %d", tc.base, tc.rule, got, tc.want)
			}
		})
	}
}
