// Command release-sign signs build/SHA256SUMS with the Ed25519 update key, so
// a download can be checked against the same key the app trusts for updates.
//
//	MYGO_UPDATER_PRIVATE_KEY=$(cat mygo-update.key) go run ./tools/release-sign
//
// It writes build/SHA256SUMS.sig (base64) and prints the public key. This is
// not Windows Authenticode signing and does not affect SmartScreen.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	key := strings.TrimSpace(os.Getenv("MYGO_UPDATER_PRIVATE_KEY"))
	if key == "" {
		fmt.Fprintln(os.Stderr, "MYGO_UPDATER_PRIVATE_KEY is not set")
		os.Exit(2)
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		fmt.Fprintln(os.Stderr, "MYGO_UPDATER_PRIVATE_KEY is not a base64 Ed25519 private key")
		os.Exit(2)
	}
	priv := ed25519.PrivateKey(raw)
	sums := filepath.Join("build", "SHA256SUMS")
	data, err := os.ReadFile(sums)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", sums, err)
		os.Exit(1)
	}
	sig := ed25519.Sign(priv, data)
	out := sums + ".sig"
	if err := os.WriteFile(out, []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", out, err)
		os.Exit(1)
	}
	pub := priv.Public().(ed25519.PublicKey)
	fmt.Printf("signed %s -> %s\npublic key: %s\n", sums, out, base64.StdEncoding.EncodeToString(pub))
}
