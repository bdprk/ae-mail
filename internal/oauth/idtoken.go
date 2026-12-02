package oauth

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// IDTokenClaims is the subset of OpenID Connect ID token claims used by the
// mail client.
//
// The signature is intentionally not verified. ID tokens are parsed only
// when they arrive directly from the provider's token endpoint over TLS,
// which is the trust model for native applications (RFC 8252). Never parse
// an ID token that came from a browser redirect or any other untrusted
// source.
type IDTokenClaims struct {
	Email             string `json:"email"`
	PreferredUsername string `json:"preferred_username"`
	Subject           string `json:"sub"`
}

// EmailAddress returns the email claim, falling back to
// preferred_username, which Microsoft commonly uses for the sign-in
// address. It returns an empty string when neither claim is present.
func (c IDTokenClaims) EmailAddress() string {
	if c.Email != "" {
		return c.Email
	}
	return c.PreferredUsername
}

// ParseIDTokenClaims decodes the claims payload of a JWT ID token without
// verifying its signature. See IDTokenClaims for the trust requirements.
func ParseIDTokenClaims(idToken string) (IDTokenClaims, error) {
	var claims IDTokenClaims

	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return claims, fmt.Errorf("oauth: id_token has %d segments, want 3", len(parts))
	}

	payload := strings.TrimRight(parts[1], "=")
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return claims, fmt.Errorf("oauth: decode id_token payload: %w", err)
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return claims, fmt.Errorf("oauth: decode id_token claims: %w", err)
	}
	return claims, nil
}
