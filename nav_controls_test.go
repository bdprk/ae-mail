package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func navTestApp() *app {
	a := newTestListApp()
	a.folders = demoFolders()
	a.messages = demoMessages()
	a.selected = 0
	return a
}

// The filter's pill is a control of its own: clicking a label still chooses
// the filter, and the choice still clears the bulk selection.
func TestFilterControlChoosesByClick(t *testing.T) {
	a := navTestApp()
	a.selectedIDs.Add("m1")
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)

	if err := tt.Click("未读"); err != nil {
		t.Fatalf("Click(未读): %v", err)
	}
	tt.Frame()
	if a.filter != 1 {
		t.Fatalf("filter = %d, want 1", a.filter)
	}
	if a.selectedIDs.Len() != 0 {
		t.Fatal("the bulk choice survived a filter change")
	}
}

// The mailboxes are still chosen by a click, and a choice reloads the list.
func TestFoldersChooseByClick(t *testing.T) {
	a := navTestApp()
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)

	if err := tt.Click("废纸篓"); err != nil {
		t.Fatalf("Click(废纸篓): %v", err)
	}
	tt.Frame()
	if a.folder != "trash" {
		t.Fatalf("folder = %q, want trash", a.folder)
	}
}

func TestPillStretchFollowsSpeed(t *testing.T) {
	cases := []struct {
		velocity, max, want float32
	}{
		{0, 6, 0},
		{100, 6, 2},
		{-200, 6, 4},
		{10000, 6, 6},
	}
	for _, c := range cases {
		if got := pillStretch(c.velocity, c.max); got != c.want {
			t.Errorf("pillStretch(%v, %v) = %v, want %v", c.velocity, c.max, got, c.want)
		}
	}
}
