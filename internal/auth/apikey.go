package auth

import (
	"errors"
	"strings"

	"github.com/yuvraj/gateway/internal/config"
)

// APIKeyAuthenticator validates requests carrying an "X-API-Key" header.
// The key list is passed as a snapshot from config; the middleware recreates
// this authenticator on each hot-reload via the factory.
type APIKeyAuthenticator struct {
	// index maps raw key string → APIKey config for O(1) lookup.
	index map[string]config.APIKey
}

// NewAPIKeyAuthenticator builds the lookup index from the configured key list.
func NewAPIKeyAuthenticator(keys []config.APIKey) *APIKeyAuthenticator {
	idx := make(map[string]config.APIKey, len(keys))
	for _, k := range keys {
		idx[k.Key] = k
	}
	return &APIKeyAuthenticator{index: idx}
}

// Authenticate implements Authenticator. authHeader is the raw value of the
// "X-API-Key" request header (not Authorization).
func (a *APIKeyAuthenticator) Authenticate(authHeader string) (Identity, error) {
	key := strings.TrimSpace(authHeader)
	if key == "" {
		return Identity{}, errors.New("apikey: empty key")
	}

	entry, ok := a.index[key]
	if !ok {
		return Identity{}, errors.New("apikey: unknown key")
	}

	return Identity{
		Kind:     KindAPIKey,
		UserID:   entry.UserID,
		APIKeyID: entry.Name,
	}, nil
}
