package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func newTestListApp() *app {
	a := newApp()
	a.setup = nil
	a.accounts = demoAccounts()
	a.activeAccount = "demo"
	a.folders = defaultFolders()
	a.folder = "inbox"
	a.chrome = windowChrome{minimize: func() {}, toggleMaximize: func() {}, close: func() {}}
	return a
}

func TestEmptyListState(t *testing.T) {
	cases := []struct {
		name     string
		folder   string
		search   string
		filter   int
		wantIcon string
		wantTitl string
		wantHint string
	}{
		{
			name:     "search takes precedence over folder and filter",
			folder:   "inbox",
			search:   "from:ada",
			filter:   1,
			wantIcon: "search",
			wantTitl: "没有匹配的邮件",
			wantHint: "可尝试 from:发件人 或 is:unread，或清空搜索再试",
		},
		{
			name:     "filter takes precedence over folder when search is blank",
			folder:   "sent",
			search:   "   ",
			filter:   2,
			wantIcon: "inbox",
			wantTitl: "这个筛选下没有邮件",
			wantHint: "切回「全部」查看当前文件夹的邮件",
		},
		{name: "inbox", folder: "inbox", wantIcon: "inbox", wantTitl: "收件箱已清空"},
		{name: "unified", folder: "unified", wantIcon: "inbox", wantTitl: "收件箱已清空"},
		{name: "empty folder id", folder: "", wantIcon: "inbox", wantTitl: "收件箱已清空"},
		{name: "starred", folder: "starred", wantIcon: "star", wantTitl: "还没有星标邮件"},
		{name: "drafts", folder: "drafts", wantIcon: "file-text", wantTitl: "没有未发送的草稿"},
		{name: "sent", folder: "sent", wantIcon: "send", wantTitl: "还没有已发送邮件"},
		{name: "archive", folder: "archive", wantIcon: "archive", wantTitl: "还没有归档邮件"},
		{name: "junk", folder: "junk", wantIcon: "circle-alert", wantTitl: "没有垃圾邮件"},
		{name: "trash", folder: "trash", wantIcon: "trash-2", wantTitl: "废纸篓是空的"},
		{name: "custom folder fallback", folder: "custom-projects", wantIcon: "inbox", wantTitl: "这里还没有邮件"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotIcon, gotTitle, gotHint := emptyListState(tc.folder, tc.search, tc.filter)
			if gotIcon != tc.wantIcon {
				t.Errorf("iconName = %q, want %q", gotIcon, tc.wantIcon)
			}
			if gotTitle != tc.wantTitl {
				t.Errorf("title = %q, want %q", gotTitle, tc.wantTitl)
			}
			if gotHint != tc.wantHint {
				t.Errorf("hint = %q, want %q", gotHint, tc.wantHint)
			}
			if icon(gotIcon) == nil {
				t.Errorf("icon(%q) returned nil", gotIcon)
			}
		})
	}
}

