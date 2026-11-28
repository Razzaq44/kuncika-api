package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

const allowedOrigin = "http://localhost:3000"

func TestCORSThroughTheRouter(t *testing.T) {
	reset(t)
	router := routerWith(func(config *platform.Config) {
		config.CORSAllowedOrigins = []string{allowedOrigin, "https://backoffice.example.com"}
	})

	t.Run("answers the preflight of a protected route before authentication", func(t *testing.T) {
		recorder, _ := send(router, "OPTIONS", "/bookings", "", "", map[string]string{
			"Origin": allowedOrigin, "Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization,content-type",
		}, nil)
		eq(t, recorder.Code, http.StatusNoContent, "status")
		eq(t, recorder.Header().Get("Access-Control-Allow-Origin"), allowedOrigin, "Allow-Origin")
		if recorder.Header().Get("Access-Control-Allow-Headers") == "" {
			t.Fatal("Allow-Headers missing")
		}
	})
	t.Run("answers the preflight for paths that do not exist too", func(t *testing.T) {
		recorder, _ := send(router, "OPTIONS", "/nothing-here", "", "", map[string]string{
			"Origin": allowedOrigin, "Access-Control-Request-Method": "GET",
		}, nil)
		eq(t, recorder.Code, http.StatusNoContent, "status")
	})
	t.Run("decorates normal responses, including errors the browser needs to read", func(t *testing.T) {
		ok, _ := send(router, "GET", "/cars", "", "", map[string]string{"Origin": "https://backoffice.example.com"}, nil)
		eq(t, ok.Code, 200, "status")
		eq(t, ok.Header().Get("Access-Control-Allow-Origin"), "https://backoffice.example.com", "second origin")

		denied, body := send(router, "GET", "/me", "", "", map[string]string{"Origin": allowedOrigin}, nil)
		eq(t, denied.Code, 401, "status")
		eq(t, denied.Header().Get("Access-Control-Allow-Origin"), allowedOrigin, "401 carries CORS headers")
		eq(t, nested(body, "error", "code").(string), "unauthorized", "error body is readable")

		missing, _ := send(router, "GET", "/cars/does-not-exist", "", "", map[string]string{"Origin": allowedOrigin}, nil)
		eq(t, missing.Code, 404, "status")
		eq(t, missing.Header().Get("Access-Control-Allow-Origin"), allowedOrigin, "404 carries CORS headers")
	})
	t.Run("grants nothing to other origins and still serves them", func(t *testing.T) {
		recorder, _ := send(router, "GET", "/cars", "", "", map[string]string{"Origin": "http://evil.example.com"}, nil)
		eq(t, recorder.Code, 200, "status")
		eq(t, recorder.Header().Get("Access-Control-Allow-Origin"), "", "no grant")
		preflight, _ := send(router, "OPTIONS", "/bookings", "", "", map[string]string{
			"Origin": "http://evil.example.com", "Access-Control-Request-Method": "POST",
		}, nil)
		eq(t, preflight.Header().Get("Access-Control-Allow-Origin"), "", "no grant on preflight")
	})
	t.Run("the default test router allows no origin at all", func(t *testing.T) {
		recorder, _ := send(testRouter, "GET", "/cars", "", "", map[string]string{"Origin": allowedOrigin}, nil)
		eq(t, recorder.Header().Get("Access-Control-Allow-Origin"), "", "nothing configured, nothing allowed")
	})
}

