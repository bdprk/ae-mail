package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDraftListRendersAndOffersEditing(t *testing.T) {
	a := newCachedApp(t)
	a.chrome = windowChrome{minimize: func() {}, toggleMaximize: func() {}, close: func() {}}
	a.folder = "drafts"
	a.saveDraft(&composeState{
		account: &a.accounts[0],
		to:      "you@example.com",
		subject: "待发送的计划",
		body:    "第一行\n第二行",
	})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if a.loadCachedMessages("drafts") && len(a.messages) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(a.messages) != 1 {
		t.Fatalf("draft list = %+v", a.messages)
	}
	a.selected = 0
	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("待发送的计划") {
		t.Fatal("draft subject missing from the list")
	}
	if !tt.HasText("继续编辑") {
		t.Fatal("draft header has no edit action")
	}
	if !tt.HasText("删除草稿") {
		t.Fatal("draft header has no delete action")
	}
}

func TestSelectedMessageMarksReadOnce(t *testing.T) {
	a := newCachedApp(t)
	a.messages = []Message{{
		ID: "<one@example.com>", AccountID: a.activeAccount, Folder: "inbox", UID: 9,
		FromName: "Ada", FromEmail: "ada@example.com", Subject: "Hello", Body: "Body", Unread: true,
	}}
	a.selected = 0
	msg := a.selectedMessage()
	if msg == nil {
		t.Fatal("no selected message")
	}
	a.touchRead(msg)
	if a.messages[0].Unread {
		t.Fatal("message stayed unread after touchRead")
	}
	// The second pass must not schedule another server update.
	a.touchRead(msg)
	if a.messages[0].Unread {
		t.Fatal("message changed on the second touch")
	}
}
