package oauth

import (
	"regexp"
	"testing"
)

func TestCodeChallengeS256RFC7636(t *testing.T) {
	// Test vector from RFC 7636 appendix B.
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const want = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"

	if got := codeChallengeS256(verifier); got != want {
		t.Fatalf("codeChallengeS256() = %q, want %q", got, want)
	}
}

func TestNewCodeVerifier(t *testing.T) {
	pattern := regexp.MustCompile(`^[A-Za-z0-9\-._~]{43,128}$`)
	seen := make(map[string]bool)

	for i := 0; i < 16; i++ {
		verifier, err := newCodeVerifier()
		if err != nil {
			t.Fatalf("newCodeVerifier() error = %v", err)
		}
		if !pattern.MatchString(verifier) {
			t.Fatalf("newCodeVerifier() = %q, not a valid RFC 7636 verifier", verifier)
		}
		if seen[verifier] {
			t.Fatalf("newCodeVerifier() returned a duplicate value")
		}
		seen[verifier] = true
	}
}

func TestNewState(t *testing.T) {
	first, err := newState()
	if err != nil {
		t.Fatalf("newState() error = %v", err)
	}
	second, err := newState()
	if err != nil {
		t.Fatalf("newState() error = %v", err)
	}
	if first == second {
		t.Fatal("newState() returned a duplicate value")
	}
	if len(first) != 43 {
		t.Fatalf("newState() length = %d, want 43", len(first))
	}
	if matched, _ := regexp.MatchString(`^[A-Za-z0-9_-]+$`, first); !matched {
		t.Fatalf("newState() = %q, want URL-safe base64", first)
	}
}