func TestMailListEmptyStateRecoveryButtons(t *testing.T) {
	t.Run("clear search button resets search state", func(t *testing.T) {
		a := newTestListApp()
		a.messages = demoMessages()
		a.search = "no-such-message-xyz"
		a.searchScope = "no-such-message-xyz"
		a.searchHits = []Message{{ID: "stale"}}
		a.searching = true
		a.selected = 2

		tt := ui.NewTester(a.view, 1280, 820)
		if !tt.HasText("没有匹配的邮件") {
			t.Fatal("missing search empty state title")
		}
		if !tt.HasText("可尝试 from:发件人 或 is:unread，或清空搜索再试") {
			t.Fatal("missing search empty state hint")
		}
		if err := tt.Click("清空搜索"); err != nil {
			t.Fatalf("Click(清空搜索) failed: %v", err)
		}
		if a.search != "" || a.searchScope != "" || a.searchHits != nil || a.searching || a.selected != 0 {
			t.Fatalf("search state not reset: search=%q scope=%q hits=%v searching=%v selected=%d",
				a.search, a.searchScope, a.searchHits, a.searching, a.selected)
		}
		if !tt.HasText("Welcome to your new inbox") {
			t.Fatal("inbox messages did not reappear after clearing search")
		}
	})

	t.Run("show all button resets filter", func(t *testing.T) {
		a := newTestListApp()
		a.messages = []Message{{
			ID: "read-only", AccountID: "demo", Folder: "inbox", UID: 1,
			FromName: "Ada", FromEmail: "ada@example.com", Subject: "Read message",
			Preview: "Already read", Date: time.Now(), Unread: false,
		}}
		a.filter = 1 // 未读

		tt := ui.NewTester(a.view, 1280, 820)
		if !tt.HasText("这个筛选下没有邮件") {
			t.Fatal("missing filter empty state title")
		}
		if err := tt.Click("查看全部"); err != nil {
			t.Fatalf("Click(查看全部) failed: %v", err)
		}
		if a.filter != 0 {
			t.Fatalf("filter = %d, want 0", a.filter)
		}
		if !tt.HasText("Read message") {
			t.Fatal("message did not reappear after resetting filter")
		}
	})

	t.Run("folder empty states render in light and dark mode", func(t *testing.T) {
		for _, folder := range []struct {
			id    string
			title string
		}{
			{"inbox", "收件箱已清空"},
			{"starred", "还没有星标邮件"},
			{"drafts", "没有未发送的草稿"},
			{"sent", "还没有已发送邮件"},
			{"archive", "还没有归档邮件"},
			{"junk", "没有垃圾邮件"},
			{"trash", "废纸篓是空的"},
		} {
			a := newTestListApp()
			a.folder = folder.id
			tt := ui.NewTester(a.view, 1280, 820)
			if !tt.HasText(folder.title) {
				t.Fatalf("folder %q missing light empty title %q", folder.id, folder.title)
			}
			tt.SetDark(true)
			tt.Frame()
			if !tt.HasText(folder.title) {
				t.Fatalf("folder %q missing dark empty title %q", folder.id, folder.title)
			}
		}
	})
}

func TestMailListRenderingAndOutOfBoundsSafety(t *testing.T) {
	now := time.Now()
	a := newTestListApp()
	a.accounts = []Account{
		{ID: "personal", Name: "个人邮箱", Email: "me@example.com"},
		{ID: "work", Name: "工作邮箱", Email: "work@example.com"},
	}
	a.activeAccount = "personal"
	a.folder = "unified"
	a.messages = []Message{
		{
			ID: "u1", AccountID: "personal", Folder: "inbox", UID: 1,
			FromName: "Alice", FromEmail: "alice@example.com",
			Subject: "未读会话消息", Preview: "请查看最新进展",
			Date: now.Add(-10 * time.Minute), Unread: true, Starred: true, HasFiles: true,
		},
		{
			ID: "u2", AccountID: "personal", Folder: "inbox", UID: 2,
			FromName: "Bob", FromEmail: "bob@example.com",
			Subject: "Re: 未读会话消息", Preview: "已收到",
			InReplyTo: "u1", References: []string{"u1"},
			Date: now.Add(-5 * time.Minute), Unread: false,
		},
		{
			ID: "r1", AccountID: "work", Folder: "inbox", UID: 3,
			FromName: "Carol", FromEmail: "carol@example.com",
			Subject: "已读归档通知", Preview: "上季度总结已完成",
			Date: now.Add(-2 * time.Hour), Unread: false,
		},
	}
	a.selected = 0

	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("Re: 未读会话消息") {
		t.Fatal("threaded subject missing")
	}
	if !tt.HasText("2 封") {
		t.Fatal("thread count chip missing")
	}
	if !tt.HasText("个人邮箱") || !tt.HasText("工作邮箱") {
		t.Fatal("unified inbox account chip missing")
	}
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("已读归档通知") {
		t.Fatal("read message missing in dark mode")
	}

	// Verify messageRow handles out-of-bounds indices without panicking.
	oobTester := ui.NewTester(func(c *ui.Context) {
		a.messageRow(ui.ListRow{Context: c, Index: -1}, a.messages)
		a.messageRow(ui.ListRow{Context: c, Index: len(a.messages)}, a.messages)
		a.messageRow(ui.ListRow{Context: c, Index: 0}, nil)
	}, 400, 200)
	oobTester.Frame()
}
