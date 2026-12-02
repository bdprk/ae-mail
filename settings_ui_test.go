package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

func newTestSettingsApp(t *testing.T) *app {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("LOCALAPPDATA", tmp)
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.setup = &setupState{mode: setupSettings}
	a.chrome = windowChrome{minimize: func() {}, toggleMaximize: func() {}, close: func() {}}
	return a
}

func TestSortedTrustedSenders(t *testing.T) {
	if got := sortedTrustedSenders(nil); len(got) != 0 {
		t.Fatalf("sortedTrustedSenders(nil) = %v, want empty", got)
	}
	if got := sortedTrustedSenders(map[string]bool{}); len(got) != 0 {
		t.Fatalf("sortedTrustedSenders(empty) = %v, want empty", got)
	}

	got := sortedTrustedSenders(map[string]bool{
		" zoe@example.com ":   true,
		"Alice@Example.com":   true,
		"alice@example.com":   true,
		"bob@example.com":     true,
		"ignored@example.com": false,
		"   ":                 true,
	})
	want := []string{"alice@example.com", "bob@example.com", "zoe@example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sortedTrustedSenders = %v, want %v", got, want)
	}
}

func TestTrustedSenderAddRemoveClearLogic(t *testing.T) {
	a := newTestSettingsApp(t)

	invalidInputs := []string{"", "   ", "not-an-email", "@example.com", "alice@", "a b@example.com", "a@b@c.com"}
	for _, raw := range invalidInputs {
		a.newTrustedSender = raw
		if a.addTrustedSender(raw) {
			t.Fatalf("addTrustedSender(%q) = true, want false", raw)
		}
		if a.newTrustedSender != raw {
			t.Fatalf("invalid input cleared newTrustedSender: got %q, want %q", a.newTrustedSender, raw)
		}
	}
	if len(a.trustedSenders) != 0 {
		t.Fatalf("trustedSenders = %v, want empty after invalid adds", a.trustedSenders)
	}

	a.newTrustedSender = "  Alice@Example.COM "
	if !a.addTrustedSender(a.newTrustedSender) {
		t.Fatal("addTrustedSender valid email returned false")
	}
	if a.newTrustedSender != "" {
		t.Fatalf("newTrustedSender = %q, want cleared after valid add", a.newTrustedSender)
	}
	if !a.isTrustedSender("alice@example.com") {
		t.Fatal("alice@example.com should be trusted")
	}

	// Persisted to disk via saveState.
	stateFile := a.statePath()
	if stateFile == "" {
		t.Fatal("statePath returned empty")
	}
	if _, err := os.Stat(stateFile); err != nil {
		t.Fatalf("expected persisted state file at %s: %v", stateFile, err)
	}
	reloaded := newApp()
	reloaded.trustedSenders = map[string]bool{}
	if !reloaded.loadStateFromPath(stateFile) {
		t.Fatalf("loadStateFromPath(%s) failed", stateFile)
	}
	if !reloaded.isTrustedSender("alice@example.com") {
		t.Fatal("reloaded app missing trusted sender alice@example.com")
	}

	// Add a second sender and remove the first case-insensitively.
	if !a.addTrustedSender("bob@example.com") {
		t.Fatal("addTrustedSender(bob@example.com) returned false")
	}
	a.removeTrustedSender(" ALICE@EXAMPLE.COM ")
	if a.isTrustedSender("alice@example.com") {
		t.Fatal("alice@example.com should have been removed")
	}
	if !a.isTrustedSender("bob@example.com") {
		t.Fatal("bob@example.com should remain trusted")
	}

	// Clear all.
	a.clearTrustedSenders()
	if len(a.trustedSenders) != 0 {
		t.Fatalf("trustedSenders = %v, want empty after clearTrustedSenders", a.trustedSenders)
	}
	reloaded.trustedSenders = map[string]bool{}
	reloaded.loadStateFromPath(stateFile)
	if len(reloaded.trustedSenders) != 0 {
		t.Fatalf("reloaded trustedSenders = %v, want empty after clear", reloaded.trustedSenders)
	}
}

func TestAccountSignatureSaveAndClear(t *testing.T) {
	a := newTestSettingsApp(t)
	a.accounts = []Account{
		{ID: "acc-1", Name: "Alice", Email: "alice@example.com"},
	}

	a.accounts[0].Signature = "此致，\nAlice"
	a.saveAccountSignature("acc-1")
	if a.sigSavedAccount != "acc-1" {
		t.Fatalf("sigSavedAccount = %q, want %q", a.sigSavedAccount, "acc-1")
	}

	// Verify persisted signature on disk.
	reloaded := newApp()
	if !reloaded.loadStateFromPath(filepath.Join(filepath.Dir(a.statePath()), "accounts.json")) {
		t.Fatal("loadStateFromPath failed")
	}
	if len(reloaded.accounts) != 1 || reloaded.accounts[0].Signature != "此致，\nAlice" {
		t.Fatalf("persisted accounts = %+v, want saved signature", reloaded.accounts)
	}

	// Clear signature and guard out-of-bounds.
	a.clearAccountSignature(-1)
	a.clearAccountSignature(99)
	a.clearAccountSignature(0)
	if a.accounts[0].Signature != "" {
		t.Fatalf("Signature = %q, want empty after clear", a.accounts[0].Signature)
	}
	if a.sigSavedAccount != "" {
		t.Fatalf("sigSavedAccount = %q, want cleared after clearAccountSignature", a.sigSavedAccount)
	}
}

