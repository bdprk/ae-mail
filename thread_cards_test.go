package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func newThreadCardsTestApp(msgs []Message) *app {
	a := newApp()
	a.setup = nil
	a.accounts = demoAccounts()
	a.activeAccount = "demo"
	a.folders = defaultFolders()
	a.folder = "inbox"
	a.threadView = true
	a.messages = msgs
	a.selected = 0
	a.chrome = windowChrome{minimize: func() {}, toggleMaximize: func() {}, close: func() {}}
	return a
}

func TestEarlierThreadMessages(t *testing.T) {
	base := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	msgs := []Message{
		{ID: "m3", Date: base.Add(2 * time.Hour)},
		{ID: "m1", Date: base},
		{ID: "m4", Date: base.Add(3 * time.Hour)},
		{ID: "m2", Date: base.Add(time.Hour)},
	}

	got := earlierThreadMessages(msgs, "m4")
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	wantIDs := []string{"m1", "m2", "m3"}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("got[%d].ID = %q, want %q", i, got[i].ID, want)
		}
	}

	// Focusing an earlier message keeps newer ones in chronological order too.
	gotFocusMid := earlierThreadMessages(msgs, "m2")
	wantMid := []string{"m1", "m3", "m4"}
	if len(gotFocusMid) != len(wantMid) {
		t.Fatalf("len(mid) = %d, want %d", len(gotFocusMid), len(wantMid))
	}
	for i, want := range wantMid {
		if gotFocusMid[i].ID != want {
			t.Fatalf("mid[%d].ID = %q, want %q", i, gotFocusMid[i].ID, want)
		}
	}

	if gotEmpty := earlierThreadMessages(nil, "m1"); gotEmpty != nil {
		t.Fatalf("nil input = %+v, want nil", gotEmpty)
	}
	if gotSingle := earlierThreadMessages([]Message{{ID: "m1"}}, "m1"); gotSingle != nil {
		t.Fatalf("single message = %+v, want nil", gotSingle)
	}
	if gotAll := earlierThreadMessages(msgs[:2], ""); len(gotAll) != 2 || gotAll[0].ID != "m1" {
		t.Fatalf("empty activeID = %+v, want all sorted", gotAll)
	}
}

