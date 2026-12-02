package oauth

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// testIDToken builds an unsigned JWT-shaped ID token with the given claims.
func testIDToken(t *testing.T, claims map[string]any) string {
	t.Helper()

	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	signature := base64.RawURLEncoding.EncodeToString([]byte("not-a-real-signature"))
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + "." + signature
}

func TestParseIDTokenClaims(t *testing.T) {
	token := testIDToken(t, map[string]any{
		"email":              "person@example.com",
		"preferred_username": "person@example.com",
		"sub":                "subject-123",
		"aud":                "client-id",
	})

	claims, err := ParseIDTokenClaims(token)
	if err != nil {
		t.Fatalf("ParseIDTokenClaims() error = %v", err)
	}
	if claims.Email != "person@example.com" {
		t.Errorf("Email = %q, want %q", claims.Email, "person@example.com")
	}
	if claims.PreferredUsername != "person@example.com" {
		t.Errorf("PreferredUsername = %q, want %q", claims.PreferredUsername, "person@example.com")
	}
	if claims.Subject != "subject-123" {
		t.Errorf("Subject = %q, want %q", claims.Subject, "subject-123")
	}
	if got := claims.EmailAddress(); got != "person@example.com" {
		t.Errorf("EmailAddress() = %q, want %q", got, "person@example.com")
	}
}

func TestParseIDTokenPreferredUsernameFallback(t *testing.T) {
	token := testIDToken(t, map[string]any{
		"preferred_username": "person@contoso.com",
		"sub":                "subject-456",
	})

	claims, err := ParseIDTokenClaims(token)
	if err != nil {
		t.Fatalf("ParseIDTokenClaims() error = %v", err)
	}
	if got := claims.EmailAddress(); got != "person@contoso.com" {
		t.Errorf("EmailAddress() = %q, want %q", got, "person@contoso.com")
	}
}

func TestParseIDTokenPaddedPayload(t *testing.T) {
	payload := base64.URLEncoding.EncodeToString([]byte(`{"email":"padded@example.com","sub":"s"}`))
	if !strings.HasSuffix(payload, "=") {
		t.Skip("payload happened to need no padding")
	}
	token := "header." + payload + ".signature"

	claims, err := ParseIDTokenClaims(token)
	if err != nil {
		t.Fatalf("ParseIDTokenClaims() error = %v", err)
	}
	if claims.Email != "padded@example.com" {
		t.Errorf("Email = %q, want %q", claims.Email, "padded@example.com")
	}
}

func TestParseIDTokenInvalid(t *testing.T) {
	tests := []string{
		"",
		"only-one-segment",
		"two.segments",
		"a.!!!!.c",
		"a." + base64.RawURLEncoding.EncodeToString([]byte(`not json`)) + ".c",
	}
	for _, token := range tests {
		if _, err := ParseIDTokenClaims(token); err == nil {
			t.Errorf("ParseIDTokenClaims(%q) = nil error, want error", token)
		}
	}
}
