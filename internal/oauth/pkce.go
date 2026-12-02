package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
)

// newState returns a random URL-safe value for the OAuth state parameter.
func newState() (string, error) {
	return randomToken(32)
}

// newCodeVerifier returns a PKCE code verifier as described by RFC 7636
// section 4.1: 32 random bytes encoded as 43 characters from the unreserved
// set [A-Za-z0-9-._~], well within the required 43-128 characters.
func newCodeVerifier() (string, error) {
	return randomToken(32)
}

// codeChallengeS256 derives the PKCE S256 challenge for a verifier.
func codeChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// randomToken returns n cryptographically random bytes encoded with
// unpadded base64url.
func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("oauth: generate random value: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