func TestRateLimitingThroughTheRouter(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	_, other := newUser(t, "sari@example.com", "customer")
	cars := make([]int64, 6)
	for index := range cars {
		cars[index] = newCar(t, fmt.Sprintf("car-%d", index), 100000, 0)
	}
	limited := func() http.Handler {
		return routerWith(func(config *platform.Config) {
			config.RateLimitAuthPerMinute = 3
			config.RateLimitWritePerMinute = 2
		})
	}
	login := func(router http.Handler, remote string, headers map[string]string) int {
		recorder, _ := send(router, "POST", "/auth/login", "", remote, headers, map[string]any{"email": "budi@example.com", "password": "wrong-password"})
		return recorder.Code
	}

	t.Run("limits the public auth endpoints per IP and shares the allowance between them", func(t *testing.T) {
		router := limited()
		eq(t, login(router, "203.0.113.5:1000", nil), 401, "login 1")
		register, _ := send(router, "POST", "/auth/register", "", "203.0.113.5:1000", nil, map[string]any{"email": "bad", "password": "x", "full_name": "x"})
		eq(t, register.Code, 400, "register counts as the 2nd request")
		refresh, _ := send(router, "POST", "/auth/refresh", "", "203.0.113.5:1000", nil, map[string]any{"refresh_token": "nope"})
		eq(t, refresh.Code, 401, "refresh counts as the 3rd request")

		recorder, body := send(router, "POST", "/auth/login", "", "203.0.113.5:1000", nil, map[string]any{"email": "budi@example.com", "password": testPass})
		eq(t, recorder.Code, http.StatusTooManyRequests, "4th request is blocked even with the right password")
		eq(t, nested(body, "error", "code").(string), "rate_limited", "error code")
		seconds, err := strconv.Atoi(recorder.Header().Get("Retry-After"))
		if err != nil || seconds < 1 || seconds > 60 {
			t.Fatalf("Retry-After = %q", recorder.Header().Get("Retry-After"))
		}

		eq(t, login(router, "198.51.100.8:2000", nil), 401, "another IP is unaffected")
	})
	t.Run("ignores X-Forwarded-For unless the proxy is trusted", func(t *testing.T) {
		router := limited()
		for attempt := 1; attempt <= 3; attempt++ {
			eq(t, login(router, "203.0.113.5:1000", map[string]string{"X-Forwarded-For": fmt.Sprintf("10.0.0.%d", attempt)}), 401, "within the allowance")
		}
		eq(t, login(router, "203.0.113.5:1000", map[string]string{"X-Forwarded-For": "10.0.0.99"}), http.StatusTooManyRequests,
			"a forged header must not buy a fresh allowance")

		trusting := routerWith(func(config *platform.Config) {
			config.RateLimitAuthPerMinute = 3
			config.TrustedProxies = []string{"203.0.113.5"}
		})
		for attempt := 1; attempt <= 4; attempt++ {
			eq(t, login(trusting, "203.0.113.5:1000", map[string]string{"X-Forwarded-For": fmt.Sprintf("10.1.0.%d", attempt)}), 401,
				"each client behind the trusted proxy has its own allowance")
		}
	})
	t.Run("limits booking creation and payment per user, sharing one allowance", func(t *testing.T) {
		router := limited()
		for index := 0; index < 2; index++ {
			recorder, _ := send(router, "POST", "/bookings", token, "", nil, map[string]any{
				"car_id": publicOf("cars", cars[index]), "rental_type": "self_drive", "start_date": day(5), "end_date": day(7),
			})
			eq(t, recorder.Code, 201, fmt.Sprintf("booking %d", index+1))
		}
		recorder, body := send(router, "POST", "/bookings", token, "", nil, map[string]any{
			"car_id": publicOf("cars", cars[2]), "rental_type": "self_drive", "start_date": day(5), "end_date": day(7),
		})
		eq(t, recorder.Code, http.StatusTooManyRequests, "third write")
		eq(t, nested(body, "error", "code").(string), "rate_limited", "error code")

		bookingID := scalar[int64](t, "SELECT id FROM bookings ORDER BY id LIMIT 1")
		pay, _ := send(router, "POST", fmt.Sprintf("/bookings/%d/pay", bookingID), token, "", nil, nil)
		eq(t, pay.Code, http.StatusTooManyRequests, "payment shares the same allowance")

		fresh, _ := send(router, "POST", "/bookings", other, "", nil, map[string]any{
			"car_id": publicOf("cars", cars[3]), "rental_type": "self_drive", "start_date": day(5), "end_date": day(7),
		})
		eq(t, fresh.Code, 201, "another user has their own allowance")
		reads, _ := send(router, "GET", "/bookings", token, "", nil, nil)
		eq(t, reads.Code, 200, "reads are never limited")
	})
	t.Run("limits profile and password changes per user", func(t *testing.T) {
		router := limited()
		for attempt := 1; attempt <= 3; attempt++ {
			recorder, _ := send(router, "PATCH", "/me", token, "", nil, map[string]any{"full_name": fmt.Sprintf("Name %d", attempt)})
			eq(t, recorder.Code, 200, "update within the allowance")
		}
		blocked, _ := send(router, "POST", "/me/password", token, "", nil, map[string]any{"current_password": testPass, "new_password": "another-pass-1"})
		eq(t, blocked.Code, http.StatusTooManyRequests, "password change shares the allowance")
		unaffected, _ := send(router, "PATCH", "/me", other, "", nil, map[string]any{"full_name": "Sari"})
		eq(t, unaffected.Code, 200, "another user")
	})
	t.Run("never limits public reads or the Midtrans webhook", func(t *testing.T) {
		router := limited()
		for range 40 {
			recorder, _ := send(router, "GET", "/cars", "", "203.0.113.5:1000", nil, nil)
			eq(t, recorder.Code, 200, "catalog read")
			hook, _ := send(router, "POST", "/webhooks/midtrans", "", "203.0.113.5:1000", nil, map[string]any{"order_id": "x", "signature_key": "bad"})
			eq(t, hook.Code, 403, "webhook is answered, not throttled")
		}
	})
	t.Run("a zero limit disables limiting", func(t *testing.T) {
		router := routerWith(func(config *platform.Config) {})
		for range 25 {
			eq(t, login(router, "203.0.113.5:1000", nil), 401, "no limit configured")
		}
	})
}

