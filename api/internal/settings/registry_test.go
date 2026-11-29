package settings

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]any
		bad    []string
	}{
		{"nothing", map[string]any{}, nil},
		{"valid values", map[string]any{KeyMaxRentalDays: 14, KeyHoldMinutes: 20}, nil},
		{"the boundaries", map[string]any{KeyMaxRentalDays: 365, KeyHoldMinutes: 1, KeyFullRefundPercent: 0, KeyPartialRefundPercent: 0}, nil},
		{"unknown key", map[string]any{"booking.max_rentals": 5}, []string{"booking.max_rentals"}},
		{"below the minimum", map[string]any{KeyMaxRentalDays: 0}, []string{KeyMaxRentalDays}},
		{"above the maximum", map[string]any{KeyCommissionRateBps: 10001}, []string{KeyCommissionRateBps}},
		{"several problems", map[string]any{KeyHoldMinutes: 0, "nope": 1}, []string{KeyHoldMinutes, "nope"}},
		{"partial above the default full", map[string]any{KeyPartialRefundPercent: 80, KeyFullRefundPercent: 70}, []string{KeyPartialRefundPercent}},
		{"partial above the default full percent", map[string]any{KeyFullRefundPercent: 40}, []string{KeyPartialRefundPercent}},
		{"partial equal to full", map[string]any{KeyFullRefundPercent: 50}, nil},
		{"a number from JSON", map[string]any{KeyMaxRentalDays: float64(14)}, nil},
		{"a number kept exact by the decoder", map[string]any{KeyMaxRentalDays: json.Number("14")}, nil},
		{"a fraction", map[string]any{KeyMaxRentalDays: 14.5}, []string{KeyMaxRentalDays}},
		{"a fraction from the decoder", map[string]any{KeyMaxRentalDays: json.Number("14.5")}, []string{KeyMaxRentalDays}},
		{"text for a number", map[string]any{KeyMaxRentalDays: "14"}, []string{KeyMaxRentalDays}},
		{"null for a number", map[string]any{KeyMaxRentalDays: nil}, []string{KeyMaxRentalDays}},
		{"a list for a number", map[string]any{KeyMaxRentalDays: []any{1}}, []string{KeyMaxRentalDays}},
		{"a number for text", map[string]any{KeyCodePrefix: 12}, []string{KeyCodePrefix}},
		{"a boolean for text", map[string]any{KeyEmailFooter: true}, []string{KeyEmailFooter}},
		{"a valid prefix", map[string]any{KeyCodePrefix: "ACME"}, nil},
		{"the shortest and longest prefix", map[string]any{KeyCodePrefix: "AB"}, nil},
		{"a prefix of six", map[string]any{KeyCodePrefix: "ABC123"}, nil},
		{"a prefix of one", map[string]any{KeyCodePrefix: "A"}, []string{KeyCodePrefix}},
		{"a prefix of seven", map[string]any{KeyCodePrefix: "ABCDEFG"}, []string{KeyCodePrefix}},
		{"a lower-case prefix", map[string]any{KeyCodePrefix: "acme"}, []string{KeyCodePrefix}},
		{"a prefix with a dash", map[string]any{KeyCodePrefix: "AC-ME"}, []string{KeyCodePrefix}},
		{"an empty prefix", map[string]any{KeyCodePrefix: ""}, []string{KeyCodePrefix}},
		{"a prefix with a newline", map[string]any{KeyCodePrefix: "AB\n"}, []string{KeyCodePrefix}},
		{"a footer", map[string]any{KeyEmailFooter: "Acme Rentals, Jl. Merdeka 1, Jakarta"}, nil},
		{"an empty footer", map[string]any{KeyEmailFooter: ""}, nil},
		{"a footer of 200 characters", map[string]any{KeyEmailFooter: strings.Repeat("a", 200)}, nil},
		{"a footer of 201 characters", map[string]any{KeyEmailFooter: strings.Repeat("a", 201)}, []string{KeyEmailFooter}},
		{"a footer counts characters, not bytes", map[string]any{KeyEmailFooter: strings.Repeat("é", 200)}, nil},
		{"a footer with a newline", map[string]any{KeyEmailFooter: "line one\nline two"}, []string{KeyEmailFooter}},
		{"a footer with a carriage return", map[string]any{KeyEmailFooter: "a\rb"}, []string{KeyEmailFooter}},
		{"a banner with only a headline", map[string]any{KeyBannerTitle: "Year-end rates"}, nil},
		{"a banner headline of 80", map[string]any{KeyBannerTitle: strings.Repeat("a", 80)}, nil},
		{"a banner headline of 81", map[string]any{KeyBannerTitle: strings.Repeat("a", 81)}, []string{KeyBannerTitle}},
		{"a banner text of 201", map[string]any{KeyBannerText: strings.Repeat("a", 201)}, []string{KeyBannerText}},
		{"a banner label of 41", map[string]any{KeyBannerLinkLabel: strings.Repeat("a", 41)}, []string{KeyBannerLinkLabel}},
		{"a banner headline with a newline", map[string]any{KeyBannerTitle: "one\ntwo"}, []string{KeyBannerTitle}},
		{"a banner link to the home page", map[string]any{KeyBannerLink: "/"}, nil},
		{"a banner link with a query", map[string]any{KeyBannerLink: "/?category=suv&from=2026-12-20"}, nil},
		{"a banner link to https", map[string]any{KeyBannerLink: "https://example.com/promo"}, nil},
		{"an empty banner link", map[string]any{KeyBannerLink: ""}, nil},
		{"a banner link with javascript", map[string]any{KeyBannerLink: "javascript:alert(1)"}, []string{KeyBannerLink}},
		{"a banner link over http", map[string]any{KeyBannerLink: "http://example.com"}, []string{KeyBannerLink}},
		{"a protocol-relative banner link", map[string]any{KeyBannerLink: "//example.com"}, []string{KeyBannerLink}},
		{"a banner link with a space", map[string]any{KeyBannerLink: "/a b"}, []string{KeyBannerLink}},
		{"a footer with a control character", map[string]any{KeyEmailFooter: "a\x00b"}, []string{KeyEmailFooter}},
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

func TestEncodeAndDecodeRoundTrip(t *testing.T) {
	for _, definition := range Definitions() {
		stored := encode(definition.Default)
		value, ok := decode(definition, stored)
		if !ok || value != definition.Default {
			t.Errorf("%s: %v -> %q -> %v (%v)", definition.Key, definition.Default, stored, value, ok)
		}
	}
	if value, ok := decode(Definition{Kind: KindInteger}, "not a number"); ok {
		t.Errorf("a corrupted integer must not decode, got %v", value)
	}
	if value, ok := decode(Definition{Kind: KindText}, ""); !ok || value != "" {
		t.Errorf("empty text must decode, got %v %v", value, ok)
	}
}

func TestEveryDefaultIsValid(t *testing.T) {
	for _, definition := range Definitions() {
		if problems := Validate(map[string]any{definition.Key: definition.Default}); len(problems) > 0 {
			t.Errorf("the default of %s is not valid: %v", definition.Key, problems)
		}
		if definition.Description == "" {
			t.Errorf("%s needs a description", definition.Key)
		}
	}
}

func TestNormalizeReturnsCanonicalValues(t *testing.T) {
	values, problems := Normalize(map[string]any{KeyMaxRentalDays: float64(14), KeyHoldMinutes: json.Number("20"), KeyCodePrefix: "ACME"})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if values.Int(KeyMaxRentalDays) != 14 || values.Int(KeyHoldMinutes) != 20 || values.Text(KeyCodePrefix) != "ACME" {
		t.Fatalf("got %v", values)
	}
}

func TestDescribeShowsTheTypes(t *testing.T) {
	list := Describe(effective(Values{}))
	if len(list) != len(Definitions()) {
		t.Fatalf("got %d settings", len(list))
	}
	for _, setting := range list {
		switch setting.Type {
		case KindInteger:
			if setting.Min == nil || setting.Max == nil || setting.MaxLength != nil || setting.Pattern != "" {
				t.Errorf("%s: an integer shows its range only: %+v", setting.Key, setting)
			}
		case KindText:
			if setting.Min != nil || setting.Max != nil || setting.MaxLength == nil || setting.Pattern == "" {
				t.Errorf("%s: text shows its length and pattern only: %+v", setting.Key, setting)
			}
		default:
			t.Errorf("%s has the unknown type %q", setting.Key, setting.Type)
		}
		if setting.Value != setting.Default {
			t.Errorf("%s: a fresh value must be the default", setting.Key)
		}
	}
}
