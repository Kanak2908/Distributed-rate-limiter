// Package proxy implements a reverse proxy that forwards requests to configured
// upstream services. It sets the standard forwarding headers and handles
// URL rewriting (optional prefix stripping).
package proxy

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"go.uber.org/zap"
)

// Handler wraps httputil.ReverseProxy with a target URL and optional prefix stripping.
type Handler struct {
	target      *url.URL
	stripPrefix string
	proxy       *httputil.ReverseProxy
	log         *zap.Logger
}

// New creates a reverse-proxy Handler for the given target URL string.
// stripPrefix is removed from the front of the request path before forwarding;
// pass an empty string to disable.
func New(targetURL, stripPrefix string, log *zap.Logger) (*Handler, error) {
	target, err := url.Parse(targetURL)
	if err != nil {
		return nil, fmt.Errorf("proxy: invalid target URL %q: %w", targetURL, err)
	}

	h := &Handler{
		target:      target,
		stripPrefix: stripPrefix,
		log:         log,
	}

	rp := &httputil.ReverseProxy{
		Director:       h.director,
		ModifyResponse: h.modifyResponse,
		ErrorHandler:   h.errorHandler,
	}
	h.proxy = rp
	return h, nil
}

// ServeHTTP satisfies http.Handler so Handler can be used directly in chi routes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.proxy.ServeHTTP(w, r)
}

// director rewrites the request before it is sent to the upstream.
func (h *Handler) director(req *http.Request) {
	req.URL.Scheme = h.target.Scheme
	req.URL.Host = h.target.Host

	// Strip the matched route prefix if configured
	if h.stripPrefix != "" {
		req.URL.Path = strings.TrimPrefix(req.URL.Path, h.stripPrefix)
		if !strings.HasPrefix(req.URL.Path, "/") {
			req.URL.Path = "/" + req.URL.Path
		}
	}

	// Prepend the target's base path (if any), e.g. target = http://host/v1
	if h.target.Path != "" && h.target.Path != "/" {
		req.URL.Path = strings.TrimRight(h.target.Path, "/") + req.URL.Path
	}

	// Standard forwarding headers
	req.Header.Set("X-Forwarded-Host", req.Host)
	req.Header.Set("X-Origin-Host", h.target.Host)

	clientIP := realIP(req)
	prior := req.Header.Get("X-Forwarded-For")
	if prior == "" {
		req.Header.Set("X-Forwarded-For", clientIP)
	} else {
		req.Header.Set("X-Forwarded-For", prior+", "+clientIP)
	}

	// Remove hop-by-hop headers per RFC 7230 §6.1
	req.Header.Del("X-Forwarded-Proto") // will be set below
	if req.TLS != nil {
		req.Header.Set("X-Forwarded-Proto", "https")
	} else {
		req.Header.Set("X-Forwarded-Proto", "http")
	}

	// The Host header should be that of the upstream, not the gateway
	req.Host = h.target.Host
}

// modifyResponse stamps a header so clients can identify this gateway.
func (h *Handler) modifyResponse(resp *http.Response) error {
	resp.Header.Set("X-Gateway", "rate-limiter-gateway/1.0")
	return nil
}

// errorHandler logs upstream errors and returns a 502.
func (h *Handler) errorHandler(w http.ResponseWriter, r *http.Request, err error) {
	h.log.Error("upstream error",
		zap.String("target", h.target.String()),
		zap.String("path", r.URL.Path),
		zap.Error(err),
	)
	http.Error(w, "bad gateway", http.StatusBadGateway)
}

// realIP extracts the real client IP respecting X-Real-IP and X-Forwarded-For.
func realIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		// Take the first (leftmost) IP — it's the original client
		if idx := strings.Index(fwd, ","); idx != -1 {
			return strings.TrimSpace(fwd[:idx])
		}
		return strings.TrimSpace(fwd)
	}
	// Fall back to RemoteAddr (strip port if present)
	if idx := strings.LastIndex(r.RemoteAddr, ":"); idx != -1 {
		return r.RemoteAddr[:idx]
	}
	return r.RemoteAddr
}
