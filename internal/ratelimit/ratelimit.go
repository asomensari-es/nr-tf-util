// Package ratelimit provides a thread-safe token-bucket rate limiter.
// It is used to throttle outgoing New Relic API requests so that the
// scanner does not trigger NerdGraph's rate-limit responses (HTTP 429).
package ratelimit

import (
	"context"
	"math"
	"sync"
	"time"
)

// Limiter is a token-bucket rate limiter. Tokens refill at a constant rate
// (rps tokens per second) up to a burst capacity equal to rps. A call to
// Wait blocks until a token is available or the context is cancelled.
//
// All methods are safe for concurrent use.
type Limiter struct {
	mu         sync.Mutex
	tokens     float64   // current token count
	maxTokens  float64   // burst capacity
	refillRate float64   // tokens added per nanosecond
	lastRefill time.Time // time of last token refill
}

// New creates a Limiter that allows up to rps requests per second.
// rps must be > 0; a value of 0 is treated as 1.
func New(rps int) *Limiter {
	if rps <= 0 {
		rps = 1
	}
	max := float64(rps)
	return &Limiter{
		tokens:     max,
		maxTokens:  max,
		refillRate: float64(rps) / float64(time.Second), // tokens per nanosecond
		lastRefill: time.Now(),
	}
}

// Wait blocks until a token is available or ctx is cancelled.
// Returns ctx.Err() if the context is cancelled while waiting.
func (l *Limiter) Wait(ctx context.Context) error {
	for {
		waitDur := l.reserve()
		if waitDur == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitDur):
			// Loop back and try to claim a token.
		}
	}
}

// reserve refills the bucket based on elapsed time and attempts to consume
// one token. It returns 0 if a token was consumed, or the duration to wait
// before the next token becomes available.
func (l *Limiter) reserve() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	elapsed := float64(now.Sub(l.lastRefill))
	l.tokens = math.Min(l.maxTokens, l.tokens+elapsed*l.refillRate)
	l.lastRefill = now

	if l.tokens >= 1.0 {
		l.tokens--
		return 0
	}

	// Calculate how long until the next token is available.
	waitNs := (1.0 - l.tokens) / l.refillRate
	return time.Duration(waitNs)
}