func TestSettingsViewHeadlessEmptyTrustedAndShortcuts(t *testing.T) {
	a := newTestSettingsApp(t)
	a.accounts[0].Signature = "Best,\nDemo"

	// Tall viewport so all settings cards render and remain clickable without clipping.
	tt := ui.NewTester(a.view, 1280, 1600)

	for _, want := range []string{
		"设置",
		"账户、外观和本地数据",
		"邮件签名",
		"远程图片信任发件人",
		"尚未添加受信任的发件人；在邮件阅读页点击「始终信任此发件人」或下方手动添加",
		"U / Ctrl + Shift + U",
		"切换已读/未读",
		"Ctrl + F",
		"聚焦搜索",
		"Ctrl + Enter",
		"写信窗口发送",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing expected settings text %q in %v", want, tt.Texts())
		}
	}

	// Save signature button updates sigSavedAccount and shows "已保存".
	if err := tt.Click("保存签名"); err != nil {
		t.Fatalf("Click(保存签名): %v", err)
	}
	if a.sigSavedAccount != a.accounts[0].ID {
		t.Fatalf("sigSavedAccount = %q, want %q", a.sigSavedAccount, a.accounts[0].ID)
	}
	if !tt.HasText("已保存") {
		t.Fatalf("expected 已保存 feedback after saving signature, texts=%v", tt.Texts())
	}

	// Clear signature button empties signature.
	if err := tt.Click("清空"); err != nil {
		t.Fatalf("Click(清空): %v", err)
	}
	if a.accounts[0].Signature != "" {
		t.Fatalf("Signature = %q, want empty after clicking 清空", a.accounts[0].Signature)
	}

	// Add invalid trusted sender shows inline validation error.
	a.newTrustedSender = "invalid-email"
	tt.Frame()
	if err := tt.Click("添加"); err != nil {
		t.Fatalf("Click(添加): %v", err)
	}
	if !tt.HasText("请输入有效的发件人邮箱地址") {
		t.Fatalf("expected validation error for invalid sender, texts=%v", tt.Texts())
	}

	// Add valid trusted sender via UI button.
	a.newTrustedSender = " News@Example.COM "
	tt.Frame()
	if err := tt.Click("添加"); err != nil {
		t.Fatalf("Click(添加): %v", err)
	}
	if !a.isTrustedSender("news@example.com") {
		t.Fatal("expected news@example.com to be added via UI")
	}
	if a.newTrustedSender != "" {
		t.Fatalf("newTrustedSender = %q, want cleared", a.newTrustedSender)
	}
	if !tt.HasText("news@example.com") {
		t.Fatalf("expected added sender in list, texts=%v", tt.Texts())
	}
	if tt.HasText("清空全部") {
		t.Fatal("清空全部 should not show when only 1 trusted sender exists")
	}

	// Render with zero accounts does not panic and shows empty-accounts signature hint.
	a.accounts = nil
	tt.Frame()
	if !tt.HasText("尚未添加账户，添加后可为每个邮箱分别设置签名。") {
		t.Fatalf("expected empty accounts signature hint, texts=%v", tt.Texts())
	}
	a.accounts = demoAccounts()
	tt.Frame()

	// Remove single trusted sender via UI button (demo account has no 移除 button).
	if err := tt.Click("移除"); err != nil {
		t.Fatalf("Click(移除): %v", err)
	}
	if len(a.trustedSenders) != 0 {
		t.Fatalf("trustedSenders = %v, want empty after clicking 移除", a.trustedSenders)
	}
	if !tt.HasText("尚未添加受信任的发件人") {
		t.Fatalf("expected empty trusted sender prompt after removal, texts=%v", tt.Texts())
	}

	// Dark mode render must not panic.
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("邮件签名") || !tt.HasText("远程图片信任发件人") {
		t.Fatalf("dark mode missing settings cards, texts=%v", tt.Texts())
	}
}

func TestSettingsViewMultiAccountAndNonEmptyTrustedSendersLightAndDark(t *testing.T) {
	a := newTestSettingsApp(t)
	a.accounts = []Account{
		{ID: "work", Name: "Work", Email: "work@example.com", Provider: "custom", Signature: "Regards,\nWork"},
		{ID: "personal", Name: "Personal", Email: "me@example.com", Provider: "gmail", Signature: "Cheers,\nMe"},
	}
	a.activeAccount = "work"
	a.sigSavedAccount = "personal"
	a.trustedSenders = map[string]bool{
		"zoe@example.com":   true,
		"alice@example.com": true,
	}

	tt := ui.NewTester(a.view, 1280, 1800)
	for _, want := range []string{
		"work@example.com",
		"me@example.com",
		"已保存",
		"alice@example.com",
		"zoe@example.com",
		"清空全部",
	} {
		if !tt.HasText(want) {
			t.Fatalf("light mode missing %q in %v", want, tt.Texts())
		}
	}

	// Dark mode with multiple accounts and non-empty whitelist.
	tt.SetDark(true)
	tt.Frame()
	for _, want := range []string{"work@example.com", "me@example.com", "alice@example.com", "清空全部"} {
		if !tt.HasText(want) {
			t.Fatalf("dark mode missing %q in %v", want, tt.Texts())
		}
	}

	// Click 清空全部 clears all trusted senders.
	if err := tt.Click("清空全部"); err != nil {
		t.Fatalf("Click(清空全部): %v", err)
	}
	if len(a.trustedSenders) != 0 {
		t.Fatalf("trustedSenders = %v, want empty after 清空全部", a.trustedSenders)
	}
	if !tt.HasText("尚未添加受信任的发件人") {
		t.Fatalf("expected empty prompt after 清空全部, texts=%v", tt.Texts())
	}
}
