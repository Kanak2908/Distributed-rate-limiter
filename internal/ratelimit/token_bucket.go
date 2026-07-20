package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/yuvraj/gateway/internal/store"
)

// TokenBucket implements the token-bucket algorithm backed by a Redis Lua script.
//
// How it works:
//   - Each identity (user/key/IP) gets a Redis hash: {tokens, last_refill_ms}
//   - On every request, the Lua script atomically:
//     1. Reads the current token count and last refill time
//     2. Adds tokens based on elapsed time × refill_rate
//     3. Deducts 1 token if available; rejects otherwise
//     4. Persists the new state and sets a TTL
//
// Tradeoffs vs. sliding window:
//   + Allows controlled burst up to BurstSize (great for bursty clients)
//   + Constant memory: just 2 hash fields per identity
//   - Boundary condition: a client can send BurstSize requests instantly,
//     potentially overwhelming the upstream for a brief moment
type TokenBucket struct {
	redis *store.Client
}

// NewTokenBucket creates a TokenBucket using a pre-connected store.
func NewTokenBucket(redis *store.Client) *TokenBucket {
	return &TokenBucket{redis: redis}
}

// Allow checks whether a request identified by key is within the given limit.
// The key must be unique per (algorithm, route, identity) tuple; the caller
// constructs it (see factory.go / middleware).
func (tb *TokenBucket) Allow(ctx context.Context, key string, limit Limit) (Result, error) {
	nowMs := time.Now().UnixMilli()
	capacity := int64(limit.Capacity())
	refillRate := limit.RefillRate()

	// EVALSHA: token_bucket.lua — returns {allowed, remaining_tokens, retry_after_ms}
	vals, err := tb.redis.EvalSHAInts(ctx, tb.redis.Scripts.TokenBucket,
		[]string{key},
		capacity,
		fmt.Sprintf("%.6f", refillRate), // pass as string to preserve float precision
		nowMs,
		1, // tokens_requested
	)
	if err != nil {
		return Result{}, fmt.Errorf("token_bucket: evalsha: %w", err)
	}
	if len(vals) != 3 {
		return Result{}, fmt.Errorf("token_bucket: unexpected response length %d", len(vals))
	}

	allowed := vals[0] == 1
	remaining := vals[1]
	retryAfterMs := vals[2]

	// ResetAfter: time until bucket is fully refilled (for headers)
	resetAfter := time.Duration(float64(capacity-remaining)/refillRate*1000) * time.Millisecond

	return Result{
		Allowed:    allowed,
		Remaining:  remaining,
		ResetAfter: resetAfter,
		RetryAfter: time.Duration(retryAfterMs) * time.Millisecond,
		Limit:      limit,
		Algorithm:  "token_bucket",
	}, nil
}
