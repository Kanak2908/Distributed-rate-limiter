package ratelimit_test

import (
	"testing"
	"time"

	"github.com/yuvraj/gateway/internal/config"
	"github.com/yuvraj/gateway/internal/ratelimit"
)

func TestBuildRedisKey(t *testing.T) {
	tests := []struct {
		algo          config.Algorithm
		routeID       string
		identityKind  string
		identityValue string
		want          string
	}{
		{
			algo:          config.AlgorithmTokenBucket,
			routeID:       "orders",
			identityKind:  "user",
			identityValue: "u_123",
			want:          "tb:orders:user:u_123",
		},
		{
			algo:          config.AlgorithmSlidingWindow,
			routeID:       "/api/users",
			identityKind:  "apikey",
			identityValue: "mobile-app",
			want:          "sw:/api/users:apikey:mobile-app",
		},
		{
			algo:          config.AlgorithmSlidingWindow,
			routeID:       "products",
			identityKind:  "anon",
			identityValue: "192.168.1.1",
			want:          "sw:products:anon:192.168.1.1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			got := ratelimit.BuildRedisKey(tc.algo, tc.routeID, tc.identityKind, tc.identityValue)
			if got != tc.want {
				t.Errorf("BuildRedisKey() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLimitFromPolicy_NilPolicy(t *testing.T) {
	defaults := config.DefaultLimits{
		Requests: 50,
		Window:   time.Minute,
	}
	limit := ratelimit.LimitFromPolicy(nil, defaults, "anon")
	if limit.Requests != 50 {
		t.Errorf("expected 50 requests from defaults, got %d", limit.Requests)
	}
	if limit.Window != time.Minute {
		t.Errorf("expected 1m window from defaults, got %v", limit.Window)
	}
}

func TestLimitFromPolicy_PerUserOverride(t *testing.T) {
	policy := &config.RateLimitPolicy{
		Requests: 60,
		Window:   time.Minute,
		PerUser: &config.LimitConfig{
			Requests: 120,
			Window:   time.Minute,
		},
	}
	defaults := config.DefaultLimits{Requests: 30, Window: time.Minute}

	// User identity should get per-user limit
	userLimit := ratelimit.LimitFromPolicy(policy, defaults, "user")
	if userLimit.Requests != 120 {
		t.Errorf("user limit: expected 120, got %d", userLimit.Requests)
	}

	// Anonymous should get route-level limit
	anonLimit := ratelimit.LimitFromPolicy(policy, defaults, "anon")
	if anonLimit.Requests != 60 {
		t.Errorf("anon limit: expected 60, got %d", anonLimit.Requests)
	}
}

func TestLimitFromPolicy_PerAPIKeyOverride(t *testing.T) {
	policy := &config.RateLimitPolicy{
		Requests: 60,
		Window:   time.Minute,
		PerAPIKey: &config.LimitConfig{
			Requests: 300,
			Window:   time.Minute,
		},
	}
	defaults := config.DefaultLimits{Requests: 30, Window: time.Minute}

	apiKeyLimit := ratelimit.LimitFromPolicy(policy, defaults, "apikey")
	if apiKeyLimit.Requests != 300 {
		t.Errorf("apikey limit: expected 300, got %d", apiKeyLimit.Requests)
	}
}
