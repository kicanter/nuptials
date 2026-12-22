package gate

import (
	"sync"
	"time"
)

// Limiter allows max attempts per key per window (fixed window).
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	seen   map[string]*bucket
}

type bucket struct {
	count int
	start time.Time
}

// NewLimiter allows max attempts per key in each window.
func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, seen: map[string]*bucket{}}
}

// Allow counts an attempt for key and says whether it's within the limit.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.seen) > 10_000 {
		for k, b := range l.seen {
			if now.Sub(b.start) > l.window {
				delete(l.seen, k)
			}
		}
	}
	b, ok := l.seen[key]
	if !ok || now.Sub(b.start) > l.window {
		l.seen[key] = &bucket{count: 1, start: now}
		return true
	}
	b.count++
	return b.count <= l.max
}
