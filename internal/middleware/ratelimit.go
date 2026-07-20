package middleware

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yuvraj/gateway/internal/auth"
	"github.com/yuvraj/gateway/internal/config"
	"github.com/yuvraj/gateway/internal/ratelimit"
	"go.uber.org/zap"
)

// RateLimitMiddleware encapsulates everything the rate-limit middleware needs.
// It is constructed once and its Handle() method is used as the middleware func.
// This avoids a large closure with many captured variables.
type RateLimitMiddleware struct {
	factory  *ratelimit.Factory
	cfgWatch interface{ Current() *config.Config }
	log      *zap.Logger
}

// NewRateLimit creates a RateLimitMiddleware.
// cfgWatch is typically a *config.Watcher — we use an interface to keep the
// middleware package free of a direct dependency on the config.Watcher type.
func NewRateLimit(
	factory *ratelimit.Factory,
	cfgWatch interface{ Current() *config.Config },
	log *zap.Logger,
) *RateLimitMiddleware {
	return &RateLimitMiddleware{
		factory:  factory,
		cfgWatch: cfgWatch,
		log:      log,
	}
}

// Handle returns the http.Handler middleware function.
func (m *RateLimitMiddleware) Handle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := m.cfgWatch.Current() // atomic load — always fresh
		identity := auth.FromContext(r.Context())

		// Find the matching route
		route := findRoute(cfg.Routes, r)
		if route == nil {
			// No matching route — pass through (the router will 404 anyway)
			next.ServeHTTP(w, r)
			return
		}

		// Determine effective algorithm and limit
		algo := effectiveAlgorithm(route.RateLimit, cfg.Defaults)
		limit := ratelimit.LimitFromPolicy(route.RateLimit, cfg.Defaults, string(identity.Kind))

		// Build the Redis key: two limits are checked when identity is resolved:
		// (a) the per-identity key, and (b) if identity == apikey, also per-user.
		// The stricter result (fewest remaining) wins.
		results, err := m.evaluate(r, route, algo, limit, identity)
		if err != nil {
			// On Redis error, fail open: log and let the request through.
			// This is a deliberate tradeoff — prefer availability over strict limiting
			// during transient Redis failures.
			m.log.Error("rate limit evaluation failed — failing open",
				zap.Error(err),
				zap.String("route", route.RouteID()),
			)
			next.ServeHTTP(w, r)
			return
		}

		// Populate standard rate-limit headers from the stricter result
		setRateLimitHeaders(w, results, limit)

		if !results.Allowed {
			m.log.Info("rate limit exceeded",
				zap.String("route", route.RouteID()),
				zap.String("identity_kind", string(identity.Kind)),
				zap.String("identity_value", resolvedIdentityValue(identity, r)),
				zap.String("algorithm", results.Algorithm),
			)
			w.Header().Set("Retry-After", fmt.Sprintf("%.0f", results.RetryAfter.Seconds()))
			http.Error(w, `{"error":"rate limit exceeded","retry_after_seconds":`+
				fmt.Sprintf("%.0f", results.RetryAfter.Seconds())+`}`,
				http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// evaluate calls Allow for each applicable key and returns the stricter result.
func (m *RateLimitMiddleware) evaluate(
	r *http.Request,
	route *config.Route,
	algo config.Algorithm,
	limit ratelimit.Limit,
	identity auth.Identity,
) (ratelimit.Result, error) {
	limiter, err := m.factory.LimiterFor(algo)
	if err != nil {
		return ratelimit.Result{}, err
	}

	identityKind := string(identity.Kind)
	identityValue := resolvedIdentityValue(identity, r)

	key := ratelimit.BuildRedisKey(algo, route.RouteID(), identityKind, identityValue)
	result, err := limiter.Allow(r.Context(), key, limit)
	if err != nil {
		return ratelimit.Result{}, err
	}

	// For API-key requests, also enforce the per-user limit if configured.
	// This catches cases where many different API keys share the same user account.
	if identity.Kind == auth.KindAPIKey && identity.UserID != "" && route.RateLimit != nil && route.RateLimit.PerUser != nil {
		userLimit := ratelimit.LimitFromPolicy(route.RateLimit, config.DefaultLimits{}, "user")
		userKey := ratelimit.BuildRedisKey(algo, route.RouteID(), "user", identity.UserID)
		userResult, err := limiter.Allow(r.Context(), userKey, userLimit)
		if err != nil {
			return ratelimit.Result{}, err
		}
		// Return the stricter of the two results
		if !userResult.Allowed || userResult.Remaining < result.Remaining {
			return userResult, nil
		}
	}

	return result, nil
}

// findRoute returns the first route whose path is a prefix of the request path.
// Routes are checked in config order, so more specific paths should come first.
func findRoute(routes []config.Route, r *http.Request) *config.Route {
	for i := range routes {
		route := &routes[i]
		if !strings.HasPrefix(r.URL.Path, route.Path) {
			continue
		}
		if len(route.Methods) == 0 {
			return route
		}
		for _, m := range route.Methods {
			if strings.EqualFold(m, r.Method) {
				return route
			}
		}
	}
	return nil
}

// effectiveAlgorithm resolves which algorithm to use for a route.
func effectiveAlgorithm(policy *config.RateLimitPolicy, defaults config.DefaultLimits) config.Algorithm {
	if policy != nil && policy.Algorithm != "" {
		return policy.Algorithm
	}
	return defaults.Algorithm
}

// resolvedIdentityValue returns the value used as the Redis key suffix.
// For anonymous requests it falls back to the client IP.
func resolvedIdentityValue(identity auth.Identity, r *http.Request) string {
	switch identity.Kind {
	case auth.KindUser:
		return identity.UserID
	case auth.KindAPIKey:
		return identity.APIKeyID
	default:
		return clientIP(r)
	}
}

// clientIP extracts the best-effort client IP from the request.
func clientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		if idx := strings.Index(fwd, ","); idx != -1 {
			return strings.TrimSpace(fwd[:idx])
		}
		return strings.TrimSpace(fwd)
	}
	if idx := strings.LastIndex(r.RemoteAddr, ":"); idx != -1 {
		return r.RemoteAddr[:idx]
	}
	return r.RemoteAddr
}

// setRateLimitHeaders writes standard rate-limit response headers.
func setRateLimitHeaders(w http.ResponseWriter, result ratelimit.Result, limit ratelimit.Limit) {
	w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", limit.Requests))
	w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", result.Remaining))
	w.Header().Set("X-RateLimit-Reset", fmt.Sprintf("%d", time.Now().Add(result.ResetAfter).Unix()))
	w.Header().Set("X-RateLimit-Algorithm", result.Algorithm)
}
