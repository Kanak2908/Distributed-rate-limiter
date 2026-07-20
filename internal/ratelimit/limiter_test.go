package ratelimit_test

import (
	"testing"
	"time"

	"github.com/yuvraj/gateway/internal/ratelimit"
)

func TestLimit_RefillRate(t *testing.T) {
	tests := []struct {
		name     string
		limit    ratelimit.Limit
		wantRate float64
	}{
		{
			name:     "10 requests per minute",
			limit:    ratelimit.Limit{Requests: 10, Window: time.Minute},
			wantRate: 10.0 / 60.0,
		},
		{
			name:     "100 requests per second",
			limit:    ratelimit.Limit{Requests: 100, Window: time.Second},
			wantRate: 100.0,
		},
		{
			name:     "zero window does not divide by zero",
			limit:    ratelimit.Limit{Requests: 10, Window: 0},
			wantRate: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.limit.RefillRate()
			if got != tc.wantRate {
				t.Errorf("RefillRate() = %v, want %v", got, tc.wantRate)
			}
		})
	}
}

func TestLimit_Capacity(t *testing.T) {
	t.Run("uses BurstSize when set", func(t *testing.T) {
		l := ratelimit.Limit{Requests: 10, BurstSize: 25}
		if got := l.Capacity(); got != 25 {
			t.Errorf("Capacity() = %d, want 25", got)
		}
	})

	t.Run("falls back to Requests when BurstSize is zero", func(t *testing.T) {
		l := ratelimit.Limit{Requests: 10, BurstSize: 0}
		if got := l.Capacity(); got != 10 {
			t.Errorf("Capacity() = %d, want 10", got)
		}
	})
}