func rawRequest(router http.Handler, method, path string, body io.Reader, contentLength int64, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	request := httptest.NewRequest(method, path, body)
	if contentLength != 0 {
		request.ContentLength = contentLength
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	var parsed map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &parsed)
	return recorder, parsed
}

func paddedJSON(total int) []byte {
	prefix, suffix := `{"email":"`, `","password":"x"}`
	return []byte(prefix + strings.Repeat("a", total-len(prefix)-len(suffix)) + suffix)
}

func TestRequestBodySizeLimits(t *testing.T) {
	reset(t)
	jsonHeader := map[string]string{"Content-Type": "application/json"}
	const limit = 1 << 20

	t.Run("a 30 MB body is refused with a 413 before it is processed", func(t *testing.T) {
		body := paddedJSON(30 << 20)
		recorder, parsed := rawRequest(testRouter, "POST", apiPrefix+"/auth/login", bytes.NewReader(body), int64(len(body)), jsonHeader)
		eq(t, recorder.Code, http.StatusRequestEntityTooLarge, "status")
		eq(t, nested(parsed, "error", "code").(string), "payload_too_large", "error code")
	})
	t.Run("the limit is exact: 1 MiB passes, one byte more does not", func(t *testing.T) {
		atLimit := paddedJSON(limit)
		recorder, _ := rawRequest(testRouter, "POST", apiPrefix+"/auth/login", bytes.NewReader(atLimit), int64(len(atLimit)), jsonHeader)
		eq(t, recorder.Code, http.StatusUnauthorized, "a body of exactly 1 MiB is processed normally")

		over := paddedJSON(limit + 1)
		recorder, parsed := rawRequest(testRouter, "POST", apiPrefix+"/auth/login", bytes.NewReader(over), int64(len(over)), jsonHeader)
		eq(t, recorder.Code, http.StatusRequestEntityTooLarge, "status")
		eq(t, nested(parsed, "error", "code").(string), "payload_too_large", "error code")
	})
	t.Run("a chunked body without a Content-Length is limited too, and answers 413 rather than 400", func(t *testing.T) {
		body := paddedJSON(5 << 20)
		recorder, parsed := rawRequest(testRouter, "POST", apiPrefix+"/auth/login", io.MultiReader(bytes.NewReader(body)), -1, jsonHeader)
		eq(t, recorder.Code, http.StatusRequestEntityTooLarge, "status")
		eq(t, nested(parsed, "error", "code").(string), "payload_too_large", "error code")
	})
	t.Run("every JSON endpoint is covered, authenticated ones included", func(t *testing.T) {
		_, token := newUser(t, "budi@example.com", "customer")
		_, admin := newUser(t, "admin@example.com", "admin")
		body := paddedJSON(2 << 20)
		for _, target := range []struct{ method, path, token string }{
			{"POST", "/bookings", token}, {"PATCH", "/me", token}, {"POST", "/me/password", token},
			{"POST", "/admin/cars", admin}, {"POST", "/admin/drivers", admin}, {"PATCH", "/admin/bookings/1/driver", admin},
		} {
			recorder, _ := rawRequest(testRouter, target.method, apiPrefix+target.path, bytes.NewReader(body), int64(len(body)),
				map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + target.token})
			eq(t, recorder.Code, http.StatusRequestEntityTooLarge, target.method+" "+target.path)
		}
	})
	t.Run("the Midtrans webhook is limited and still answers a bad signature normally", func(t *testing.T) {
		body := paddedJSON(2 << 20)
		recorder, parsed := rawRequest(testRouter, "POST", apiPrefix+"/webhooks/midtrans", bytes.NewReader(body), -1, jsonHeader)
		eq(t, recorder.Code, http.StatusRequestEntityTooLarge, "oversized notification")
		eq(t, nested(parsed, "error", "code").(string), "payload_too_large", "error code")
		small, _ := rawRequest(testRouter, "POST", apiPrefix+"/webhooks/midtrans", strings.NewReader(`{"order_id":"x","signature_key":"bad"}`), 0, jsonHeader)
		eq(t, small.Code, http.StatusForbidden, "a normal notification is unaffected")
	})
	t.Run("photo uploads keep their own, larger limit", func(t *testing.T) {
		_, admin := newUser(t, "uploader@example.com", "admin")
		carID := newCar(t, "photo-car", 100000, 0)
		big := append([]byte(nil), jpegBytes...)
		big = append(big, bytes.Repeat([]byte{0x07}, 3<<20)...)
		expectStatus(t, uploadPhoto(t, admin, carID, "big.jpg", big, nil), 201)
	})
	t.Run("small requests are unaffected", func(t *testing.T) {
		expectStatus(t, call(t, "POST", "/auth/register", "", map[string]any{"email": "ok@example.com", "password": testPass, "full_name": "Ok"}), 201)
	})
}