func TestThreadCardPreview(t *testing.T) {
	cases := []struct {
		name string
		msg  Message
		want string
	}{
		{
			name: "prefers preview and collapses newlines",
			msg: Message{
				Preview: "  First summary \n  continues here  ",
				Body:    "Body should not be used",
			},
			want: "First summary continues here",
		},
		{
			name: "falls back to first non-empty body line",
			msg: Message{
				Preview: "   \n\t ",
				Body:    "\r\n\r\n  First real body line  \r\nSecond line",
			},
			want: "First real body line",
		},
		{
			name: "returns empty when both preview and body are blank",
			msg: Message{
				Preview: "",
				Body:    " \r\n\t ",
			},
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := threadCardPreview(tc.msg); got != tc.want {
				t.Fatalf("threadCardPreview() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestVisibleThreadCardsCollapseThreshold(t *testing.T) {
	base := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	makeMsgs := func(n int) []Message {
		out := make([]Message, n)
		for i := 0; i < n; i++ {
			out[i] = Message{ID: string(rune('a' + i)), Date: base.Add(time.Duration(i) * time.Minute)}
		}
		return out
	}

	// Up to 3 earlier messages should not collapse.
	for n := 0; n <= 3; n++ {
		visible, hidden := visibleThreadCards(makeMsgs(n), false)
		if len(visible) != n || hidden != 0 {
			t.Fatalf("n=%d collapsed: len=%d hidden=%d, want len=%d hidden=0", n, len(visible), hidden, n)
		}
	}

	// More than 3 earlier messages: collapse to latest 2 unless expanded.
	five := makeMsgs(5) // a, b, c, d, e
	visible, hidden := visibleThreadCards(five, false)
	if hidden != 3 {
		t.Fatalf("hidden = %d, want 3", hidden)
	}
	if len(visible) != 2 || visible[0].ID != "d" || visible[1].ID != "e" {
		t.Fatalf("collapsed visible = %+v, want [d e]", visible)
	}

	visibleExp, hiddenExp := visibleThreadCards(five, true)
	if hiddenExp != 3 || len(visibleExp) != 5 {
		t.Fatalf("expanded visible = %d hidden = %d, want 5 and 3", len(visibleExp), hiddenExp)
	}
}

func TestThreadCardsViewHeadlessLightAndDark(t *testing.T) {
	base := time.Now().Add(-6 * time.Hour)
	msgs := []Message{
		{
			ID: "t1", AccountID: "demo", Folder: "inbox", UID: 1,
			FromName: "Alice", FromEmail: "alice@example.com",
			Subject: "Q2 Roadmap", Preview: "Card one summary",
			Body: "Detailed body one", Date: base, Unread: true, HasFiles: true,
		},
		{
			ID: "t2", AccountID: "demo", Folder: "inbox", UID: 2,
			FromName: "Bob", FromEmail: "bob@example.com",
			Subject: "Re: Q2 Roadmap", Preview: "Card two summary",
			Body: "Detailed body two", InReplyTo: "t1", References: []string{"t1"},
			Date: base.Add(time.Hour), Unread: false,
		},
		{
			ID: "t3", AccountID: "demo", Folder: "inbox", UID: 3,
			FromName: "", FromEmail: "carol@example.com",
			Subject: "Re: Q2 Roadmap", Preview: "",
			Body: "\nCard three fallback line\nMore text", InReplyTo: "t2", References: []string{"t1", "t2"},
			Date: base.Add(2 * time.Hour), Unread: false,
		},
		{
			ID: "t4", AccountID: "demo", Folder: "inbox", UID: 4,
			FromName: "Dave", FromEmail: "dave@example.com",
			Subject: "Re: Q2 Roadmap", Preview: "Card four summary",
			Body: "Detailed body four", InReplyTo: "t3", References: []string{"t1", "t2", "t3"},
			Date: base.Add(3 * time.Hour), Unread: true, HasFiles: true,
		},
		{
			ID: "t5", AccountID: "demo", Folder: "inbox", UID: 5,
			FromName: "Eve", FromEmail: "eve@example.com",
			Subject: "Re: Q2 Roadmap", Preview: "Card five summary",
			Body: "Detailed body five", InReplyTo: "t4", References: []string{"t1", "t2", "t3", "t4"},
			Date: base.Add(4 * time.Hour), Unread: false,
		},
		{
			ID: "t6", AccountID: "demo", Folder: "inbox", UID: 6,
			FromName: "Frank", FromEmail: "frank@example.com",
			Subject: "Re: Q2 Roadmap", Preview: "Latest reply preview",
			Body: "Latest active body six", InReplyTo: "t5", References: []string{"t1", "t2", "t3", "t4", "t5"},
			Date: base.Add(5 * time.Hour), Unread: false,
		},
	}

	a := newThreadCardsTestApp(msgs)
	// Verify nil-map safety explicitly.
	a.threadExpanded = nil

	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("对话 6 封") {
		t.Fatalf("missing thread menu button; texts=%q", tt.Texts())
	}
	if !tt.HasText("展开更早的 3 封邮件") {
		t.Fatalf("missing collapse pill; texts=%q", tt.Texts())
	}
	if !tt.HasText("Card four summary") || !tt.HasText("Card five summary") {
		t.Fatalf("missing latest 2 earlier cards; texts=%q", tt.Texts())
	}
	if tt.HasText("Card one summary") || tt.HasText("Card two summary") || tt.HasText("Card three fallback line") {
		t.Fatalf("oldest 3 cards should be collapsed initially; texts=%q", tt.Texts())
	}
	if !tt.HasText("Latest active body six") {
		t.Fatalf("active body missing; texts=%q", tt.Texts())
	}

	// Expand older cards.
	if err := tt.Click("展开更早的 3 封邮件"); err != nil {
		t.Fatalf("Click expand pill failed: %v", err)
	}
	if !a.isThreadExpanded("t6") {
		t.Fatal("expected threadExpanded[t6] to be true after clicking expand")
	}
	if !tt.HasText("收起更早的 3 封邮件") {
		t.Fatalf("missing collapse toggle after expand; texts=%q", tt.Texts())
	}
	if !tt.HasText("Card one summary") || !tt.HasText("Card two summary") || !tt.HasText("Card three fallback line") {
		t.Fatalf("older cards did not appear after expand; texts=%q", tt.Texts())
	}
	if !tt.HasText("carol@example.com") {
		t.Fatalf("empty FromName should fall back to FromEmail in thread card; texts=%q", tt.Texts())
	}

	// Click an earlier card to switch threadFocusID and read it immediately.
	if err := tt.Click("Card four summary"); err != nil {
		t.Fatalf("Click card t4 failed: %v", err)
	}
	if a.threadFocusID != "t4" {
		t.Fatalf("threadFocusID = %q, want t4", a.threadFocusID)
	}
	if !tt.HasText("Detailed body four") {
		t.Fatalf("focused message body did not update; texts=%q", tt.Texts())
	}
	if !tt.HasText("Latest reply preview") {
		t.Fatalf("previously active message should now appear as a card; texts=%q", tt.Texts())
	}

	// Collapse back and render in dark mode.
	if err := tt.Click("收起更早的 3 封邮件"); err != nil {
		t.Fatalf("Click collapse pill failed: %v", err)
	}
	if a.isThreadExpanded("t6") {
		t.Fatal("expected threadExpanded[t6] to be false after collapsing")
	}
	if tt.HasText("Card one summary") {
		t.Fatalf("card one should be hidden after collapsing; texts=%q", tt.Texts())
	}

	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("Detailed body four") || !tt.HasText("展开更早的 3 封邮件") {
		t.Fatalf("dark mode render missing expected content; texts=%q", tt.Texts())
	}

	// Verify readingView directly in light and dark modes, and confirm
	// threadView=false omits inline cards from the reading pane.
	rt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(aeTheme(c.Theme().Dark))
		a.readingView(c)
	}, 760, 720)
	if !rt.HasText("展开更早的 3 封邮件") || !rt.HasText("Latest reply preview") {
		t.Fatalf("readingView missing inline cards; texts=%q", rt.Texts())
	}
	rt.SetDark(true)
	rt.Frame()
	if !rt.HasText("展开更早的 3 封邮件") || !rt.HasText("Detailed body four") {
		t.Fatalf("dark readingView missing expected content; texts=%q", rt.Texts())
	}

	a.threadView = false
	rt.Frame()
	if rt.HasText("展开更早的 3 封邮件") || rt.HasText("Latest reply preview") || rt.HasText("对话 6 封") {
		t.Fatalf("readingView should not render thread cards when threadView is false; texts=%q", rt.Texts())
	}
}
