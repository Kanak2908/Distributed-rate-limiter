// tools/generate_token generates a signed JWT for manual testing.
// It reads the jwt_secret from config/gateway.yaml and prints a token
// valid for 24 hours.
//
// Usage: go run ./tools/generate_token
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/yuvraj/gateway/internal/config"
)

func main() {
	cfgPath := envOr("GATEWAY_CONFIG", "config/gateway.yaml")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":  "u_demo_user",
		"name": "Demo User",
		"role": "member",
		"iat":  now.Unix(),
		"exp":  now.Add(24 * time.Hour).Unix(),
	})

	signed, err := token.SignedString([]byte(cfg.Auth.JWTSecret))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to sign token: %v\n", err)
		os.Exit(1)
	}

	// Print just the token to stdout so it can be captured by scripts
	fmt.Print(signed)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
