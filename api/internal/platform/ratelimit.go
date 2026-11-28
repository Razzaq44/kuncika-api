package platform

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const purgeThreshold = 10000

type RateLimiter struct {
	mutex   sync.Mutex
	limit   int
	window  time.Duration
	entries map[string]*rateEntry
	now     func() time.Time
}

type rateEntry struct {
	count   int
	resetAt time.Time
}

var ErrRateLimited = NewError(http.StatusTooManyRequests, "rate_limited", "Too many requests, try again later")

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: window, entries: map[string]*rateEntry{}, now: time.Now}
}

func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	now := l.now()
	if len(l.entries) > purgeThreshold {
		for entryKey, entry := range l.entries {
			if !now.Before(entry.resetAt) {
				delete(l.entries, entryKey)
			}
		}
	}

	entry, found := l.entries[key]
	if !found || !now.Before(entry.resetAt) {
		l.entries[key] = &rateEntry{count: 1, resetAt: now.Add(l.window)}
		return true, 0
	}
	if entry.count >= l.limit {
		return false, entry.resetAt.Sub(now)
	}
	entry.count++
	return true, 0
}

func RateLimit(limiter *RateLimiter, keyOf func(*gin.Context) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || limiter.limit <= 0 {
			c.Next()
			return
		}
		allowed, retryAfter := limiter.Allow(keyOf(c))
		if !allowed {
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
			Fail(c, ErrRateLimited)
			return
		}
		c.Next()
	}
}

func KeyByIP(c *gin.Context) string {
	return "ip:" + c.ClientIP()
}

func KeyByUser(c *gin.Context) string {
	user := CurrentUser(c)
	if user.ID == 0 {
		return KeyByIP(c)
	}
	return "user:" + strconv.FormatInt(user.ID, 10)
}
