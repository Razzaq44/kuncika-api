package app_test

import (
	"maps"
	"testing"
)

const themePath = "/admin/theme"

func themeBody() map[string]any {
	light := map[string]string{"bg": "#f0f6ff", "surface": "#ffffff", "text": "#1b2737", "muted": "#455264", "line": "#76818f", "rule": "#dbe2eb", "panel": "#deedfe", "panel-line": "#a9c7eb", "brand": "#025ba6", "on-brand": "#ffffff", "brand-text": "#025ba6", "cta": "#fea92f", "on-cta": "#0c1723", "cta-border": "#8c541f", "ink": "#091f3b", "on-ink": "#f1f6fc"}
	dark := map[string]string{"bg": "#091018", "surface": "#131b26", "text": "#e6ecf3", "muted": "#afb8c4", "line": "#748192", "rule": "#252f3a", "panel": "#122438", "panel-line": "#224164", "brand": "#3a9bfd", "on-brand": "#0c1723", "brand-text": "#3a9bfd", "cta": "#fea92f", "on-cta": "#0c1723", "cta-border": "#f6c997", "ink": "#010204", "on-ink": "#e6ecf3"}
	return map[string]any{
		"base":      map[string]string{"text": "#1b2737", "background": "#f0f6ff", "primary": "#025ba6", "secondary": "#deedfe", "accent": "#fea92f"},
		"base_dark": map[string]string{"text": "#e6ecf3", "background": "#091018", "primary": "#3a9bfd", "secondary": "#122438", "accent": "#fea92f"},
		"tokens":    map[string]any{"light": light, "dark": dark},
	}
}

func withToken(body map[string]any, mode, name, value string) map[string]any {
	copy := maps.Clone(body)
	tokens := maps.Clone(copy["tokens"].(map[string]any))
	set := maps.Clone(tokens[mode].(map[string]string))
	if value == "" {
		delete(set, name)
	} else {
		set[name] = value
	}
	tokens[mode] = set
	copy["tokens"] = tokens
	return copy
}

func TestTheDefaultThemeIsNoTheme(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	if call(t, "GET", "/theme", "", nil).get("data", "tokens") != nil {
		t.Fatal("the public theme is empty until one is saved")
	}
	r := call(t, "GET", themePath, token, nil)
	expectStatus(t, r, 200)
	if r.get("data") != nil {
		t.Fatal("no theme is saved yet")
	}
}

func TestOnlyTheSuperadminChangesTheTheme(t *testing.T) {
	resetDefaults(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "management@example.com", "management")
	_, customer := newUser(t, "budi@example.com", "customer")
	for name, token := range map[string]string{"admin": admin, "management": management, "customer": customer} {
		t.Run(name, func(t *testing.T) {
			expectError(t, call(t, "GET", themePath, token, nil), 403, "forbidden")
			expectError(t, call(t, "PUT", themePath, token, themeBody()), 403, "forbidden")
			expectError(t, call(t, "DELETE", themePath, token, nil), 403, "forbidden")
		})
	}
	expectError(t, call(t, "PUT", themePath, "", themeBody()), 401, "unauthorized")
	eq(t, scalar[int](t, "SELECT count(*) FROM site_theme"), 0, "nothing saved")
}

func TestSavingAndResettingTheTheme(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	r := call(t, "PUT", themePath, token, themeBody())
	expectStatus(t, r, 200)
	eq(t, r.str("data", "base", "accent"), "#fea92f", "base color")
	eq(t, r.str("data", "tokens", "light", "brand"), "#025ba6", "light brand")

	public := call(t, "GET", "/theme", "", nil)
	expectStatus(t, public, 200)
	eq(t, public.str("data", "tokens", "dark", "ink"), "#010204", "the storefront reads it without signing in")
	if public.get("data", "base") != nil {
		t.Fatal("the public theme carries only the tokens")
	}

	second := call(t, "PUT", themePath, token, withToken(themeBody(), "light", "cta", "#f58e02"))
	expectStatus(t, second, 200)
	eq(t, scalar[int](t, "SELECT count(*) FROM site_theme"), 1, "one row, replaced")
	eq(t, second.str("data", "tokens", "light", "cta"), "#f58e02", "replaced")

	expectStatus(t, call(t, "DELETE", themePath, token, nil), 204)
	if call(t, "GET", "/theme", "", nil).get("data", "tokens") != nil {
		t.Fatal("a reset brings the default look back")
	}
}

func TestThemeInputIsChecked(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	t.Run("a color that is not a hex value", func(t *testing.T) {
		expectError(t, call(t, "PUT", themePath, token, withToken(themeBody(), "light", "brand", "blue")), 400, "invalid_request")
	})
	t.Run("a token that is missing", func(t *testing.T) {
		expectError(t, call(t, "PUT", themePath, token, withToken(themeBody(), "dark", "ink", "")), 400, "invalid_request")
	})
	t.Run("a token that does not exist", func(t *testing.T) {
		expectError(t, call(t, "PUT", themePath, token, withToken(themeBody(), "light", "glow", "#ffffff")), 400, "invalid_request")
	})
	t.Run("text that cannot be read on its background", func(t *testing.T) {
		r := call(t, "PUT", themePath, token, withToken(themeBody(), "light", "text", "#d0d8e0"))
		expectError(t, r, 400, "invalid_request")
	})
	t.Run("white on a pale action color", func(t *testing.T) {
		expectError(t, call(t, "PUT", themePath, token, withToken(themeBody(), "dark", "on-cta", "#ffffff")), 400, "invalid_request")
	})
	t.Run("a missing body", func(t *testing.T) {
		expectError(t, call(t, "PUT", themePath, token, map[string]any{}), 400, "invalid_request")
	})
	eq(t, scalar[int](t, "SELECT count(*) FROM site_theme"), 0, "nothing was saved")
}

func TestTheDarkColorsAreKeptAndTheBrandMustStandOutFromThePage(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)

	t.Run("a brand color that melts into the page is refused", func(t *testing.T) {
		r := call(t, "PUT", themePath, token, withToken(themeBody(), "dark", "brand", "#0f1a24"))
		expectError(t, r, 400, "invalid_request")
		eq(t, scalar[int](t, "SELECT count(*) FROM site_theme"), 0, "nothing saved")
	})
	t.Run("a bad dark color is refused", func(t *testing.T) {
		body := themeBody()
		body["base_dark"] = map[string]string{"text": "#e6ecf3", "background": "blue", "primary": "#3a9bfd", "secondary": "#122438", "accent": "#fea92f"}
		expectError(t, call(t, "PUT", themePath, token, body), 400, "invalid_request")
	})
	t.Run("the dark colors come back with the light ones", func(t *testing.T) {
		r := call(t, "PUT", themePath, token, themeBody())
		expectStatus(t, r, 200)
		eq(t, r.str("data", "base_dark", "background"), "#091018", "dark background")
		eq(t, r.str("data", "base", "background"), "#f0f6ff", "light background")
		eq(t, call(t, "GET", themePath, token, nil).str("data", "base_dark", "primary"), "#3a9bfd", "read back")
	})
	t.Run("a save without them still works and leaves them empty", func(t *testing.T) {
		body := themeBody()
		delete(body, "base_dark")
		r := call(t, "PUT", themePath, token, body)
		expectStatus(t, r, 200)
		if r.get("data", "base_dark") != nil {
			t.Fatal("the dark colors are empty when none were sent")
		}
	})
}
