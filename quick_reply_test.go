package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQuickReplyOutgoingKeepsThreadChain(t *testing.T) {
	acc := &Account{ID: "me", Name: "Mary", Email: "mary@example.com"}
	msg := &Message{
		ID:         "child@example.com",
		FromName:   "Ada",
		FromEmail:  "ada@example.com",
		Subject:    "Quarterly plan",
		References: []string{"root@example.com", "parent@example.com"},
	}
	out := quickReplyOutgoing(acc, msg, "Looks good.")
	if len(out.To) != 1 || out.To[0].Email != "ada@example.com" {
		t.Fatalf("to = %+v", out.To)
	}
	if out.Subject != "Re: Quarterly plan" {
		t.Fatalf("subject = %q", out.Subject)
	}
	if len(out.InReplyTo) != 1 || out.InReplyTo[0] != "child@example.com" {
		t.Fatalf("in-reply-to = %v", out.InReplyTo)
	}
	want := []string{"root@example.com", "parent@example.com", "child@example.com"}
	if strings.Join(out.References, ",") != strings.Join(want, ",") {
		t.Fatalf("references = %v, want %v", out.References, want)
	}
	if out.Text != "Looks good." || !strings.Contains(out.HTML, "Looks good.") {
		t.Fatalf("body = %q / %q", out.Text, out.HTML)
	}
}

func TestQuickReplyBarAppearsInReader(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("发送") {
		t.Fatalf("texts %q, want the quick reply send button", tt.Texts())
	}
}

func TestQuickReplyEnterSendsInDemo(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	tt := ui.NewTester(a.view, 1280, 820)
	send, ok := tt.Find("发送")
	if !ok {
		t.Fatalf("texts %q, want the quick reply send button", tt.Texts())
	}
	// The input shares the row with the send button; click well inside it.
	tt.ClickAt(send.X-120, send.Y+send.H/2)
	tt.Type("Thanks, on it.")
	tt.Key(0, ui.KeyEnter)
	if a.quickReply != "" {
		t.Fatalf("quick reply = %q, want cleared after send", a.quickReply)
	}
	if a.status != "已发送（演示）" {
		t.Fatalf("status = %q", a.status)
	}
}