func TestUnknownRoutesAndMethodsUseTheStandardErrorFormat(t *testing.T) {
	reset(t)
	check := func(t *testing.T, method, path string, wantStatus int, wantCode string) *httptest.ResponseRecorder {
		t.Helper()
		recorder, parsed := rawRequest(testRouter, method, path, nil, 0, nil)
		eq(t, recorder.Code, wantStatus, "status")
		eq(t, nested(parsed, "error", "code").(string), wantCode, "error code")
		if nested(parsed, "error", "message").(string) == "" {
			t.Fatal("the error needs a message")
		}
		if _, ok := nested(parsed, "error", "details").(map[string]any); !ok {
			t.Fatalf("details must be an object, got %v", parsed)
		}
		if !strings.HasPrefix(recorder.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("Content-Type = %q", recorder.Header().Get("Content-Type"))
		}
		return recorder
	}

	t.Run("an unknown route is a JSON 404", func(t *testing.T) {
		check(t, "GET", "/api/v1/nothing", 404, "not_found")
		check(t, "POST", "/api/v1/cars/some/deep/missing/path", 404, "not_found")
		check(t, "GET", "/", 404, "not_found")
		check(t, "GET", "/api/v1", 404, "not_found")
	})
	t.Run("a wrong method is a JSON 405 that names the allowed methods", func(t *testing.T) {
		recorder := check(t, "PUT", "/api/v1/cars", 405, "method_not_allowed")
		if !strings.Contains(recorder.Header().Get("Allow"), "GET") {
			t.Errorf("Allow = %q must list GET", recorder.Header().Get("Allow"))
		}
		check(t, "DELETE", "/api/v1/auth/login", 405, "method_not_allowed")
		check(t, "GET", "/api/v1/auth/login", 405, "method_not_allowed")
		check(t, "PATCH", "/api/v1/bookings", 405, "method_not_allowed")
		check(t, "GET", "/api/v1/webhooks/midtrans", 405, "method_not_allowed")
	})
	t.Run("they still carry the request id and the security headers", func(t *testing.T) {
		recorder, _ := rawRequest(testRouter, "GET", "/api/v1/nothing", nil, 0, nil)
		if recorder.Header().Get("X-Request-ID") == "" || recorder.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("headers: %v", recorder.Header())
		}
	})
	t.Run("an allowed origin can read them from a browser", func(t *testing.T) {
		router := routerWith(func(config *platform.Config) { config.CORSAllowedOrigins = []string{allowedOrigin} })
		recorder, _ := rawRequest(router, "GET", "/api/v1/nothing", nil, 0, map[string]string{"Origin": allowedOrigin})
		eq(t, recorder.Header().Get("Access-Control-Allow-Origin"), allowedOrigin, "CORS on a 404")
	})
	t.Run("real routes are not affected", func(t *testing.T) {
		eq(t, call(t, "GET", "/cars", "", nil).status, 200, "catalog")
		eq(t, call(t, "GET", "/cars/does-not-exist", "", nil).status, 404, "a missing car keeps its own 404")
	})
}

