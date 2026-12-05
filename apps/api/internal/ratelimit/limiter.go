package ratelimit

import (
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	seen   time.Time
}

type Limiter struct {
	mu        sync.Mutex
	limit     float64
	window    time.Duration
	entries   map[string]*bucket
	lastSweep time.Time
}

func New(limit int, window time.Duration) *Limiter {
	return &Limiter{
		limit:   float64(limit),
		window:  window,
		entries: map[string]*bucket{},
	}
}

func (l *Limiter) Allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.lastSweep.IsZero() || now.Sub(l.lastSweep) > l.window {
		for k, b := range l.entries {
			if now.Sub(b.seen) > l.window {
				delete(l.entries, k)
			}
		}
		l.lastSweep = now
	}

	b, ok := l.entries[key]
	if !ok {
		l.entries[key] = &bucket{tokens: l.limit - 1, seen: now}
		return true
	}

	elapsed := now.Sub(b.seen)
	b.tokens += elapsed.Seconds() / l.window.Seconds() * l.limit
	if b.tokens > l.limit {
		b.tokens = l.limit
	}
	b.seen = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
