// Package store wraps the Redis client and manages Lua script loading.
// All rate-limiting algorithms call through this package to ensure scripts
// are pre-loaded once at startup (SCRIPT LOAD → SHA) and invoked cheaply
// thereafter with EVALSHA.
package store

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
	"github.com/yuvraj/gateway/internal/config"
)

// ScriptSHAs holds the SHA1 hashes of preloaded Lua scripts.
// Redis stores compiled scripts by SHA so we don't resend script text
// on every request — this is the production pattern used by Kong/Envoy.
type ScriptSHAs struct {
	TokenBucket   string
	SlidingWindow string
}

// Client is a thin wrapper around *redis.Client that additionally carries
// the preloaded script SHAs. All callers use EVALSHA rather than EVAL.
type Client struct {
	*redis.Client
	Scripts ScriptSHAs
}

// New creates and validates a Redis connection, then preloads both Lua scripts.
func New(ctx context.Context, cfg config.RedisConfig, tokenBucketScript, slidingWindowScript string) (*Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
	})

	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("store: redis ping failed (%s): %w", cfg.Addr, err)
	}

	tbSHA, err := rdb.ScriptLoad(ctx, tokenBucketScript).Result()
	if err != nil {
		return nil, fmt.Errorf("store: failed to load token_bucket script: %w", err)
	}

	swSHA, err := rdb.ScriptLoad(ctx, slidingWindowScript).Result()
	if err != nil {
		return nil, fmt.Errorf("store: failed to load sliding_window script: %w", err)
	}

	return &Client{
		Client: rdb,
		Scripts: ScriptSHAs{
			TokenBucket:   tbSHA,
			SlidingWindow: swSHA,
		},
	}, nil
}

// EvalSHAInts is a convenience helper that runs an EVALSHA command and returns
// the result as a []int64, which is what both rate-limit scripts return.
func (c *Client) EvalSHAInts(ctx context.Context, sha string, keys []string, args ...interface{}) ([]int64, error) {
	result, err := c.EvalSha(ctx, sha, keys, args...).Result()
	if err != nil {
		return nil, err
	}

	raw, ok := result.([]interface{})
	if !ok {
		return nil, fmt.Errorf("store: unexpected evalsha response type %T", result)
	}

	ints := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok {
			return nil, fmt.Errorf("store: unexpected element type %T at index %d", v, i)
		}
		ints[i] = n
	}
	return ints, nil
}
