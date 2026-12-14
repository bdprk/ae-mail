package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ae-mail/internal/oauth"

	"github.com/egoist/mygo/ui"
)

func TestSetupQQScanCardRenders(t *testing.T) {
	a := newTestSetupApp(t)
	a.setup.email = "alice@qq.com"

	tt := ui.NewTester(a.setupView, 900, 900)
	if !tt.HasText("扫码登录 QQ 邮箱") {
		t.Fatalf("QR sign-in button missing; texts = %v", tt.Texts())
	}

	// An in-flight scan keeps its status on the same card.
	a.setup.qq = &qqLoginState{status: "请用手机 QQ 扫描二维码"}
	tt = ui.NewTester(a.setupView, 900, 900)
	for _, want := range []string{"请用手机 QQ 扫描二维码", "刷新二维码", "取消"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q; texts = %v", want, tt.Texts())
		}
	}
}

func TestQQScanCardHiddenForOtherProviders(t *testing.T) {
	a := newTestSetupApp(t)
	a.setup.email = "alice@163.com"
	tt := ui.NewTester(a.setupView, 900, 900)
	if tt.HasText("扫码登录 QQ 邮箱") {
		t.Fatalf("QR card shown for 163; texts = %v", tt.Texts())
	}
}

func writeGoogleClientFile(t *testing.T, a *app, name, body string) {
	t.Helper()
	statePath := a.statePath()
	if statePath == "" {
		t.Fatal("statePath() is empty")
	}
	dir := filepath.Dir(statePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestGoogleOAuthReadsConsoleClientFile(t *testing.T) {
	a := newTestSetupApp(t)
	writeGoogleClientFile(t, a, "client_secret.json", `{
		"installed": {
			"client_id": "123456789012-abcdefghijklmnop.apps.googleusercontent.com",
			"client_secret": "GOCSPX-tests-only",
			"redirect_uris": ["http://localhost"]
		}
	}`)

	cfg, ok := a.googleOAuthConfig()
	if !ok {
		t.Fatal("googleOAuthConfig() = false, want the drop-in client")
	}
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		t.Errorf("client credentials empty: %+v", cfg)
	}
	if cfg.Provider != oauth.Google {
		t.Errorf("provider = %q, want google", cfg.Provider)
	}
	if !a.oauthConfigured("gmail") {
		t.Error("oauthConfigured(gmail) = false, want true")
	}
}

func TestGoogleOAuthDropInCanImpersonate(t *testing.T) {
	a := newTestSetupApp(t)
	writeGoogleClientFile(t, a, "google-oauth.json", `{
		"client_id": "123456789012-abcdefghijklmnop.apps.googleusercontent.com",
		"client_secret": "GOCSPX-tests-only",
		"impersonate_thunderbird": true
	}`)

	cfg, ok := a.googleOAuthConfig()
	if !ok {
		t.Fatal("googleOAuthConfig() = false")
	}
	if cfg.UserAgent != oauth.ThunderbirdUA {
		t.Errorf("UserAgent = %q, want the Thunderbird string", cfg.UserAgent)
	}
}

func TestGoogleOAuthSavedClientWins(t *testing.T) {
	a := newTestSetupApp(t)
	writeGoogleClientFile(t, a, "client_secret.json", `{"installed": {"client_id": "file", "client_secret": "file"}}`)
	a.oauthGoogleID = "saved"
	a.oauthGoogleSecret = "saved-secret"

	cfg, ok := a.googleOAuthConfig()
	if !ok {
		t.Fatal("googleOAuthConfig() = false")
	}
	if cfg.ClientID != "saved" || cfg.ClientSecret != "saved-secret" {
		t.Errorf("config = %+v, want the saved client", cfg)
	}
}

func TestGmailUsesGoogleButtonWhenClientConfigured(t *testing.T) {
	a := newTestSetupApp(t)
	writeGoogleClientFile(t, a, "client_secret.json", `{"installed": {"client_id": "id", "client_secret": "secret"}}`)
	a.setup.email = "alice@gmail.com"

	tt := ui.NewTester(a.setupView, 900, 900)
	if !tt.HasText("使用 Google 账号登录") {
		t.Fatalf("Google sign-in button missing; texts = %v", tt.Texts())
	}
	if tt.HasText("Gmail 捷径：应用专用密码") {
		t.Fatalf("app-password shortcut shown although OAuth is configured; texts = %v", tt.Texts())
	}
}

func TestOAuthFailureTextExplainsInvalidClient(t *testing.T) {
	text := oauthFailureText("gmail", errors.New(`oauth: token endpoint returned "invalid_client": Unauthorized`))
	for _, want := range []string{"Google 不认这个客户端", "invalid_client"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q missing %q", text, want)
		}
	}
}

// errTest is a tiny error type so the tests do not import errors just for a
// literal.
type errTest string

func (e errTest) Error() string { return string(e) }

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestReauthViewOffersQQScan(t *testing.T) {
	a := newTestSetupApp(t)
	a.accounts = []Account{{
		ID: "qq-1", Email: "alice@qq.com", Name: "Alice", Username: "alice@qq.com",
		Provider: "qq", Auth: "password",
		IMAP: Server{Host: "imap.qq.com", Port: 993, TLS: "ssl"},
		SMTP: Server{Host: "smtp.qq.com", Port: 465, TLS: "ssl"},
	}}
	a.beginReauth("qq-1")

	tt := ui.NewTester(a.setupView, 900, 900)
	if !tt.HasText("扫码登录 QQ 邮箱") {
		t.Fatalf("re-login page missing the QR shortcut; texts = %v", tt.Texts())
	}
}
