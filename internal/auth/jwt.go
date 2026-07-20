package auth

import (
	"errors"
	"fmt"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// JWTAuthenticator validates Bearer tokens signed with HMAC-SHA256.
// Claims must include a "sub" field (user ID) and standard expiry.
type JWTAuthenticator struct {
	secret []byte
}

// NewJWTAuthenticator creates an authenticator from a raw secret string.
func NewJWTAuthenticator(secret string) *JWTAuthenticator {
	return &JWTAuthenticator{secret: []byte(secret)}
}

// claims is our JWT payload. We embed RegisteredClaims to get standard
// expiry / issuer handling for free.
type claims struct {
	jwt.RegisteredClaims
	// Extra fields we care about. "sub" is the user ID (from RegisteredClaims).
	Role string `json:"role,omitempty"`
}

// Authenticate implements Authenticator. Expects the raw Authorization header
// value, e.g. "Bearer eyJ...".
func (a *JWTAuthenticator) Authenticate(authHeader string) (Identity, error) {
	raw, found := strings.CutPrefix(authHeader, "Bearer ")
	if !found || raw == "" {
		return Identity{}, errors.New("jwt: missing or malformed Bearer token")
	}

	token, err := jwt.ParseWithClaims(raw, &claims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("jwt: unexpected signing method: %v", t.Header["alg"])
		}
		return a.secret, nil
	})
	if err != nil {
		return Identity{}, fmt.Errorf("jwt: parse failed: %w", err)
	}

	c, ok := token.Claims.(*claims)
	if !ok || !token.Valid {
		return Identity{}, errors.New("jwt: invalid claims")
	}

	userID, err := c.GetSubject()
	if err != nil || userID == "" {
		return Identity{}, errors.New("jwt: missing subject (user ID)")
	}

	return Identity{
		Kind:   KindUser,
		UserID: userID,
	}, nil
}