func TestSecurityAndTracingHeadersOnRealResponses(t *testing.T) {
	reset(t)
	newCar(t, "avanza", 350000, 0)

	api, _ := rawRequest(testRouter, "GET", apiPrefix+"/cars", nil, 0, nil)
	eq(t, api.Header().Get("X-Content-Type-Options"), "nosniff", "nosniff")
	eq(t, api.Header().Get("X-Frame-Options"), "DENY", "frame options")
	eq(t, api.Header().Get("Referrer-Policy"), "no-referrer", "referrer policy")
	eq(t, api.Header().Get("Content-Security-Policy"), "default-src 'none'; frame-ancestors 'none'", "CSP")
	eq(t, api.Header().Get("Cache-Control"), "public, max-age=60", "the public catalog keeps its cache header")

	secured, _ := rawRequest(testRouter, "GET", apiPrefix+"/me", nil, 0, nil)
	eq(t, secured.Code, 401, "status")
	eq(t, secured.Header().Get("Cache-Control"), "no-store", "authenticated and error responses are never cached")

	docsPage, _ := rawRequest(testRouter, "GET", "/docs", nil, 0, nil)
	eq(t, docsPage.Header().Get("Content-Security-Policy"), "", "the docs page must not get the API's CSP")
	eq(t, docsPage.Header().Get("X-Content-Type-Options"), "nosniff", "nosniff on the docs page")

	echoed, _ := rawRequest(testRouter, "GET", apiPrefix+"/cars", nil, 0, map[string]string{"X-Request-ID": "trace-abcdef-1234"})
	eq(t, echoed.Header().Get("X-Request-ID"), "trace-abcdef-1234", "a valid request id is echoed")
	generated, _ := rawRequest(testRouter, "GET", apiPrefix+"/cars", nil, 0, nil)
	if len(generated.Header().Get("X-Request-ID")) != 16 {
		t.Errorf("a request id must be generated, got %q", generated.Header().Get("X-Request-ID"))
	}
}

