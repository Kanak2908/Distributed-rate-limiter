package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yuvraj/gateway/internal/config"
)

const validYAML = `
server:
  port: 9090
  read_timeout: 5s
  write_timeout: 5s

redis:
  addr: "localhost:6379"

auth:
  jwt_secret: "test-secret-that-is-long-enough"

defaults:
  algorithm: sliding_window
  requests: 50
  window: 1m

routes:
  - id: "test_route"
    path: "/api/test"
    target: "http://localhost:8081"
    rate_limit:
      algorithm: token_bucket
      requests: 10
      window: 30s
      burst_size: 5
`

func TestLoad_Valid(t *testing.T) {
	path := writeTempConfig(t, validYAML)

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if cfg.Server.Port != 9090 {
		t.Errorf("expected port 9090, got %d", cfg.Server.Port)
	}
	if cfg.Server.ReadTimeout != 5*time.Second {
		t.Errorf("expected read_timeout 5s, got %v", cfg.Server.ReadTimeout)
	}
	if len(cfg.Routes) != 1 {
		t.Fatalf("expected 1 route, got %d", len(cfg.Routes))
	}

	route := cfg.Routes[0]
	if route.ID != "test_route" {
		t.Errorf("expected route ID 'test_route', got %q", route.ID)
	}
	if route.RateLimit.Algorithm != config.AlgorithmTokenBucket {
		t.Errorf("expected token_bucket, got %v", route.RateLimit.Algorithm)
	}
	if route.RateLimit.BurstSize != 5 {
		t.Errorf("expected burst_size 5, got %d", route.RateLimit.BurstSize)
	}
}

func TestLoad_MissingJWTSecret(t *testing.T) {
	yaml := `
redis:
  addr: "localhost:6379"
auth:
  jwt_secret: ""
routes:
  - path: "/api/test"
    target: "http://localhost:8081"
`
	path := writeTempConfig(t, yaml)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for missing jwt_secret")
	}
}

func TestLoad_MissingRouteTarget(t *testing.T) {
	yaml := `
auth:
  jwt_secret: "some-secret"
routes:
  - path: "/api/test"
`
	path := writeTempConfig(t, yaml)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for missing target")
	}
}

func TestLoad_ServerDefaults(t *testing.T) {
	yaml := `
auth:
  jwt_secret: "some-secret"
routes:
  - path: "/api/test"
    target: "http://localhost:8081"
`
	path := writeTempConfig(t, yaml)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	// Defaults should be applied
	if cfg.Server.Port != 8080 {
		t.Errorf("expected default port 8080, got %d", cfg.Server.Port)
	}
	if cfg.Redis.Addr != "localhost:6379" {
		t.Errorf("expected default redis addr, got %q", cfg.Redis.Addr)
	}
}

func TestRoute_RouteID(t *testing.T) {
	t.Run("uses ID when set", func(t *testing.T) {
		r := config.Route{ID: "my_route", Path: "/api/test"}
		if r.RouteID() != "my_route" {
			t.Errorf("expected 'my_route', got %q", r.RouteID())
		}
	})

	t.Run("falls back to Path when ID is empty", func(t *testing.T) {
		r := config.Route{Path: "/api/test"}
		if r.RouteID() != "/api/test" {
			t.Errorf("expected '/api/test', got %q", r.RouteID())
		}
	})
}

// writeTempConfig writes YAML content to a temp file and returns its path.
func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("failed to write temp config: %v", err)
	}
	return path
}
