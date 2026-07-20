// Package ratelimit defines the core rate-limiting abstractions.
// Both algorithm implementations (token bucket and sliding window) satisfy
// the RateLimiter interface and are interchangeable from the middleware's
// perspective.
package ratelimit

import (
	"context"
	"time"
)

// Limit describes the parameters for a single rate-limit decision.
// The algorithm implementation interprets these fields.
type Limit struct {
	// Requests is the number of requests allowed in Window.
	Requests int

	// Window is the time duration over which Requests is measured.
	Window time.Duration

	// BurstSize is the token-bucket capacity (max tokens in the bucket).
	// Ignored by sliding window. If zero for token bucket, defaults to Requests.
	BurstSize int
}

// RefillRate returns tokens-per-second for the token bucket, derived from
// the configured Requests/Window ratio.
func (l Limit) RefillRate() float64 {
	if l.Window == 0 {
		return 0
	}
	return float64(l.Requests) / l.Window.Seconds()
}

// Capacity returns the effective burst size, defaulting to Requests.
func (l Limit) Capacity() int {
	if l.BurstSize > 0 {
		return l.BurstSize
	}
	return l.Requests
}

// RateLimiter is the interface both algorithm implementations satisfy.
// key is the Redis key to operate on (the caller is responsible for
// constructing a unique, meaningful key).
type RateLimiter interface {
	Allow(ctx context.Context, key string, limit Limit) (Result, error)
}
