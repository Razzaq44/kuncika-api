package platform

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func bodyRouter(limit int64) (*gin.Engine, *int) {
	gin.SetMode(gin.TestMode)
	calls := 0
	router := gin.New()
	router.Use(MaxBody(limit))
	router.POST("/read", func(c *gin.Context) {
		calls++
		data, err := io.ReadAll(c.Request.Body)
		if err != nil {
			Fail(c, BindError(err))
			return
		}
		c.String(http.StatusOK, "%d", len(data))
	})
	router.POST("/json", func(c *gin.Context) {
		calls++
		var payload struct {
			Name string `json:"name"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			Fail(c, BindError(err))
			return
		}
		c.String(http.StatusOK, payload.Name)
	})
	router.GET("/plain", func(c *gin.Context) { calls++; c.String(http.StatusOK, "ok") })
	return router, &calls
}

type errorBody struct {
	Error struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Details map[string]any `json:"details"`
	} `json:"error"`
}

func post(router *gin.Engine, path, contentType string, body io.Reader, contentLength int64) *httptest.ResponseRecorder {
	request := httptest.NewRequest("POST", path, body)
	request.Header.Set("Content-Type", contentType)
	request.ContentLength = contentLength
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestMaxBodyRejectsWhatIsDeclaredTooLargeWithoutReadingIt(t *testing.T) {
	router, calls := bodyRouter(100)
	reader := &trackingReader{data: bytes.Repeat([]byte("a"), 101)}
	response := post(router, "/read", "application/json", reader, 101)

	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d, want 413", response.Code)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "payload_too_large" || body.Error.Message == "" || body.Error.Details == nil {
		t.Fatalf("unexpected body: %s", response.Body.String())
	}
	if *calls != 0 {
		t.Error("the handler must not run")
	}
	if reader.consumed != 0 {
		t.Errorf("the declared-too-large body must not be read at all, %d bytes were", reader.consumed)
	}
}

type trackingReader struct {
	data     []byte
	consumed int
}

func (r *trackingReader) Read(p []byte) (int, error) {
	if r.consumed >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.consumed:])
	r.consumed += n
	return n, nil
}

func TestMaxBodyBoundary(t *testing.T) {
	cases := []struct {
		size int
		want int
	}{{0, 200}, {1, 200}, {99, 200}, {100, 200}, {101, 413}, {10000, 413}}
	for _, tc := range cases {
		router, _ := bodyRouter(100)
		response := post(router, "/read", "text/plain", bytes.NewReader(bytes.Repeat([]byte("a"), tc.size)), int64(tc.size))
		if response.Code != tc.want {
			t.Errorf("declared size %d: status %d, want %d", tc.size, response.Code, tc.want)
		}
	}
}

func TestMaxBodyEnforcesTheLimitOnChunkedBodies(t *testing.T) {
	cases := []struct {
		size int
		want int
	}{{100, 200}, {101, 413}, {5000, 413}}
	for _, tc := range cases {
		router, _ := bodyRouter(100)
		response := post(router, "/read", "application/octet-stream", io.MultiReader(bytes.NewReader(bytes.Repeat([]byte("a"), tc.size))), -1)
		if response.Code != tc.want {
			t.Errorf("chunked size %d: status %d, want %d", tc.size, response.Code, tc.want)
		}
		if tc.want == 413 && !strings.Contains(response.Body.String(), "payload_too_large") {
			t.Errorf("the 413 must use the standard error body, got %s", response.Body.String())
		}
	}
}

func TestMaxBodyTurnsAnOversizedJSONBodyIntoA413NotA400(t *testing.T) {
	router, calls := bodyRouter(64)
	padded := fmt.Sprintf(`{"name":"%s"}`, strings.Repeat("x", 500))
	response := post(router, "/json", "application/json", io.MultiReader(strings.NewReader(padded)), -1)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d, want 413, body %s", response.Code, response.Body.String())
	}
	if *calls != 1 {
		t.Errorf("the handler ran %d times", *calls)
	}

	small := post(router, "/json", "application/json", strings.NewReader(`{"name":"ok"}`), 13)
	if small.Code != 200 || small.Body.String() != "ok" {
		t.Fatalf("a small body must pass, got %d %s", small.Code, small.Body.String())
	}
	broken := post(router, "/json", "application/json", strings.NewReader(`{"name":`), 8)
	if broken.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON stays a 400, got %d", broken.Code)
	}
}

func TestMaxBodyLeavesMultipartToTheHandler(t *testing.T) {
	router, calls := bodyRouter(100)
	response := post(router, "/read", "multipart/form-data; boundary=xyz", bytes.NewReader(bytes.Repeat([]byte("a"), 5000)), 5000)
	if response.Code != 200 || response.Body.String() != "5000" {
		t.Fatalf("multipart bodies set their own limit; got %d %s", response.Code, response.Body.String())
	}
	if *calls != 1 {
		t.Error("the handler must run")
	}
}

func TestMaxBodyIgnoresRequestsWithoutABody(t *testing.T) {
	router, _ := bodyRouter(1)
	request := httptest.NewRequest("GET", "/plain", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("status %d", recorder.Code)
	}
}

func TestIsBodyTooLargeAndBindErrorMapping(t *testing.T) {
	tooLarge := &http.MaxBytesError{Limit: 10}
	if !IsBodyTooLarge(tooLarge) || !IsBodyTooLarge(fmt.Errorf("decode: %w", tooLarge)) {
		t.Error("direct and wrapped MaxBytesError must be recognised")
	}
	if IsBodyTooLarge(nil) || IsBodyTooLarge(errors.New("unexpected EOF")) {
		t.Error("other errors must not be treated as too large")
	}
	if got := BindError(fmt.Errorf("decode: %w", tooLarge)); got.Status != 413 || got.Code != "payload_too_large" {
		t.Errorf("BindError mapped to %d %s", got.Status, got.Code)
	}
	if got := BindError(errors.New("unexpected EOF")); got.Status != 400 {
		t.Errorf("BindError mapped a plain error to %d", got.Status)
	}
}
