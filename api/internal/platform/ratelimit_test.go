package platform

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type fakeClock struct {
	mutex sync.Mutex
	now   time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.now
}

func (c *fakeClock) Advance(duration time.Duration) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.now = c.now.Add(duration)
}

func limiterWithClock(limit int, window time.Duration) (*RateLimiter, *fakeClock) {
	clock := &fakeClock{now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
	limiter := NewRateLimiter(limit, window)
	limiter.now = clock.Now
	return limiter, clock
}

func TestRateLimiterAllowsUpToLimitThenBlocks(t *testing.T) {
	limiter, _ := limiterWithClock(3, time.Minute)
	for attempt := 1; attempt <= 3; attempt++ {
		if allowed, _ := limiter.Allow("k"); !allowed {
			t.Fatalf("attempt %d must be allowed", attempt)
		}
	}
	for attempt := 4; attempt <= 6; attempt++ {
		allowed, retryAfter := limiter.Allow("k")
		if allowed {
			t.Fatalf("attempt %d must be blocked", attempt)
		}
		if retryAfter <= 0 || retryAfter > time.Minute {
			t.Fatalf("retryAfter %s must be within the window", retryAfter)
		}
	}
}

func TestRateLimiterWindowResets(t *testing.T) {
	limiter, clock := limiterWithClock(2, time.Minute)
	limiter.Allow("k")
	limiter.Allow("k")
	if allowed, _ := limiter.Allow("k"); allowed {
		t.Fatal("must be blocked inside the window")
	}

	clock.Advance(59 * time.Second)
	if allowed, retryAfter := limiter.Allow("k"); allowed || retryAfter != time.Second {
		t.Fatalf("still blocked with 1s left, got allowed=%v retryAfter=%s", allowed, retryAfter)
	}
	clock.Advance(time.Second)
	if allowed, _ := limiter.Allow("k"); !allowed {
		t.Fatal("must be allowed once the window has elapsed")
	}
	if allowed, _ := limiter.Allow("k"); !allowed {
		t.Fatal("a new window grants a full allowance")
	}
	if allowed, _ := limiter.Allow("k"); allowed {
		t.Fatal("the new window is limited again")
	}
}

func TestRateLimiterKeysAreIndependent(t *testing.T) {
	limiter, _ := limiterWithClock(1, time.Minute)
	if allowed, _ := limiter.Allow("a"); !allowed {
		t.Fatal("a first")
	}
	if allowed, _ := limiter.Allow("a"); allowed {
		t.Fatal("a second must be blocked")
	}
	if allowed, _ := limiter.Allow("b"); !allowed {
		t.Fatal("b must not be affected by a")
	}
}

func TestRateLimiterIsExactUnderConcurrency(t *testing.T) {
	limiter := NewRateLimiter(10, time.Minute)
	var allowedCount int
	var counter sync.Mutex
	var group sync.WaitGroup
	for range 200 {
		group.Add(1)
		go func() {
			defer group.Done()
			if allowed, _ := limiter.Allow("shared"); allowed {
				counter.Lock()
				allowedCount++
				counter.Unlock()
			}
		}()
	}
	group.Wait()
	if allowedCount != 10 {
		t.Fatalf("allowed %d requests, want exactly 10", allowedCount)
	}
}

func TestRateLimiterPurgesExpiredEntries(t *testing.T) {
	limiter, clock := limiterWithClock(5, time.Minute)
	for index := range purgeThreshold + 1 {
		limiter.Allow("key-" + strconv.Itoa(index))
	}
	if len(limiter.entries) != purgeThreshold+1 {
		t.Fatalf("entries = %d", len(limiter.entries))
	}
	clock.Advance(2 * time.Minute)
	limiter.Allow("fresh")
	if len(limiter.entries) != 1 {
		t.Fatalf("expired entries must be purged, %d remain", len(limiter.entries))
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	build := func(limiter *RateLimiter) *gin.Engine {
		router := gin.New()
		router.GET("/x", RateLimit(limiter, KeyByIP), func(c *gin.Context) { c.String(http.StatusOK, "ok") })
		return router
	}
	get := func(router *gin.Engine, remote string) *httptest.ResponseRecorder {
		request := httptest.NewRequest("GET", "/x", nil)
		request.RemoteAddr = remote
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	t.Run("returns 429 with Retry-After and the standard error body", func(t *testing.T) {
		router := build(NewRateLimiter(2, time.Minute))
		get(router, "203.0.113.1:1000")
		get(router, "203.0.113.1:1001")
		blocked := get(router, "203.0.113.1:1002")
		if blocked.Code != http.StatusTooManyRequests {
			t.Fatalf("status %d", blocked.Code)
		}
		seconds, err := strconv.Atoi(blocked.Header().Get("Retry-After"))
		if err != nil || seconds < 1 || seconds > 60 {
			t.Fatalf("Retry-After = %q", blocked.Header().Get("Retry-After"))
		}
		var body struct {
			Error struct {
				Code    string         `json:"code"`
				Message string         `json:"message"`
				Details map[string]any `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal(blocked.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Error.Code != "rate_limited" || body.Error.Message == "" || body.Error.Details == nil {
			t.Fatalf("unexpected body: %s", blocked.Body.String())
		}
	})
	t.Run("different clients are limited separately", func(t *testing.T) {
		router := build(NewRateLimiter(1, time.Minute))
		if get(router, "203.0.113.1:1").Code != 200 || get(router, "203.0.113.2:1").Code != 200 {
			t.Fatal("each client has its own allowance")
		}
		if get(router, "203.0.113.1:2").Code != http.StatusTooManyRequests {
			t.Fatal("first client is now limited")
		}
	})
	t.Run("a non-positive limit or nil limiter disables limiting", func(t *testing.T) {
		for _, limiter := range []*RateLimiter{nil, NewRateLimiter(0, time.Minute), NewRateLimiter(-1, time.Minute)} {
			router := build(limiter)
			for range 50 {
				if get(router, "203.0.113.1:1").Code != 200 {
					t.Fatal("limiting must be disabled")
				}
			}
		}
	})
}

func TestKeyFunctions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	context := func(remote string, user *AuthUser) *gin.Context {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Request.RemoteAddr = remote
		if user != nil {
			c.Set(userContextKey, *user)
		}
		return c
	}
	if got := KeyByIP(context("203.0.113.9:5555", nil)); got != "ip:203.0.113.9" {
		t.Errorf("KeyByIP = %q", got)
	}
	if got := KeyByUser(context("203.0.113.9:5555", &AuthUser{ID: 42, Role: "customer"})); got != "user:42" {
		t.Errorf("KeyByUser = %q", got)
	}
	if got := KeyByUser(context("203.0.113.9:5555", nil)); got != "ip:203.0.113.9" {
		t.Errorf("KeyByUser without a user must fall back to the IP, got %q", got)
	}
}
