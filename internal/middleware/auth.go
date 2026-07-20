package middleware

import (
	"net/http"

	"github.com/yuvraj/gateway/internal/auth"
	"github.com/yuvraj/gateway/internal/config"
	"go.uber.org/zap"
)

// Auth returns middleware that attempts authentication via multiple strategies
// in priority order:
//  1. API key (X-API-Key header) — checked first because it's cheaper
//  2. JWT Bearer token (Authorization header)
//
// If both fail, the request continues as KindAnon so rate-limiting can still
// apply per-IP limits. Routes requiring strict auth should add a separate
// RequireAuth guard.
func Auth(
	jwtAuth *auth.JWTAuthenticator,
	apiKeyAuth *auth.APIKeyAuthenticator,
	log *zap.Logger,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var identity auth.Identity

			// Strategy 1: API key
			if apiKeyHeader := r.Header.Get("X-API-Key"); apiKeyHeader != "" {
				id, err := apiKeyAuth.Authenticate(apiKeyHeader)
				if err != nil {
					log.Debug("api key auth failed", zap.Error(err))
				} else {
					identity = id
				}
			}

			// Strategy 2: JWT Bearer (only if API key didn't match)
			if identity.Kind == "" {
				if authHeader := r.Header.Get("Authorization"); authHeader != "" {
					id, err := jwtAuth.Authenticate(authHeader)
					if err != nil {
						log.Debug("jwt auth failed", zap.Error(err))
					} else {
						identity = id
					}
				}
			}

			// Propagate identity (may be zero-value KindAnon — that's fine)
			ctx := auth.NewContext(r.Context(), identity)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireAuth is a stricter guard that can be applied to individual routes.
// It returns 401 if the request identity is anonymous.
func RequireAuth(log *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			identity := auth.FromContext(r.Context())
			if identity.Kind == auth.KindAnon {
				log.Debug("unauthenticated request blocked", zap.String("path", r.URL.Path))
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// APIKeyFromConfig rebuilds the API key authenticator from a fresh config snapshot.
// Called by the hot-reload path so new keys take effect without a restart.
func APIKeyFromConfig(cfg *config.AuthConfig) *auth.APIKeyAuthenticator {
	return auth.NewAPIKeyAuthenticator(cfg.APIKeys)
}
