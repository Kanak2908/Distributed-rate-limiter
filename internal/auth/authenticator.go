// Package auth defines the Identity type and the Authenticator interface.
// Both JWT and API-key strategies implement Authenticator so the middleware
// can try them in order without knowing their internals.
package auth

import "context"

// IdentityKind distinguishes how a request was authenticated.
type IdentityKind string

const (
	KindUser   IdentityKind = "user"
	KindAPIKey IdentityKind = "apikey"
	KindAnon   IdentityKind = "anon" // unauthenticated — falls back to IP limiting
)

// Identity is the resolved caller attached to every authenticated request.
// It is placed into the request context by the auth middleware.
type Identity struct {
	Kind     IdentityKind
	UserID   string // set for KindUser and KindAPIKey (API keys resolve to a user)
	APIKeyID string // set only for KindAPIKey; the key's logical name
}

// contextKey is an unexported type to avoid collisions in context values.
type contextKey struct{}

// NewContext returns a derived context carrying the given Identity.
func NewContext(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, contextKey{}, id)
}

// FromContext retrieves the Identity from ctx. Returns the zero value (KindAnon)
// if no identity was set.
func FromContext(ctx context.Context) Identity {
	id, _ := ctx.Value(contextKey{}).(Identity)
	if id.Kind == "" {
		id.Kind = KindAnon
	}
	return id
}

// Authenticator is the interface both JWT and API-key authenticators satisfy.
// Authenticate returns (identity, nil) on success, or (zero, error) on failure.
// A nil error does NOT mean the identity is anonymous — check identity.Kind.
type Authenticator interface {
	// Authenticate inspects the HTTP request (via the provided header map and
	// raw header string) and returns the resolved Identity.
	Authenticate(authHeader string) (Identity, error)
}
