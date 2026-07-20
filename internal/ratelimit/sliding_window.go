package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/yuvraj/gateway/internal/store"
)

// SlidingWindow implements the sliding-window counter algorithm backed by a
// Redis sorted set (ZSET).
//
// How it works:
//   - Each identity gets a ZSET where member=request_uuid, score=timestamp_ms
//   - On every request, the Lua script atomically:
//     1. ZREMRANGEBYSCORE — prunes requests older than the window
//     2. ZCARD — counts remaining requests
//     3. If count < limit: ZADD the new request; else reject
//     4. PEXPIRE to clean up idle ZSETs
//
// Tradeoffs vs. token bucket:
//   + Smooth — no boundary spike (unlike fixed-window counter)
//   + Exact count at every moment; no approximation
//   - Higher memory: O(N) per identity where N = requests in window
//   - No burst allowance — every request counts equally
type SlidingWindow struct {
	redis *store.Client
}

// NewSlidingWindow creates a SlidingWindow using a pre-connected store.
func NewSlidingWindow(redis *store.Client) *SlidingWindow {
	return &SlidingWindow{redis: redis}
}

// Allow checks whether a request identified by key is within the given limit.
func (sw *SlidingWindow) Allow(ctx context.Context, key string, limit Limit) (Result, error) {
	nowMs := time.Now().UnixMilli()
	windowMs := limit.Window.Milliseconds()

	// Unique member ID prevents ZADD collisions when multiple requests arrive
	// within the same millisecond (e.g. load tests). UUID4 is overkill but cheap.
	requestID := uuid.New().String()

	// EVALSHA: sliding_window.lua — returns {allowed, remaining, reset_in_ms}
	vals, err := sw.redis.EvalSHAInts(ctx, sw.redis.Scripts.SlidingWindow,
		[]string{key},
		nowMs,
		windowMs,
		limit.Requests,
		requestID,
	)
	if err != nil {
		return Result{}, fmt.Errorf("sliding_window: evalsha: %w", err)
	}
	if len(vals) != 3 {
		return Result{}, fmt.Errorf("sliding_window: unexpected response length %d", len(vals))
	}

	allowed := vals[0] == 1
	remaining := vals[1]
	resetInMs := vals[2]

	resetAfter := time.Duration(resetInMs) * time.Millisecond
	retryAfter := time.Duration(0)
	if !allowed {
		retryAfter = resetAfter
	}

	return Result{
		Allowed:    allowed,
		Remaining:  remaining,
		ResetAfter: resetAfter,
		RetryAfter: retryAfter,
		Limit:      limit,
		Algorithm:  "sliding_window",
	}, nil
}