func TestAccessLogNeverContainsQueryStrings(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")

	var logged bytes.Buffer
	previous := gin.DefaultWriter
	gin.DefaultWriter = &logged
	router := routerWith(func(config *platform.Config) {})
	gin.DefaultWriter = previous

	recorder, _ := rawRequest(router, "GET", apiPrefix+"/cars?q=private@example.com&category=suv", nil, 0, nil)
	eq(t, recorder.Code, 200, "status")
	authed, _ := rawRequest(router, "GET", apiPrefix+"/bookings?status=held", nil, 0, map[string]string{"Authorization": "Bearer " + token})
	eq(t, authed.Code, 200, "status")

	output := logged.String()
	for _, secret := range []string{"private@example.com", "category=suv", "status=held", "?"} {
		if strings.Contains(output, secret) {
			t.Errorf("the access log leaked %q:\n%s", secret, output)
		}
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	eq(t, len(lines), 2, "one line per request")
	if !strings.Contains(lines[0], "GET /api/v1/cars 200") || !strings.Contains(lines[0], "id="+recorder.Header().Get("X-Request-ID")) {
		t.Errorf("unexpected line %q", lines[0])
	}
	if !strings.Contains(lines[1], "GET /api/v1/bookings 200") || strings.Contains(lines[1], "user=0 ") {
		t.Errorf("the signed-in user id must be logged, got %q", lines[1])
	}
}

func TestLoginLockoutPerAccount(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")
	newUser(t, "sari@example.com", "customer")
	router := routerWith(func(config *platform.Config) { config.LoginFailuresAllowed = 3 })
	attempt := func(email, password string) (*httptest.ResponseRecorder, map[string]any) {
		return send(router, "POST", "/auth/login", "", "203.0.113.5:1000", nil, map[string]any{"email": email, "password": password})
	}

	t.Run("locks an account after the allowed failures, even for the correct password", func(t *testing.T) {
		for failure := 1; failure <= 3; failure++ {
			recorder, _ := attempt("budi@example.com", "wrong-password")
			eq(t, recorder.Code, 401, fmt.Sprintf("failure %d", failure))
		}
		recorder, body := attempt("budi@example.com", testPass)
		eq(t, recorder.Code, http.StatusTooManyRequests, "the right password is refused while locked")
		eq(t, nested(body, "error", "code").(string), "rate_limited", "error code")
		seconds, err := strconv.Atoi(recorder.Header().Get("Retry-After"))
		if err != nil || seconds < 1 || seconds > 900 {
			t.Fatalf("Retry-After = %q, want 1..900 seconds", recorder.Header().Get("Retry-After"))
		}
	})
	t.Run("other accounts are unaffected, including from the same IP", func(t *testing.T) {
		recorder, _ := attempt("sari@example.com", testPass)
		eq(t, recorder.Code, 200, "another account")
	})
	t.Run("the lock follows the email regardless of letter case", func(t *testing.T) {
		recorder, _ := attempt("BUDI@Example.COM", testPass)
		eq(t, recorder.Code, http.StatusTooManyRequests, "same account, different case")
		padded, _ := attempt("  budi@example.com ", testPass)
		eq(t, padded.Code, http.StatusTooManyRequests, "same account, surrounding spaces")
	})
	t.Run("a locked account can still use register and refresh endpoints for other people", func(t *testing.T) {
		recorder, _ := send(router, "POST", "/auth/register", "", "203.0.113.5:1000", nil, map[string]any{"email": "new@example.com", "password": testPass, "full_name": "New"})
		eq(t, recorder.Code, 201, "register")
		recorder, _ = send(router, "POST", "/auth/refresh", "", "203.0.113.5:1000", nil, map[string]any{"refresh_token": "unknown"})
		eq(t, recorder.Code, 401, "refresh is not affected by the login lock")
	})
}

func TestLoginLockoutDoesNotRevealWhichAccountsExist(t *testing.T) {
	reset(t)
	newUser(t, "real@example.com", "customer")
	router := routerWith(func(config *platform.Config) { config.LoginFailuresAllowed = 2 })
	run := func(email string) (int, int, string) {
		var statuses []int
		var message string
		for range 3 {
			recorder, body := send(router, "POST", "/auth/login", "", "", nil, map[string]any{"email": email, "password": "wrong-password"})
			statuses = append(statuses, recorder.Code)
			message = nested(body, "error", "message").(string)
		}
		return statuses[0], statuses[2], message
	}
	realFirst, realLast, realMessage := run("real@example.com")
	ghostFirst, ghostLast, ghostMessage := run("ghost@example.com")
	eq(t, realFirst, ghostFirst, "failure responses")
	eq(t, realLast, ghostLast, "locked responses")
	eq(t, realFirst, 401, "unlocked status")
	eq(t, realLast, http.StatusTooManyRequests, "locked status")
	eq(t, realMessage, ghostMessage, "locked message")
}

func TestSuccessfulLoginClearsTheFailureCount(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")
	router := routerWith(func(config *platform.Config) { config.LoginFailuresAllowed = 3 })
	attempt := func(password string) int {
		recorder, _ := send(router, "POST", "/auth/login", "", "", nil, map[string]any{"email": "budi@example.com", "password": password})
		return recorder.Code
	}
	for round := 0; round < 4; round++ {
		eq(t, attempt("wrong-password"), 401, "first failure of the round")
		eq(t, attempt("wrong-password"), 401, "second failure of the round")
		eq(t, attempt(testPass), 200, "a success after two failures resets the count")
	}
}

func TestLoginLockoutCanBeDisabled(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")
	router := routerWith(func(config *platform.Config) { config.LoginFailuresAllowed = 0 })
	for range 30 {
		recorder, _ := send(router, "POST", "/auth/login", "", "", nil, map[string]any{"email": "budi@example.com", "password": "wrong-password"})
		eq(t, recorder.Code, 401, "no lockout configured")
	}
}

func TestMalformedLoginBodiesDoNotCountAsFailures(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")
	router := routerWith(func(config *platform.Config) { config.LoginFailuresAllowed = 2 })
	for range 5 {
		recorder, _ := send(router, "POST", "/auth/login", "", "", nil, map[string]any{"email": "budi@example.com"})
		eq(t, recorder.Code, 400, "missing password")
	}
	recorder, _ := send(router, "POST", "/auth/login", "", "", nil, map[string]any{"email": "budi@example.com", "password": testPass})
	eq(t, recorder.Code, 200, "invalid requests never locked the account")
}
