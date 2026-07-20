package ratelimit

import (
	"fmt"

	"github.com/yuvraj/gateway/internal/config"
	"github.com/yuvraj/gateway/internal/store"
)

// Factory creates algorithm instances from config. Having a dedicated factory
// keeps the middleware layer free of algorithm construction logic.
type Factory struct {
	tokenBucket   *TokenBucket
	slidingWindow *SlidingWindow
}

// NewFactory creates a Factory with both algorithm instances pre-wired to the
// shared Redis store. Both share the same connection pool and script SHAs.
func NewFactory(redis *store.Client) *Factory {
	return &Factory{
		tokenBucket:   NewTokenBucket(redis),
		slidingWindow: NewSlidingWindow(redis),
	}
}

// LimiterFor returns the RateLimiter instance for the given algorithm string.
func (f *Factory) LimiterFor(algo config.Algorithm) (RateLimiter, error) {
	switch algo {
	case config.AlgorithmTokenBucket:
		return f.tokenBucket, nil
	case config.AlgorithmSlidingWindow:
		return f.slidingWindow, nil
	default:
		return nil, fmt.Errorf("factory: unknown algorithm %q", algo)
	}
}

// LimitFromPolicy converts a RateLimitPolicy into the Limit value type used
// by RateLimiter.Allow(). The identity kind determines which sub-policy to use.
//
// Resolution order (first match wins):
//  1. PerAPIKey config  (if identity is an API key)
//  2. PerUser config    (if identity is a user)
//  3. Route-level config
//  4. Global defaults
func LimitFromPolicy(policy *config.RateLimitPolicy, defaults config.DefaultLimits, identityKind string) Limit {
	if policy == nil {
		return Limit{
			Requests:  defaults.Requests,
			Window:    defaults.Window,
			BurstSize: defaults.BurstSize,
		}
	}

	// Check per-identity overrides
	var sub *config.LimitConfig
	switch identityKind {
	case "apikey":
		sub = policy.PerAPIKey
	case "user":
		sub = policy.PerUser
	}

	if sub != nil {
		return Limit{
			Requests:  sub.Requests,
			Window:    sub.Window,
			BurstSize: sub.BurstSize,
		}
	}

	return Limit{
		Requests:  policy.Requests,
		Window:    policy.Window,
		BurstSize: policy.BurstSize,
	}
}

// BuildRedisKey constructs the Redis key for a given (algorithm, route, identity) tuple.
// Example: "tb:api_users:user:u_123" or "sw:/api/orders:apikey:mobile-app"
func BuildRedisKey(algo config.Algorithm, routeID, identityKind, identityValue string) string {
	prefix := "sw"
	if algo == config.AlgorithmTokenBucket {
		prefix = "tb"
	}
	return fmt.Sprintf("%s:%s:%s:%s", prefix, routeID, identityKind, identityValue)
}
