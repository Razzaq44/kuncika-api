package platform

import (
	"sync"
	"time"
)

type FailureLimiter struct {
	mutex   sync.Mutex
	limit   int
	window  time.Duration
	entries map[string]*failureEntry
	now     func() time.Time
}

type failureEntry struct {
	count     int
	windowEnd time.Time
}

func NewFailureLimiter(limit int, window time.Duration) *FailureLimiter {
	return &FailureLimiter{limit: limit, window: window, entries: map[string]*failureEntry{}, now: time.Now}
}

func (l *FailureLimiter) Blocked(key string) (bool, time.Duration) {
	if l == nil || l.limit <= 0 {
		return false, 0
	}
	l.mutex.Lock()
	defer l.mutex.Unlock()

	entry, found := l.entries[key]
	if !found {
		return false, 0
	}
	now := l.now()
	if !now.Before(entry.windowEnd) {
		delete(l.entries, key)
		return false, 0
	}
	if entry.count >= l.limit {
		return true, entry.windowEnd.Sub(now)
	}
	return false, 0
}

func (l *FailureLimiter) RecordFailure(key string) {
	if l == nil || l.limit <= 0 {
		return
	}
	l.mutex.Lock()
	defer l.mutex.Unlock()

	now := l.now()
	if len(l.entries) > purgeThreshold {
		for entryKey, entry := range l.entries {
			if !now.Before(entry.windowEnd) {
				delete(l.entries, entryKey)
			}
		}
	}
	entry, found := l.entries[key]
	if !found || !now.Before(entry.windowEnd) {
		l.entries[key] = &failureEntry{count: 1, windowEnd: now.Add(l.window)}
		return
	}
	entry.count++
}

func (l *FailureLimiter) Reset(key string) {
	if l == nil || l.limit <= 0 {
		return
	}
	l.mutex.Lock()
	defer l.mutex.Unlock()
	delete(l.entries, key)
}
