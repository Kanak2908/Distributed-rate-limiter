package ratelimit

import "time"

// Result is the outcome of a single Allow() call. It carries enough
// information to populate the standard rate-limit response headers:
//
//	X-RateLimit-Limit:     total allowed per window
//	X-RateLimit-Remaining: requests left in this window
//	X-RateLimit-Reset:     unix timestamp when the window resets
//	Retry-After:           seconds to wait before retrying (429 only)
type Result struct {
	// Allowed is true when the request should proceed.
	Allowed bool

	// Remaining is the number of requests left in the current window.
	Remaining int64

	// ResetAfter is the duration until the window resets (or the bucket refills).
	ResetAfter time.Duration

	// RetryAfter is only meaningful when Allowed==false. It is the minimum
	// duration the client should wait before retrying.
	RetryAfter time.Duration

	// Limit is the effective limit that produced this result (echoed back for
	// header population without needing the caller to carry it separately).
	Limit Limit

	// Algorithm identifies which algorithm produced this result.
	Algorithm string
}
