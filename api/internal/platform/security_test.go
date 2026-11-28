package platform

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func securityRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(SecurityHeaders())
	router.GET("/api/v1/thing", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	router.GET("/api/v1/cacheable", func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=60")
		c.String(http.StatusOK, "ok")
	})
	router.GET("/docs", func(c *gin.Context) { c.String(http.StatusOK, "page") })
	return router
}

func fetch(router *gin.Engine, path string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest("GET", path, nil)
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestSecurityHeadersOnAPIResponses(t *testing.T) {
	response := fetch(securityRouter(), "/api/v1/thing", nil)
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
		"Cache-Control":           "no-store",
	}
	for name, value := range want {
		if got := response.Header().Get(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
}

func TestSecurityHeadersOnErrorsAndUnknownRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(SecurityHeaders())
	router.NoRoute(func(c *gin.Context) { c.String(http.StatusNotFound, "nope") })
	response := fetch(router, "/api/v1/missing", nil)
	if response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("error responses need the headers too: %v", response.Header())
	}
}

func TestSecurityHeadersLetHandlersOverrideCaching(t *testing.T) {
	response := fetch(securityRouter(), "/api/v1/cacheable", nil)
	if got := response.Header().Get("Cache-Control"); got != "public, max-age=60" {
		t.Errorf("Cache-Control = %q; a handler that opts into caching must win", got)
	}
	if response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("the other headers still apply")
	}
}

func TestSecurityHeadersDoNotBreakTheDocsPage(t *testing.T) {
	response := fetch(securityRouter(), "/docs", nil)
	if response.Header().Get("Content-Security-Policy") != "" {
		t.Error("a strict CSP would block the viewer script, so it is only for /api/")
	}
	if response.Header().Get("Cache-Control") == "no-store" {
		t.Error("the docs page is not an API response")
	}
	if response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff applies everywhere")
	}
}

func TestStrictTransportSecurityOnlyOverHTTPS(t *testing.T) {
	router := securityRouter()
	if got := fetch(router, "/api/v1/thing", nil).Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("plain HTTP must not send HSTS, got %q", got)
	}
	if got := fetch(router, "/api/v1/thing", map[string]string{"X-Forwarded-Proto": "http"}).Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("http behind a proxy must not send HSTS, got %q", got)
	}
	forwarded := fetch(router, "/api/v1/thing", map[string]string{"X-Forwarded-Proto": "https"}).Header().Get("Strict-Transport-Security")
	if !strings.Contains(forwarded, "max-age=31536000") {
		t.Errorf("https behind a proxy must send HSTS, got %q", forwarded)
	}
	request := httptest.NewRequest("GET", "https://example.com/api/v1/thing", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if !strings.Contains(recorder.Header().Get("Strict-Transport-Security"), "includeSubDomains") {
		t.Errorf("direct TLS must send HSTS, got %q", recorder.Header().Get("Strict-Transport-Security"))
	}
}
