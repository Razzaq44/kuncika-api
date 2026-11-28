package platform

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

func failureLimiterWithClock(limit int, window time.Duration) (*FailureLimiter, *fakeClock) {
	clock := &fakeClock{now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
	limiter := NewFailureLimiter(limit, window)
	limiter.now = clock.Now
	return limiter, clock
}

func TestFailureLimiterBlocksOnlyAfterTheLimitIsReached(t *testing.T) {
	limiter, _ := failureLimiterWithClock(3, 15*time.Minute)
	for failure := 1; failure <= 3; failure++ {
		if blocked, _ := limiter.Blocked("a"); blocked {
			t.Fatalf("must not be blocked before failure %d", failure)
		}
		limiter.RecordFailure("a")
	}
	blocked, wait := limiter.Blocked("a")
	if !blocked {
		t.Fatal("must be blocked after 3 failures")
	}
	if wait <= 0 || wait > 15*time.Minute {
		t.Fatalf("wait %s must lie within the window", wait)
	}
	limiter.RecordFailure("a")
	if blocked, _ := limiter.Blocked("a"); !blocked {
		t.Fatal("further failures keep it blocked")
	}
}

func TestFailureLimiterWindowStartsAtTheFirstFailureAndExpires(t *testing.T) {
	limiter, clock := failureLimiterWithClock(2, 10*time.Minute)
	limiter.RecordFailure("a")
	clock.Advance(6 * time.Minute)
	limiter.RecordFailure("a")
	blocked, wait := limiter.Blocked("a")
	if !blocked || wait != 4*time.Minute {
		t.Fatalf("blocked=%v wait=%s; the window is measured from the first failure", blocked, wait)
	}
	clock.Advance(4 * time.Minute)
	if blocked, _ := limiter.Blocked("a"); blocked {
		t.Fatal("must be unblocked when the window has elapsed")
	}
	limiter.RecordFailure("a")
	if blocked, _ := limiter.Blocked("a"); blocked {
		t.Fatal("a new window starts from zero")
	}
}

func TestFailureLimiterResetAndIndependentKeys(t *testing.T) {
	limiter, _ := failureLimiterWithClock(2, time.Minute)
	limiter.RecordFailure("a")
	limiter.RecordFailure("a")
	limiter.RecordFailure("b")
	if blocked, _ := limiter.Blocked("b"); blocked {
		t.Fatal("b has only one failure")
	}
	limiter.Reset("a")
	if blocked, _ := limiter.Blocked("a"); blocked {
		t.Fatal("a successful login must clear the counter")
	}
	limiter.RecordFailure("a")
	if blocked, _ := limiter.Blocked("a"); blocked {
		t.Fatal("after a reset one failure is again below the limit")
	}
	limiter.Reset("never-seen")
}

func TestFailureLimiterIsDisabledByANonPositiveLimitOrNil(t *testing.T) {
	for _, limiter := range []*FailureLimiter{nil, NewFailureLimiter(0, time.Minute), NewFailureLimiter(-3, time.Minute)} {
		for range 50 {
			limiter.RecordFailure("a")
		}
		if blocked, _ := limiter.Blocked("a"); blocked {
			t.Fatal("a disabled limiter must never block")
		}
		limiter.Reset("a")
	}
}

func TestFailureLimiterPurgesExpiredEntries(t *testing.T) {
	limiter, clock := failureLimiterWithClock(5, time.Minute)
	for index := range purgeThreshold + 1 {
		limiter.RecordFailure("key-" + strconv.Itoa(index))
	}
	clock.Advance(2 * time.Minute)
	limiter.RecordFailure("fresh")
	if len(limiter.entries) != 1 {
		t.Fatalf("expired entries must be purged, %d remain", len(limiter.entries))
	}
}

func TestFailureLimiterIsSafeUnderConcurrency(t *testing.T) {
	limiter := NewFailureLimiter(5, time.Hour)
	var group sync.WaitGroup
	for range 200 {
		group.Add(1)
		go func() {
			defer group.Done()
			limiter.Blocked("shared")
			limiter.RecordFailure("shared")
		}()
	}
	group.Wait()
	if blocked, _ := limiter.Blocked("shared"); !blocked {
		t.Fatal("200 failures must leave the key blocked")
	}
}
