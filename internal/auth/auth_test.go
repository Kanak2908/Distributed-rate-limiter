package auth_test

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/yuvraj/gateway/internal/auth"
	"github.com/yuvraj/gateway/internal/config"
)

const testSecret = "test-secret-for-unit-tests-only"

func signToken(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("failed to sign test token: %v", err)
	}
	return signed
}

// ── JWT Tests ────────────────────────────────────────────────────────────────

func TestJWTAuthenticator_ValidToken(t *testing.T) {
	a := auth.NewJWTAuthenticator(testSecret)

	token := signToken(t, jwt.MapClaims{
		"sub": "user_123",
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	id, err := a.Authenticate("Bearer " + token)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if id.Kind != auth.KindUser {
		t.Errorf("expected KindUser, got %v", id.Kind)
	}
	if id.UserID != "user_123" {
		t.Errorf("expected user_123, got %v", id.UserID)
	}
}

func TestJWTAuthenticator_ExpiredToken(t *testing.T) {
	a := auth.NewJWTAuthenticator(testSecret)

	token := signToken(t, jwt.MapClaims{
		"sub": "user_123",
		"exp": time.Now().Add(-time.Hour).Unix(), // expired
	})

	_, err := a.Authenticate("Bearer " + token)
	if err == nil {
		t.Fatal("expected error for expired token")
	}
}

func TestJWTAuthenticator_WrongSecret(t *testing.T) {
	a := auth.NewJWTAuthenticator("different-secret")

	token := signToken(t, jwt.MapClaims{
		"sub": "user_123",
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	_, err := a.Authenticate("Bearer " + token)
	if err == nil {
		t.Fatal("expected error for wrong secret")
	}
}

func TestJWTAuthenticator_MissingBearerPrefix(t *testing.T) {
	a := auth.NewJWTAuthenticator(testSecret)

	_, err := a.Authenticate("not-a-bearer-token")
	if err == nil {
		t.Fatal("expected error for missing Bearer prefix")
	}
}

func TestJWTAuthenticator_EmptyHeader(t *testing.T) {
	a := auth.NewJWTAuthenticator(testSecret)

	_, err := a.Authenticate("")
	if err == nil {
		t.Fatal("expected error for empty auth header")
	}
}

// ── API Key Tests ────────────────────────────────────────────────────────────

func TestAPIKeyAuthenticator_ValidKey(t *testing.T) {
	a := auth.NewAPIKeyAuthenticator([]config.APIKey{
		{Key: "ak_test_123", Name: "test-service", UserID: "svc_test"},
	})

	id, err := a.Authenticate("ak_test_123")
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if id.Kind != auth.KindAPIKey {
		t.Errorf("expected KindAPIKey, got %v", id.Kind)
	}
	if id.APIKeyID != "test-service" {
		t.Errorf("expected 'test-service', got %v", id.APIKeyID)
	}
	if id.UserID != "svc_test" {
		t.Errorf("expected 'svc_test', got %v", id.UserID)
	}
}

func TestAPIKeyAuthenticator_UnknownKey(t *testing.T) {
	a := auth.NewAPIKeyAuthenticator([]config.APIKey{
		{Key: "ak_valid", Name: "service", UserID: "svc"},
	})

	_, err := a.Authenticate("ak_invalid")
	if err == nil {
		t.Fatal("expected error for unknown key")
	}
}

func TestAPIKeyAuthenticator_EmptyKey(t *testing.T) {
	a := auth.NewAPIKeyAuthenticator([]config.APIKey{})

	_, err := a.Authenticate("")
	if err == nil {
		t.Fatal("expected error for empty key")
	}
}
