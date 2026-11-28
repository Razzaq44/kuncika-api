package platform

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func loggedRouter(out *bytes.Buffer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID(), RequestLogger(out), Recovery(out))
	router.GET("/hello", func(c *gin.Context) { c.String(http.StatusOK, "hi") })
	router.GET("/signed-in", func(c *gin.Context) {
		c.Set(userContextKey, AuthUser{ID: 42, Role: "customer"})
		c.String(http.StatusOK, "hi")
	})
	router.GET("/boom", func(c *gin.Context) { panic("secret internal detail 12345") })
	router.GET("/partial", func(c *gin.Context) {
		c.String(http.StatusOK, "partial")
		c.Writer.Flush()
		panic("after the response started")
	})
	router.NoRoute(func(c *gin.Context) { Fail(c, ErrRouteNotFound) })
	return router
}

func hit(router *gin.Engine, path string, header map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest("GET", path, nil)
	request.RemoteAddr = "203.0.113.9:4444"
	for key, value := range header {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestRequestIDIsGeneratedForEveryResponse(t *testing.T) {
	var out bytes.Buffer
	router := loggedRouter(&out)
	seen := map[string]bool{}
	for _, path := range []string{"/hello", "/missing", "/boom"} {
		id := hit(router, path, nil).Header().Get("X-Request-ID")
		if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(id) {
			t.Errorf("%s: request id %q must be 16 hex characters", path, id)
		}
		if seen[id] {
			t.Errorf("request id %q repeated", id)
		}
		seen[id] = true
	}
}

func TestRequestIDEchoesOnlySafeClientValues(t *testing.T) {
	var out bytes.Buffer
	router := loggedRouter(&out)
	if got := hit(router, "/hello", map[string]string{"X-Request-ID": "client-trace-12345"}).Header().Get("X-Request-ID"); got != "client-trace-12345" {
		t.Errorf("a valid client id must be echoed, got %q", got)
	}
	bad := []string{"short", strings.Repeat("a", 65), "has space in it", "line\nbreak-injected", "uniécode-chars", "semi;colon-12345", ""}
	for _, value := range bad {
		got := hit(router, "/hello", map[string]string{"X-Request-ID": value}).Header().Get("X-Request-ID")
		if got == value || !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(got) {
			t.Errorf("client value %q must be replaced by a generated id, got %q", value, got)
		}
	}
	if strings.Contains(out.String(), "injected") {
		t.Error("an unsafe client id must never reach the log")
	}
}

func TestRequestLoggerWritesOneSafeLinePerRequest(t *testing.T) {
	var out bytes.Buffer
	router := loggedRouter(&out)
	response := hit(router, "/hello?email=budi@example.com&token=SECRET-TOKEN&q=my+name", nil)

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("want one log line, got %d: %q", len(lines), out.String())
	}
	line := lines[0]
	for _, secret := range []string{"budi@example.com", "SECRET-TOKEN", "my+name", "?", "email="} {
		if strings.Contains(line, secret) {
			t.Errorf("the query string must never be logged, found %q in %q", secret, line)
		}
	}
	pattern := regexp.MustCompile(`^\S+ GET /hello 200 \S+ ip=203\.0\.113\.9 user=0 id=` + response.Header().Get("X-Request-ID") + `$`)
	if !pattern.MatchString(line) {
		t.Errorf("unexpected log line %q", line)
	}
}

func TestRequestLoggerRecordsTheUserWhenKnownAndNotFoundResponses(t *testing.T) {
	var out bytes.Buffer
	router := loggedRouter(&out)
	hit(router, "/signed-in", nil)
	hit(router, "/missing", nil)
	log := out.String()
	if !strings.Contains(log, "GET /signed-in 200") || !strings.Contains(log, "user=42") {
		t.Errorf("the authenticated user id must be logged: %q", log)
	}
	if !strings.Contains(log, "GET /missing 404") {
		t.Errorf("404s must be logged too: %q", log)
	}
}

func TestRecoveryAnswersWithTheStandardErrorAndKeepsDetailsInTheLog(t *testing.T) {
	var out bytes.Buffer
	router := loggedRouter(&out)
	response := hit(router, "/boom", nil)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", response.Code)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("the body must be JSON: %v (%q)", err, response.Body.String())
	}
	if body.Error.Code != "internal" || body.Error.Details == nil {
		t.Errorf("unexpected body %s", response.Body.String())
	}
	if strings.Contains(response.Body.String(), "secret internal detail") {
		t.Error("the panic value must never reach the client")
	}
	if response.Header().Get("X-Request-ID") == "" {
		t.Error("a request id is needed to find the panic in the log")
	}
	log := out.String()
	id := response.Header().Get("X-Request-ID")
	if !strings.Contains(log, "panic ["+id+"]") || !strings.Contains(log, "secret internal detail 12345") || !strings.Contains(log, "goroutine") {
		t.Errorf("the log must hold the request id, the panic value and a stack: %q", log)
	}
	if !strings.Contains(log, "GET /boom 500") {
		t.Errorf("the access log must record the 500: %q", log)
	}
}

func TestRecoveryDoesNotCorruptAResponseThatAlreadyStarted(t *testing.T) {
	var out bytes.Buffer
	router := loggedRouter(&out)
	response := hit(router, "/partial", nil)
	if response.Code != 200 || response.Body.String() != "partial" {
		t.Fatalf("got %d %q; a started response must not get an error body appended", response.Code, response.Body.String())
	}
	if !strings.Contains(out.String(), "after the response started") {
		t.Error("the panic must still be logged")
	}
	if hit(router, "/hello", nil).Code != 200 {
		t.Error("the server must keep serving after a panic")
	}
}
