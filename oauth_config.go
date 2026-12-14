package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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

// googleClientFile mirrors the JSON Google Cloud Console hands out, as well as
// the flatter shape this app writes itself. Supporting the console file means
// the user downloads client_secret.json once, drops it in the data folder, and
// never types a client ID again.
type googleClientFile struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	UserAgent    string `json:"user_agent"`
	Impersonate  bool   `json:"impersonate_thunderbird"`
	Installed    *struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	} `json:"installed"`
	Web *struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	} `json:"web"`
}

// googleClientFileNames are looked up next to accounts.json, in order. The
// second name is the file Google Cloud Console downloads verbatim.
var googleClientFileNames = []string{"google-oauth.json", "client_secret.json"}

// loadGoogleClientFile reads a drop-in Google OAuth client. It returns false
// when no usable file exists, which keeps Gmail on the app-password path.
func (a *app) loadGoogleClientFile() (oauth.Config, bool) {
	path := a.statePath()
	if path == "" {
		return oauth.Config{}, false
	}
	dir := filepath.Dir(path)
	for _, name := range googleClientFileNames {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var file googleClientFile
		if err := json.Unmarshal(data, &file); err != nil {
			continue
		}
		id, secret := file.ClientID, file.ClientSecret
		if id == "" && file.Installed != nil {
			id, secret = file.Installed.ClientID, file.Installed.ClientSecret
		}
		if id == "" && file.Web != nil {
			id, secret = file.Web.ClientID, file.Web.ClientSecret
		}
		id, secret = strings.TrimSpace(id), strings.TrimSpace(secret)
		if id == "" || secret == "" {
			continue
		}
		if file.Impersonate || strings.TrimSpace(file.UserAgent) != "" {
			cfg := oauth.GoogleImpersonatingConfig(id, secret)
			if ua := strings.TrimSpace(file.UserAgent); ua != "" {
				cfg.UserAgent = ua
			}
			return cfg, true
		}
		return oauth.GoogleConfig(id, secret), true
	}
	return oauth.Config{}, false
}

// googleOAuthConfig resolves the Gmail client in this order:
//
//  1. the client saved through Settings (the user's own registration),
//  2. a build-time client (ldflags) or the AE_GOOGLE_CLIENT_ID/SECRET
//     environment pair,
//  3. a google-oauth.json / client_secret.json dropped next to accounts.json.
//
// The first two let a personal build ship a working "使用 Google 账号登录"
// button with no setup at all; the third is the zero-rebuild path.
func (a *app) googleOAuthConfig() (oauth.Config, bool) {
	id := strings.TrimSpace(a.oauthGoogleID)
	secret := strings.TrimSpace(a.oauthGoogleSecret)
	if id != "" && secret != "" {
		return oauth.GoogleConfig(id, secret), true
	}
	buildID := envOr(GoogleClientID, "AE_GOOGLE_CLIENT_ID")
	buildSecret := envOr(GoogleClientSecret, "AE_GOOGLE_CLIENT_SECRET")
	if strings.TrimSpace(buildID) != "" && strings.TrimSpace(buildSecret) != "" {
		return oauth.GoogleConfig(strings.TrimSpace(buildID), strings.TrimSpace(buildSecret)), true
	}
	if cfg, ok := oauth.GoogleBuiltinConfig(); ok {
		return cfg, true
	}
	return a.loadGoogleClientFile()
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
