package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The view runs without a window in tests, which click and type as a user
// would.
func TestView(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("AE Mail") {
		t.Fatalf("texts %q, want AE Mail", tt.Texts())
	}
	if !tt.HasText("收件箱") {
		t.Fatalf("texts %q, want 收件箱", tt.Texts())
	}
	if !tt.HasText("Welcome to your new inbox") {
		t.Fatalf("texts %q, want the demo message", tt.Texts())
	}
}

// The settings page's back button clears the setup state while the frame
// is still building; the rest of the pass must not touch it.
func TestSettingsBack(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.setup = &setupState{mode: setupSettings}
	tt := ui.NewTester(a.view, 1280, 900)
	if !tt.HasText("设置") || !tt.HasText("账户、外观和本地数据") {
		t.Fatalf("texts %q, want the settings page", tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	if a.setup != nil {
		t.Fatal("返回 did not close the settings page")
	}
	if !tt.HasText("收件箱") {
		t.Fatalf("texts %q, want the inbox after 返回", tt.Texts())
	}
}

// 取消 on the address step closes setup from inside the frame's own build.
func TestSetupCancel(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.setup = newSetupState()
	tt := ui.NewTester(a.view, 1280, 900)
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.setup != nil {
		t.Fatal("取消 did not close the setup page")
	}
	if !tt.HasText("收件箱") {
		t.Fatalf("texts %q, want the inbox after 取消", tt.Texts())
	}
}

// Escape leaves the settings page, as it leaves most pages.
func TestSettingsEscape(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.setup = &setupState{mode: setupSettings}
	tt := ui.NewTester(a.view, 1280, 900)
	tt.Key(0, ui.KeyEscape)
	if a.setup != nil {
		t.Fatal("Escape did not close the settings page")
	}
	if !tt.HasText("收件箱") {
		t.Fatalf("texts %q, want the inbox after Escape", tt.Texts())
	}
}
