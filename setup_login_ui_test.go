package main

import (
	"testing"

	"ae-mail/internal/mail"
	"ae-mail/internal/oauth"

	"github.com/egoist/mygo/ui"
)

func newTestSetupApp(t *testing.T) *app {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("LOCALAPPDATA", tmp)
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.chrome = windowChrome{minimize: func() {}, toggleMaximize: func() {}, close: func() {}}
	a.setup = newSetupState()
	return a
}

func TestSetupAddressStepShowsProviderGuidance(t *testing.T) {
	a := newTestSetupApp(t)
	a.setup.email = "alice@qq.com"
	tt := ui.NewTester(a.setupView, 900, 700)
	if !tt.HasText("QQ 邮箱需要先在网页版") {
		t.Fatalf("QQ guidance missing; texts = %v", tt.Texts())
	}

	a.setup.email = "alice@163.com"
	tt = ui.NewTester(a.setupView, 900, 700)
	if !tt.HasText("163 邮箱需要开启 IMAP/SMTP") {
		t.Fatalf("163 guidance missing; texts = %v", tt.Texts())
	}
}

func TestSetupAuthHintCardRendersSteps(t *testing.T) {
	a := newTestSetupApp(t)
	a.setup.hint = &mail.AuthHint{
		Kind:      "auth-code",
		Summary:   "这里需要客户端授权码",
		Steps:     []string{"第一步：打开网页版", "第二步：生成授权码"},
		Link:      "https://mail.qq.com",
		LinkLabel: "打开 QQ 邮箱设置",
	}
	tt := ui.NewTester(a.setupView, 900, 700)
	for _, want := range []string{"这里需要客户端授权码", "第一步：打开网页版", "第二步：生成授权码", "打开 QQ 邮箱设置"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q; texts = %v", want, tt.Texts())
		}
	}
}

func TestErrorBannerOffersReauth(t *testing.T) {
	a := newTestSetupApp(t)
	a.accounts = []Account{{
		ID: "qq-1", Email: "alice@qq.com", Name: "Alice", Username: "alice@qq.com",
		Provider: "qq",
		IMAP:     Server{Host: "imap.qq.com", Port: 993, TLS: "ssl"},
		SMTP:     Server{Host: "smtp.qq.com", Port: 465, TLS: "ssl"},
	}}
	a.err = "QQ 邮箱需要 16 位客户端授权码"
	a.authHint = &mail.AuthHint{
		Kind:    "auth-code",
		Summary: "QQ 邮箱需要 16 位客户端授权码",
		Steps:   []string{"打开 QQ 邮箱设置"},
	}
	a.authHintAccount = "qq-1"

	tt := ui.NewTester(a.errorBanner, 1100, 220)
	if !tt.HasText("重新登录") || !tt.HasText("打开 QQ 邮箱设置") {
		t.Fatalf("banner missing actions; texts = %v", tt.Texts())
	}
	if err := tt.Click("重新登录"); err != nil {
		t.Fatalf("click 重新登录: %v", err)
	}
	if a.setup == nil || a.setup.mode != setupReauth {
		t.Fatalf("setup = %+v, want reauth mode", a.setup)
	}
	tt = ui.NewTester(a.setupView, 900, 700)
	if !tt.HasText("alice@qq.com") || !tt.HasText("重新登录") {
		t.Fatalf("reauth view missing account; texts = %v", tt.Texts())
	}
}

func TestOAuthSettingsPersistAndRender(t *testing.T) {
	a := newTestSettingsApp(t)
	a.oauthGoogleID = "google-id"
	a.oauthGoogleSecret = "google-secret"
	a.oauthMicrosoftID = "microsoft-id"
	a.saveState()

	reloaded := newApp()
	if !reloaded.loadStateFromPath(a.statePath()) {
		t.Fatal("loadStateFromPath failed")
	}
	if reloaded.oauthGoogleID != "google-id" || reloaded.oauthGoogleSecret != "google-secret" || reloaded.oauthMicrosoftID != "microsoft-id" {
		t.Fatalf("OAuth settings not persisted: %+v", reloaded)
	}

	tt := ui.NewTester(a.setupView, 900, 1200)
	if !tt.HasText("OAuth 登录（可选）") || !tt.HasText("保存 OAuth 设置") {
		t.Fatalf("OAuth card missing; texts = %v", tt.Texts())
	}
}

func TestOAuthConfiguredUsesSavedIDs(t *testing.T) {
	a := newTestSetupApp(t)
	if a.oauthConfigured("gmail") {
		t.Fatal("Gmail OAuth should be unconfigured by default")
	}
	if !a.oauthConfigured("outlook") {
		t.Fatal("Outlook OAuth should use the built-in Microsoft client by default")
	}
	a.oauthGoogleID = "id"
	a.oauthGoogleSecret = "secret"
	if !a.oauthConfigured("gmail") {
		t.Fatal("Gmail OAuth should be configured with a saved id and secret")
	}
	a.oauthMicrosoftID = "ms"
	if !a.oauthConfigured("outlook") {
		t.Fatal("Outlook OAuth should be configured with a saved id")
	}
}

func TestOutlookUsesBuiltinClientWhenNoID(t *testing.T) {
	a := newTestSetupApp(t)
	cfg, ok := a.oauthConfigFor("outlook")
	if !ok {
		t.Fatal("outlook should always have an OAuth config via the built-in client")
	}
	if cfg.ClientID != oauth.BuiltinMicrosoftClientID {
		t.Fatalf("built-in client = %q", cfg.ClientID)
	}
	if cfg.ClientSecret != "" {
		t.Fatal("built-in Microsoft client must not carry a secret")
	}
	a.oauthMicrosoftID = "custom-id"
	if cfg, ok = a.oauthConfigFor("outlook"); !ok || cfg.ClientID != "custom-id" {
		t.Fatalf("user-supplied ID should win: %+v", cfg)
	}
}
func TestOutlookAddressStepOffersOAuthWithoutClientID(t *testing.T) {
	a := newTestSetupApp(t)
	a.setup.email = "alice@outlook.com"
	tt := ui.NewTester(a.setupView, 900, 700)
	if !tt.HasText("使用 Microsoft 账号登录") {
		t.Fatalf("Outlook OAuth action missing; texts = %v", tt.Texts())
	}
}

func TestGmailDefaultShortcutWhenOAuthUnconfigured(t *testing.T) {
	a := newTestSetupApp(t)
	a.setup.email = "alice@gmail.com"
	tt := ui.NewTester(a.setupView, 900, 700)
	if !tt.HasText("Gmail 捷径：应用专用密码") {
		t.Fatalf("app-password shortcut missing; texts = %v", tt.Texts())
	}
	if !tt.HasText("生成应用专用密码") {
		t.Fatalf("generate link missing; texts = %v", tt.Texts())
	}
	if !tt.HasText("登录") {
		t.Fatalf("app-password sign-in button missing; texts = %v", tt.Texts())
	}
	a.oauthGoogleID = "id"
	a.oauthGoogleSecret = "secret"
	tt = ui.NewTester(a.setupView, 900, 700)
	if !tt.HasText("使用 Google 账号登录") {
		t.Fatalf("OAuth action missing once configured; texts = %v", tt.Texts())
	}
}
