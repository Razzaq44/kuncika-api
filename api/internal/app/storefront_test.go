package app_test

import (
	"strings"
	"testing"
)

const storefrontPath = "/storefront"

func TestStorefrontHasNoBannerByDefault(t *testing.T) {
	resetDefaults(t)
	r := call(t, "GET", storefrontPath, "", nil)
	expectStatus(t, r, 200)
	if r.get("data", "banner") != nil {
		t.Fatalf("a deployment that set nothing shows no banner: %v", r.get("data", "banner"))
	}
}

func TestStorefrontShowsTheBannerTheSuperadminSets(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	expectStatus(t, setSetting(t, token, map[string]any{
		"storefront.banner_title":      "Year-end rates",
		"storefront.banner_text":       "Book before 20 December and pick up in January.",
		"storefront.banner_link":       "/?category=suv",
		"storefront.banner_link_label": "See SUVs",
	}), 200)

	r := call(t, "GET", storefrontPath, "", nil)
	expectStatus(t, r, 200)
	eq(t, r.str("data", "banner", "title"), "Year-end rates", "title")
	eq(t, r.str("data", "banner", "text"), "Book before 20 December and pick up in January.", "text")
	eq(t, r.str("data", "banner", "link"), "/?category=suv", "link")
	eq(t, r.str("data", "banner", "link_label"), "See SUVs", "label")

	t.Run("anyone can read it, signed in or not", func(t *testing.T) {
		_, customer := newUser(t, "customer@example.com", "customer")
		expectStatus(t, call(t, "GET", storefrontPath, customer, nil), 200)
	})
	t.Run("only the headline is required", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"storefront.banner_text": "", "storefront.banner_link": "", "storefront.banner_link_label": ""}), 200)
		r := call(t, "GET", storefrontPath, "", nil)
		eq(t, r.str("data", "banner", "title"), "Year-end rates", "title")
		eq(t, r.str("data", "banner", "link"), "", "no link")
	})
	t.Run("clearing the headline hides the banner even when the rest is set", func(t *testing.T) {
		expectStatus(t, setSetting(t, token, map[string]any{"storefront.banner_text": "Still here", "storefront.banner_title": ""}), 200)
		if call(t, "GET", storefrontPath, "", nil).get("data", "banner") != nil {
			t.Fatal("no headline means no banner")
		}
	})
}

func TestBannerSettingsRejectUnsafeInput(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	invalid := map[string]map[string]any{
		"a script link":                    {"storefront.banner_link": "javascript:alert(1)"},
		"a data link":                      {"storefront.banner_link": "data:text/html,hi"},
		"a plain http link":                {"storefront.banner_link": "http://example.com"},
		"a protocol-relative link":         {"storefront.banner_link": "//evil.example.com"},
		"a relative link without a slash":  {"storefront.banner_link": "cars"},
		"a link with a space":              {"storefront.banner_link": "/cars now"},
		"an https link with nothing after": {"storefront.banner_link": "https://"},
		"a link with a newline":            {"storefront.banner_link": "/cars\n"},
		"a link of 201 characters":         {"storefront.banner_link": "/" + strings.Repeat("a", 200)},
		"a title of 81 characters":         {"storefront.banner_title": strings.Repeat("a", 81)},
		"a title with a newline":           {"storefront.banner_title": "one\ntwo"},
		"a text of 201 characters":         {"storefront.banner_text": strings.Repeat("a", 201)},
		"a link label of 41 characters":    {"storefront.banner_link_label": strings.Repeat("a", 41)},
		"a number for the title":           {"storefront.banner_title": 5},
	}
	for name, values := range invalid {
		t.Run(name, func(t *testing.T) {
			expectError(t, setSetting(t, token, values), 400, "invalid_request")
			if call(t, "GET", storefrontPath, "", nil).get("data", "banner") != nil {
				t.Fatal("a rejected change must not show a banner")
			}
		})
	}
	t.Run("safe links are accepted", func(t *testing.T) {
		for _, link := range []string{"/", "/?category=suv", "/cars/honda-brio-2023", "https://example.com/promo?x=1"} {
			expectStatus(t, setSetting(t, token, map[string]any{"storefront.banner_link": link}), 200)
		}
	})
}

func TestBannerIsAuditedAndOnlyTheSuperadminCanChangeIt(t *testing.T) {
	resetDefaults(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	expectError(t, setSetting(t, admin, map[string]any{"storefront.banner_title": "Hijack"}), 403, "forbidden")
	if call(t, "GET", storefrontPath, "", nil).get("data", "banner") != nil {
		t.Fatal("an admin cannot publish a banner")
	}
	_, token := newSuperadmin(t)
	expectStatus(t, setSetting(t, token, map[string]any{"storefront.banner_title": "Year-end rates"}), 200)
	eq(t, scalar[string](t, "SELECT new_value FROM settings_audit WHERE key = 'storefront.banner_title'"), "Year-end rates", "audited")
}
