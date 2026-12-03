package main

import (
	"encoding/base64"
	"fmt"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestScreenshots renders development screenshots when AE_SHOTS is set. It is
// not part of normal test runs and adds no release behavior.
func TestScreenshots(t *testing.T) {
	if os.Getenv("AE_SHOTS") == "" {
		t.Skip("set AE_SHOTS=1 to write screenshots")
	}
	dir := os.Getenv("AE_SHOTS_DIR")
	if dir == "" {
		dir = "build/screenshots"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	a := newApp()
	a.accounts = demoAccounts()
	a.activeAccount = "demo"
	a.folders = demoFolders()
	a.messages = demoMessages()
	a.selected = 0
	a.status = "已同步"
	a.setup = nil
	a.chrome = windowChrome{
		minimize:       func() {},
		toggleMaximize: func() {},
		close:          func() {},
	}

	for _, scale := range []float32{1, 1.25, 1.5} {
		tt := ui.NewTester(a.view, 1280, 820)
		tt.SetScale(scale)
		saveTester(t, tt, fmt.Sprintf("%s/main-%s.png", dir, scaleName(scale)))
	}

	a.selected = 1
	a.richBody = true
	tt := ui.NewTester(a.view, 1280, 820)
	saveTester(t, tt, dir+"/rich-message.png")

	a.selectedIDs.Add("m1")
	a.selectedIDs.Add("m2")
	a.selectedIDs.Add("m3")
	a.selected = 1
	tt = ui.NewTester(a.view, 1280, 820)
	saveTester(t, tt, dir+"/bulk.png")
	a.selectedIDs.Clear()

	a.messages = []Message{
		{ID: "thread-a", AccountID: "demo", Folder: "inbox", UID: 21, FromName: "Ada", FromEmail: "ada@example.com", Subject: "Quarterly plan", Preview: "The first draft is attached.", Body: "The first draft is attached.", Date: time.Now().Add(-2 * time.Hour), Unread: true},
		{ID: "thread-b", AccountID: "demo", Folder: "inbox", UID: 22, FromName: "Bo", FromEmail: "bo@example.com", Subject: "Re: Quarterly plan", Preview: "Looks good to me.", Body: "Looks good to me.", InReplyTo: "thread-a", References: []string{"thread-a"}, Date: time.Now().Add(-time.Hour)},
	}
	a.selected = 0
	a.threadFocusID = ""
	tt = ui.NewTester(a.view, 1280, 820)
	saveTester(t, tt, dir+"/thread.png")

	a.messages = []Message{{
		ID: "narrow", AccountID: "demo", Folder: "inbox", UID: 23,
		FromName: "Meta", FromEmail: "notification@email.meta.com",
		Subject: "Your confirmation code for Meta Account email change",
		Preview: "Use this code to confirm your new email address.",
		Body:    "Use this code to confirm your new email address.",
		Date:    time.Now().Add(-2 * time.Hour),
	}}
	a.selected = 0
	tt = ui.NewTester(a.view, 900, 600)
	saveTester(t, tt, dir+"/reader-narrow.png")

	a.messages = []Message{{
		ID: "remote", AccountID: "demo", Folder: "inbox", UID: 24,
		FromName: "GitHub", FromEmail: "noreply@github.com",
		Subject: "trevv731-hue invited you to trevv731-hue/ae-mail",
		HTML: `<div>Note: This invitation was intended for <b>admin@bdprk.com</b>. If you were not expecting this invitation, you can ignore this email.</div>
<img alt="GitHub home" src="https://example.com/logo.png" width="40" height="38" style="outline: none; width: auto; max-width: 100%">
<p>If you were not expecting this invitation, you can ignore this email.</p>
<p>Getting a 404 error? Make sure you're signed in.</p>`,
		Date: time.Now().Add(-3 * time.Hour),
	}}
	a.selected = 0
	a.richBody = true
	a.autoLoadImages = false
	tt = ui.NewTester(a.view, 900, 600)
	saveTester(t, tt, dir+"/remote-image.png")

	a.autoLoadImages = true
	a.remoteHTML["remote"] = `<div>Note: This invitation was intended for <b>admin@bdprk.com</b>. If you were not expecting this invitation, you can ignore this email.</div>
<img alt="GitHub home" src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(logoPNG) + `" width="64" height="64">
<p>If you were not expecting this invitation, you can ignore this email.</p>
<p>Getting a 404 error? Make sure you're signed in.</p>`
	a.remoteImages["remote"] = true
	tt = ui.NewTester(a.view, 900, 600)
	saveTester(t, tt, dir+"/remote-image-loaded.png")

	a.accounts = nil
	a.activeAccount = ""
	a.setup = newSetupState()
	tt = ui.NewTester(a.view, 1280, 900)
	saveTester(t, tt, dir+"/setup.png")

	s := newSetupState()
	s.step = 1
	s.email = "you@gmail.com"
	s.password = "app-password"
	acc := Account{ID: "you@gmail.com", Name: "You", Email: s.email, Username: s.email, Provider: "gmail", IMAP: Server{Host: "imap.gmail.com", Port: 993, TLS: "ssl"}, SMTP: Server{Host: "smtp.gmail.com", Port: 465, TLS: "ssl"}}
	s.found = &discoveredAccount{Account: acc, Source: "provider preset", Note: "Gmail 推荐使用 Google 账号登录；也可以使用应用专用密码。"}
	s.showDetail = true
	a.setup = s
	tt = ui.NewTester(a.view, 1280, 900)
	saveTester(t, tt, dir+"/setup-found.png")

	// A cache-backed drafts folder, to check the draft header and list.
	cached := newCachedApp(t)
	cached.chrome = a.chrome
	cached.folder = "drafts"
	cached.status = "本地缓存"
	cached.saveDraft(&composeState{
		account: &cached.accounts[0],
		to:      "team@example.com",
		subject: "下周的发布计划",
		body:    "这是保存在本机的草稿。\n\n关闭窗口时会自动保存。",
	})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cached.loadCachedMessages("drafts") && len(cached.messages) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cached.selected = 0
	tt = ui.NewTester(cached.view, 1280, 820)
	saveTester(t, tt, dir+"/drafts.png")
	cached.closeCache()
}

func saveTester(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	// Let the entrance motion settle, so a screenshot shows the screen at
	// rest.
	tt.Advance(500 * time.Millisecond)
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
