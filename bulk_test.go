package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBulkSelectionAndActions(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.accounts = demoAccounts()
	a.activeAccount = "demo"
	a.folders = demoFolders()
	a.messages = demoMessages()
	a.selected = 0
	a.setup = nil
	tt := ui.NewTester(a.view, 1280, 820)

	if err := tt.Click("Welcome to your new inbox"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ClickWith(ui.Cmd, "[ae-mail] Your build succeeded"); err != nil {
		t.Fatal(err)
	}
	if got := a.selectedIDs.Len(); got != 2 {
		t.Fatalf("selected = %d, want 2", got)
	}
	if !tt.HasText("已选 2 封") {
		t.Fatalf("bulk bar missing; texts %q", tt.Texts())
	}

	// Mark both read locally; the demo account has no server to update.
	if err := tt.Click("标记已读"); err != nil {
		t.Fatal(err)
	}
	if a.selectedIDs.Len() != 0 {
		t.Fatalf("selection not cleared: %d", a.selectedIDs.Len())
	}
	for _, msg := range a.messages {
		if msg.ID == "m1" || msg.ID == "m2" {
			if msg.Unread {
				t.Errorf("%s still unread", msg.ID)
			}
		}
	}
}

func TestBulkArchiveDemo(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.accounts = demoAccounts()
	a.activeAccount = "demo"
	a.folders = demoFolders()
	a.messages = demoMessages()
	a.selected = 0
	a.setup = nil
	a.selectedIDs.Add("m1")
	a.selectedIDs.Add("m2")
	before := len(a.messages)
	a.bulkMove("archive")
	if len(a.messages) != before-2 {
		t.Fatalf("messages = %d, want %d", len(a.messages), before-2)
	}
	if a.selectedIDs.Len() != 0 {
		t.Fatalf("selection not cleared")
	}
}

func TestBulkMoveMenuOpens(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.accounts = demoAccounts()
	a.activeAccount = "demo"
	a.folders = demoFolders()
	a.messages = demoMessages()
	a.selected = 0
	a.setup = nil
	a.selectedIDs.Add("m1")
	a.selectedIDs.Add("m2")
	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("移动"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	if len(menu) == 0 {
		t.Fatalf("move menu did not open; menu=%v texts=%q", menu, tt.Texts())
	}
}
