package platform

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func corsRouter(origins []string) (*gin.Engine, *int) {
	gin.SetMode(gin.TestMode)
	calls := 0
	router := gin.New()
	router.Use(CORS(origins))
	handler := func(c *gin.Context) {
		calls++
		c.String(http.StatusOK, "ok")
	}
	router.GET("/thing", handler)
	router.POST("/thing", handler)
	return router, &calls
}

func doCORS(router *gin.Engine, method, origin string, extra map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/thing", nil)
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	for key, value := range extra {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestCORSAllowedOriginOnSimpleRequest(t *testing.T) {
	router, calls := corsRouter([]string{"http://localhost:3000", "https://shop.example.com"})
	for _, origin := range []string{"http://localhost:3000", "https://shop.example.com"} {
		response := doCORS(router, "GET", origin, nil)
		if response.Code != 200 {
			t.Fatalf("status %d", response.Code)
		}
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != origin {
			t.Errorf("Allow-Origin = %q, want %q", got, origin)
		}
		if !strings.Contains(response.Header().Get("Vary"), "Origin") {
			t.Error("Vary must include Origin so caches do not mix origins")
		}
		if response.Header().Get("Access-Control-Expose-Headers") != "Retry-After" {
			t.Error("Retry-After must be readable by browser clients")
		}
	}
	if *calls != 2 {
		t.Errorf("handler calls = %d, want 2", *calls)
	}
}

func TestCORSIgnoresUnknownOrAbsentOrigins(t *testing.T) {
	router, calls := corsRouter([]string{"http://localhost:3000"})
	cases := map[string]string{
		"absent":           "",
		"different host":   "http://evil.example.com",
		"different scheme": "https://localhost:3000",
		"different port":   "http://localhost:3001",
		"trailing slash":   "http://localhost:3000/",
		"subdomain":        "http://app.localhost:3000",
		"upper case":       "HTTP://LOCALHOST:3000",
		"null origin":      "null",
	}
	for name, origin := range cases {
		t.Run(name, func(t *testing.T) {
			response := doCORS(router, "GET", origin, nil)
			if response.Code != 200 {
				t.Fatalf("the request itself must still be served, got %d", response.Code)
			}
			if response.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("must not grant access to %q", origin)
			}
		})
	}
	if *calls != len(cases) {
		t.Errorf("handler calls = %d, want %d", *calls, len(cases))
	}
}

func TestCORSPreflight(t *testing.T) {
	preflight := map[string]string{"Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization"}

	t.Run("allowed origin is answered without reaching the handler", func(t *testing.T) {
		router, calls := corsRouter([]string{"http://localhost:3000"})
		response := doCORS(router, "OPTIONS", "http://localhost:3000", preflight)
		if response.Code != http.StatusNoContent {
			t.Fatalf("status %d, want 204", response.Code)
		}
		header := response.Header()
		if header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
			t.Error("missing Allow-Origin")
		}
		for _, method := range []string{"GET", "POST", "PATCH", "DELETE", "OPTIONS"} {
			if !strings.Contains(header.Get("Access-Control-Allow-Methods"), method) {
				t.Errorf("Allow-Methods lacks %s", method)
			}
		}
		for _, name := range []string{"Authorization", "Content-Type"} {
			if !strings.Contains(header.Get("Access-Control-Allow-Headers"), name) {
				t.Errorf("Allow-Headers lacks %s", name)
			}
		}
		if header.Get("Access-Control-Max-Age") == "" {
			t.Error("missing Max-Age")
		}
		if *calls != 0 {
			t.Error("preflight must not reach the handler")
		}
	})
	t.Run("unknown origin gets no permission headers", func(t *testing.T) {
		router, calls := corsRouter([]string{"http://localhost:3000"})
		response := doCORS(router, "OPTIONS", "http://evil.example.com", preflight)
		if response.Code != http.StatusNoContent {
			t.Fatalf("status %d", response.Code)
		}
		if response.Header().Get("Access-Control-Allow-Origin") != "" || response.Header().Get("Access-Control-Allow-Methods") != "" {
			t.Error("no CORS headers may be sent to an unknown origin")
		}
		if *calls != 0 {
			t.Error("preflight must not reach the handler")
		}
	})
	t.Run("OPTIONS without Access-Control-Request-Method is not a preflight", func(t *testing.T) {
		router, _ := corsRouter([]string{"http://localhost:3000"})
		response := doCORS(router, "OPTIONS", "http://localhost:3000", nil)
		if response.Code == http.StatusNoContent && response.Header().Get("Access-Control-Allow-Methods") != "" {
			t.Error("plain OPTIONS must not be answered as a preflight")
		}
	})
}

func TestCORSWithoutConfiguredOriginsAllowsNothing(t *testing.T) {
	for _, origins := range [][]string{nil, {}} {
		router, _ := corsRouter(origins)
		response := doCORS(router, "GET", "http://localhost:3000", nil)
		if response.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("no origin may be allowed by default")
		}
	}
}

func TestCORSDoesNotTreatStarAsAWildcard(t *testing.T) {
	router, _ := corsRouter([]string{"*"})
	response := doCORS(router, "GET", "http://anything.example.com", nil)
	if response.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("only exact origins are supported; a wildcard must never open the API to every site")
	}
}

func TestSplitList(t *testing.T) {
	cases := map[string][]string{
		"":                       {},
		"  ":                     {},
		"a":                      {"a"},
		"a,b":                    {"a", "b"},
		" a , b ,, c ":           {"a", "b", "c"},
		"http://x:1,https://y.z": {"http://x:1", "https://y.z"},
	}
	for input, want := range cases {
		got := splitList(input)
		if len(got) != len(want) {
			t.Errorf("splitList(%q) = %v, want %v", input, got, want)
			continue
		}
		for index := range want {
			if got[index] != want[index] {
				t.Errorf("splitList(%q) = %v, want %v", input, got, want)
			}
		}
	}
}
