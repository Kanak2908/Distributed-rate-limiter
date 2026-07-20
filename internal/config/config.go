// Package config handles loading, parsing, and hot-reloading of gateway
// configuration from a YAML file. All types are intentionally value-oriented
// so the whole config can be atomically swapped with sync/atomic.
package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Algorithm identifies which rate-limiting algorithm to use on a route.
type Algorithm string

const (
	AlgorithmTokenBucket    Algorithm = "token_bucket"
	AlgorithmSlidingWindow  Algorithm = "sliding_window"
)

// ----------------------------------------------------------------------------
// Top-level Config
// ----------------------------------------------------------------------------

// Config is the root configuration object. It is loaded once and then
// hot-swapped atomically by the watcher — never mutated in place.
type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Redis    RedisConfig    `yaml:"redis"`
	Auth     AuthConfig     `yaml:"auth"`
	Routes   []Route        `yaml:"routes"`
	Defaults DefaultLimits  `yaml:"defaults"`
}

// ----------------------------------------------------------------------------
// Server
// ----------------------------------------------------------------------------

type ServerConfig struct {
	Port            int           `yaml:"port"`
	ReadTimeout     time.Duration `yaml:"read_timeout"`
	WriteTimeout    time.Duration `yaml:"write_timeout"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
}

func (s *ServerConfig) setDefaults() {
	if s.Port == 0 {
		s.Port = 8080
	}
	if s.ReadTimeout == 0 {
		s.ReadTimeout = 10 * time.Second
	}
	if s.WriteTimeout == 0 {
		s.WriteTimeout = 10 * time.Second
	}
	if s.ShutdownTimeout == 0 {
		s.ShutdownTimeout = 30 * time.Second
	}
}

// ----------------------------------------------------------------------------
// Redis
// ----------------------------------------------------------------------------

type RedisConfig struct {
	Addr     string `yaml:"addr"`
	Password string `yaml:"password"`
	DB       int    `yaml:"db"`
}

func (r *RedisConfig) setDefaults() {
	if r.Addr == "" {
		r.Addr = "localhost:6379"
	}
}

// ----------------------------------------------------------------------------
// Auth
// ----------------------------------------------------------------------------

type AuthConfig struct {
	// JWTSecret is the HMAC-SHA256 signing secret. In production this would
	// come from a secrets manager; for this project a config value is fine.
	JWTSecret string   `yaml:"jwt_secret"`
	APIKeys   []APIKey `yaml:"api_keys"`
}

// APIKey maps a raw key string to a logical identity used for rate limiting.
type APIKey struct {
	Key    string `yaml:"key"`
	Name   string `yaml:"name"`   // human label, e.g. "mobile-app"
	UserID string `yaml:"user_id"` // treated as the owner's user ID
}

// ----------------------------------------------------------------------------
// Routes
// ----------------------------------------------------------------------------

// Route describes a single proxied path and its associated rate-limit policy.
type Route struct {
	// ID is an optional stable identifier used as part of the Redis key.
	// Defaults to Path if not set.
	ID string `yaml:"id"`

	// Path is matched as a prefix. E.g. "/api/users" matches "/api/users/123".
	Path    string   `yaml:"path"`
	Methods []string `yaml:"methods"` // empty = all methods

	// Target is the upstream base URL, e.g. "http://users-service:8081".
	Target string `yaml:"target"`

	// StripPrefix removes Path from the forwarded request URI.
	StripPrefix bool `yaml:"strip_prefix"`

	// RateLimit overrides defaults for this specific route. Nil = use defaults.
	RateLimit *RateLimitPolicy `yaml:"rate_limit"`
}

// RouteID returns the stable ID used for Redis key construction.
func (r *Route) RouteID() string {
	if r.ID != "" {
		return r.ID
	}
	return r.Path
}

// ----------------------------------------------------------------------------
// Rate Limit Policy
// ----------------------------------------------------------------------------

// RateLimitPolicy specifies how a route should be rate-limited.
// Per-user and per-API-key limits can be set independently; if both apply to a
// request, the stricter of the two wins.
type RateLimitPolicy struct {
	Algorithm Algorithm `yaml:"algorithm"` // "token_bucket" | "sliding_window"

	// Route-wide limit (applied when no per-identity limit is configured,
	// or when identity cannot be resolved — falls back to IP).
	Requests int           `yaml:"requests"`
	Window   time.Duration `yaml:"window"`

	// BurstSize is the token-bucket bucket capacity.
	// If zero, defaults to Requests (i.e. no extra burst allowed).
	BurstSize int `yaml:"burst_size"`

	// PerUser overrides the route-wide limit for authenticated users.
	PerUser *LimitConfig `yaml:"per_user"`

	// PerAPIKey overrides the route-wide limit for API-key authenticated requests.
	PerAPIKey *LimitConfig `yaml:"per_api_key"`
}

// LimitConfig is a reusable struct for a single (requests, window) pair.
type LimitConfig struct {
	Requests  int           `yaml:"requests"`
	Window    time.Duration `yaml:"window"`
	BurstSize int           `yaml:"burst_size"`
}

// ----------------------------------------------------------------------------
// Defaults
// ----------------------------------------------------------------------------

// DefaultLimits applies when a route has no RateLimitPolicy of its own.
type DefaultLimits struct {
	Algorithm Algorithm     `yaml:"algorithm"`
	Requests  int           `yaml:"requests"`
	Window    time.Duration `yaml:"window"`
	BurstSize int           `yaml:"burst_size"`
}

func (d *DefaultLimits) setDefaults() {
	if d.Algorithm == "" {
		d.Algorithm = AlgorithmSlidingWindow
	}
	if d.Requests == 0 {
		d.Requests = 100
	}
	if d.Window == 0 {
		d.Window = time.Minute
	}
}

// ----------------------------------------------------------------------------
// Load
// ----------------------------------------------------------------------------

// Load reads, parses and validates a YAML config file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}

	cfg.applyDefaults()

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config: validate: %w", err)
	}

	return &cfg, nil
}

func (c *Config) applyDefaults() {
	c.Server.setDefaults()
	c.Redis.setDefaults()
	c.Defaults.setDefaults()

	for i := range c.Routes {
		r := &c.Routes[i]
		if r.RateLimit == nil {
			continue
		}
		if r.RateLimit.Algorithm == "" {
			r.RateLimit.Algorithm = c.Defaults.Algorithm
		}
		if r.RateLimit.BurstSize == 0 && r.RateLimit.Algorithm == AlgorithmTokenBucket {
			r.RateLimit.BurstSize = r.RateLimit.Requests
		}
	}
}

func (c *Config) validate() error {
	if c.Auth.JWTSecret == "" {
		return fmt.Errorf("auth.jwt_secret must be set")
	}
	for i, r := range c.Routes {
		if r.Path == "" {
			return fmt.Errorf("routes[%d]: path is required", i)
		}
		if r.Target == "" {
			return fmt.Errorf("routes[%d] (%s): target is required", i, r.Path)
		}
	}
	return nil
}
