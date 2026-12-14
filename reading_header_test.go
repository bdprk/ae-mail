package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A long subject must keep the full width of the reader. The toolbar lives on
// its own row, so the subject cannot be squeezed into a one-word column.
func TestLongSubjectKeepsReaderWidth(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.messages = []Message{{
		ID: "narrow", AccountID: "demo", Folder: "inbox", UID: 23,
		FromName: "Meta", FromEmail: "notification@email.meta.com",
		Subject: "Your confirmation code for Meta Account email change",
		Preview: "Use this code to confirm your new email address.",
		Body:    "Use this code to confirm your new email address.",
	}}
	a.selected = 0
	tt := ui.NewTester(a.view, 900, 600)
	rect, ok := tt.Find("Your confirmation code for Meta Account email change")
	if !ok {
		t.Fatalf("texts %q, want the subject", tt.Texts())
	}
	if rect.W < 240 {
		t.Fatalf("subject width = %.0f, want at least 240", rect.W)
	}
	if rect.H > 84 {
		t.Fatalf("subject height = %.0f, want at most three lines", rect.H)
	}
}
