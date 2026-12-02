package main

import (
	"context"
	"os"
	"strings"

	"ae-mail/internal/oauth"

	"github.com/egoist/mygo"
)

// These values can be set at build time with:
//
//	-X ae-mail.GoogleClientID=... -X ae-mail.GoogleClientSecret=...
//	-X ae-mail.MicrosoftClientID=...
//
// They may also be supplied through the environment for development.
var (
	GoogleClientID     string
	GoogleClientSecret string
	MicrosoftClientID  string
)

func envOr(value, key string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return value
}

func (a *app) googleOAuthConfig() (oauth.Config, bool) {
	id := envOr(GoogleClientID, "AE_GOOGLE_CLIENT_ID")
	if strings.TrimSpace(a.oauthGoogleID) != "" {
		id = strings.TrimSpace(a.oauthGoogleID)
	}
	secret := envOr(GoogleClientSecret, "AE_GOOGLE_CLIENT_SECRET")
	if strings.TrimSpace(a.oauthGoogleSecret) != "" {
		secret = strings.TrimSpace(a.oauthGoogleSecret)
	}
	if id == "" || secret == "" {
		return oauth.Config{}, false
	}
	return oauth.GoogleConfig(id, secret), true
}

func (a *app) microsoftOAuthConfig() (oauth.Config, bool) {
	id := envOr(MicrosoftClientID, "AE_MICROSOFT_CLIENT_ID")
	if strings.TrimSpace(a.oauthMicrosoftID) != "" {
		id = strings.TrimSpace(a.oauthMicrosoftID)
	}
	if id == "" {
		// Outlook.com rejects basic auth and app passwords, so without a
		// fallback the account could never sign in. Microsoft's docs publish
		// this public desktop client for the IMAP/SMTP OAuth samples; it
		// accepts the loopback redirect and PKCE, so sign-in works out of
		// the box. A user-supplied ID above always wins.
		return oauth.MicrosoftBuiltinConfig(), true
	}
	return oauth.MicrosoftConfig(id), true
}

func (a *app) oauthConfigFor(provider string) (oauth.Config, bool) {
	switch provider {
	case "gmail", "google":
		return a.googleOAuthConfig()
	case "outlook", "microsoft":
		return a.microsoftOAuthConfig()
	}
	return oauth.Config{}, false
}

// secretForAccount returns the IMAP/SMTP secret for an account. Password
// accounts use the value stored in the credential manager; OAuth accounts
// refresh their access token when it is close to expiring.
func (a *app) secretForAccount(acc *Account) string {
	if acc == nil {
		return ""
	}
	if acc.Auth != "oauth2" {
		return a.secrets[acc.ID]
	}
	if tok := a.oauthTokens[acc.ID]; tok != nil && tok.AccessToken != "" && tok.Valid() && !tok.ExpiresSoon() {
		return tok.AccessToken
	}
	refresh := ""
	if tok := a.oauthTokens[acc.ID]; tok != nil {
		refresh = tok.RefreshToken
	}
	if refresh == "" {
		if b, err := mygo.Secrets.Get("oauth-refresh:" + acc.ID); err == nil {
			refresh = string(b)
		}
	}
	if refresh == "" {
		return ""
	}
	cfg, ok := a.oauthConfigFor(acc.Provider)
	if !ok {
		return ""
	}
	tok, err := oauth.Refresh(context.Background(), cfg, refresh)
	if err != nil {
		return ""
	}
	a.oauthTokens[acc.ID] = tok
	if tok.RefreshToken != "" {
		_ = mygo.Secrets.Set("oauth-refresh:"+acc.ID, []byte(tok.RefreshToken))
	}
	return tok.AccessToken
}

func (a *app) rememberOAuth(accountID string, tok *oauth.Tokens) {
	if tok == nil {
		return
	}
	a.oauthTokens[accountID] = tok
	if tok.RefreshToken != "" {
		_ = mygo.Secrets.Set("oauth-refresh:"+accountID, []byte(tok.RefreshToken))
	}
}
