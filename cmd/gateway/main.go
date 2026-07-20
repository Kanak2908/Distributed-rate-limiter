// Gateway entry point.
//
// Startup sequence:
//  1. Load configuration from YAML
//  2. Connect to Redis and preload Lua scripts
//  3. Build middleware chain (logger → auth → rate-limiter)
//  4. Register routes (each route gets its own reverse-proxy handler)
//  5. Start HTTP server with graceful shutdown on SIGINT/SIGTERM
//  6. Start config file watcher for hot-reload
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/yuvraj/gateway/internal/auth"
	"github.com/yuvraj/gateway/internal/config"
	"github.com/yuvraj/gateway/internal/middleware"
	"github.com/yuvraj/gateway/internal/proxy"
	"github.com/yuvraj/gateway/internal/ratelimit"
	"github.com/yuvraj/gateway/internal/scripts"
	"github.com/yuvraj/gateway/internal/store"
	"go.uber.org/zap"
)

func main() {
	// ── Logger ─────────────────────────────────────────────────────────────────
	log, err := zap.NewProduction()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create logger: %v\n", err)
		os.Exit(1)
	}
	defer log.Sync()

	// ── Config ─────────────────────────────────────────────────────────────────
	cfgPath := envOr("GATEWAY_CONFIG", "config/gateway.yaml")

	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatal("failed to load config", zap.String("path", cfgPath), zap.Error(err))
	}
	log.Info("config loaded", zap.String("path", cfgPath))

	// Start config watcher for hot-reload (zero downtime config changes)
	cfgWatcher, err := config.NewWatcher(cfgPath, cfg, log)
	if err != nil {
		log.Fatal("failed to start config watcher", zap.Error(err))
	}
	defer cfgWatcher.Stop()

	// ── Redis ──────────────────────────────────────────────────────────────────
	ctx := context.Background()
	redisClient, err := store.New(ctx, cfg.Redis, scripts.TokenBucket, scripts.SlidingWindow)
	if err != nil {
		log.Fatal("failed to connect to redis", zap.Error(err))
	}
	defer redisClient.Close()
	log.Info("redis connected and scripts loaded",
		zap.String("addr", cfg.Redis.Addr),
		zap.String("token_bucket_sha", redisClient.Scripts.TokenBucket[:8]+"..."),
		zap.String("sliding_window_sha", redisClient.Scripts.SlidingWindow[:8]+"..."),
	)

	// ── Auth ───────────────────────────────────────────────────────────────────
	jwtAuth := auth.NewJWTAuthenticator(cfg.Auth.JWTSecret)
	apiKeyAuth := auth.NewAPIKeyAuthenticator(cfg.Auth.APIKeys)

	// ── Rate Limit Factory ─────────────────────────────────────────────────────
	rlFactory := ratelimit.NewFactory(redisClient)

	// ── Middleware ─────────────────────────────────────────────────────────────
	authMW := middleware.Auth(jwtAuth, apiKeyAuth, log)
	rateLimitMW := middleware.NewRateLimit(rlFactory, cfgWatcher, log)

	// ── Router ─────────────────────────────────────────────────────────────────
	r := chi.NewRouter()

	// Global middleware (applied to all routes)
	r.Use(chimiddleware.Recoverer)           // recover from panics without crashing
	r.Use(chimiddleware.RequestID)           // add X-Request-ID header
	r.Use(middleware.Logger(log))            // structured access log
	r.Use(authMW)                            // resolve identity (JWT / API key / anon)
	r.Use(rateLimitMW.Handle)               // rate limiting

	// Health check — not rate-limited, no auth required
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok","service":"rate-limiter-gateway"}`))
	})

	// Register a proxy handler for each route in the config snapshot.
	// When config hot-reloads, the per-request rate-limit logic picks up the new
	// config immediately; the proxy routes themselves would require a restart to
	// change (acceptable tradeoff for a backend systems project).
	for _, route := range cfg.Routes {
		route := route // capture loop var

		stripPrefix := ""
		if route.StripPrefix {
			stripPrefix = route.Path
		}

		proxyHandler, err := proxy.New(route.Target, stripPrefix, log)
		if err != nil {
			log.Fatal("failed to create proxy",
				zap.String("route", route.Path),
				zap.String("target", route.Target),
				zap.Error(err),
			)
		}

		log.Info("registered route",
			zap.String("path", route.Path),
			zap.String("target", route.Target),
		)

		// Mount as a wildcard so all sub-paths are matched
		r.Handle(route.Path+"/*", proxyHandler)
		r.Handle(route.Path, proxyHandler)
	}

	// ── HTTP Server ────────────────────────────────────────────────────────────
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      r,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	// Start server in a goroutine; main goroutine waits for shutdown signal
	serverErr := make(chan error, 1)
	go func() {
		log.Info("gateway starting", zap.String("addr", addr))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	// ── Graceful Shutdown ──────────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-quit:
		log.Info("shutdown signal received", zap.String("signal", sig.String()))
	case err := <-serverErr:
		log.Error("server error", zap.Error(err))
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()

	log.Info("shutting down gracefully", zap.Duration("timeout", cfg.Server.ShutdownTimeout))
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", zap.Error(err))
	} else {
		log.Info("server stopped cleanly")
	}
}

// envOr returns the environment variable value or a fallback default.
func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// Ensure time package is referenced (used via cfg.Server.ShutdownTimeout)
var _ = time.Second
