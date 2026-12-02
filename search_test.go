package main

import (
	"context"
	"testing"
	"time"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo/ui"
)

func searchFixtureMessages() []Message {
	now := time.Now()
	return []Message{
		{
			ID:        "m1",
			AccountID: "demo",
			Folder:    "inbox",
			FromName:  "Mozilla Thunderbird",
			FromEmail: "no-reply@thunderbird.net",
			To:        []string{"mary@example.com"},
			Cc:        []string{"cc-team@example.com"},
			Subject:   "Welcome to your new inbox",
			Preview:   "A calm place for everything that matters.",
			Body:      "Welcome to AE Mail. Check https://example.com for docs.",
			Date:      now.Add(-10 * time.Minute),
			Unread:    true,
			Starred:   true,
		},
		{
			ID:        "m2",
			AccountID: "demo",
			Folder:    "inbox",
			FromName:  "GitHub",
			FromEmail: "notifications@github.com",
			To:        []string{"dev@example.com"},
			Subject:   "[ae-mail] Build succeeded",
			Preview:   "The Windows amd64 build finished.",
			Body:      "All checks passed for Re: \"Plan\".",
			Attachments: []Attachment{
				{Filename: "build.log", Size: 128},
			},
			Date:     now.Add(-time.Hour),
			Unread:   true,
			HasFiles: false, // Intentionally false to test len(Attachments) > 0 fallback.
		},
		{
			ID:        "m3",
			AccountID: "demo",
			Folder:    "inbox",
			FromName:  "林小满",
			FromEmail: "xiaoman.lin@example.com",
			To:        []string{"mary@example.com"},
			Cc:        []string{"design@example.com"},
			Subject:   "Re: 周末的展览",
			Preview:   "这周六下午有空吗？",
			Body:      "美术馆有一个摄影展，我们可以先喝杯咖啡。from:literal",
			Date:      now.Add(-2 * time.Hour),
			Unread:    false,
			Starred:   false,
			HasFiles:  true, // Intentionally no Attachments slice to test HasFiles flag.
		},
		{
			ID:        "m4",
			AccountID: "demo",
			Folder:    "inbox",
			FromName:  "Notion",
			FromEmail: "team@makenotion.com",
			To:        []string{"ops@example.com"},
			Subject:   "Your weekly digest",
			Preview:   "Here is what changed in your workspace.",
			Body:      "Digest weekly summary for team.",
			Date:      now.Add(-3 * time.Hour),
			Unread:    false,
			Starred:   true,
		},
	}
}

func matchedIDs(msgs []Message, raw string) []string {
	q := parseSearchQuery(raw)
	var ids []string
	for _, m := range msgs {
		if matchesSearchQuery(m, q) {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSearchOperatorsAndPhrases(t *testing.T) {
	msgs := searchFixtureMessages()

	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{name: "from name quoted phrase", query: `from:"Mozilla Thunderbird"`, want: []string{"m1"}},
		{name: "from email case insensitive", query: `FROM:NOTIFICATIONS@GITHUB.COM`, want: []string{"m2"}},
		{name: "to recipient", query: `to:dev@example.com`, want: []string{"m2"}},
		{name: "to matches cc", query: `to:design@example.com`, want: []string{"m3"}},
		{name: "subject operator", query: `subject:"weekly digest"`, want: []string{"m4"}},
		{name: "subject case insensitive", query: `Subject:BUILD`, want: []string{"m2"}},
		{name: "has attachment via slice", query: `has:attachment`, want: []string{"m2", "m3"}},
		{name: "has file alias", query: `HAS:File`, want: []string{"m2", "m3"}},
		{name: "is unread", query: `is:unread`, want: []string{"m1", "m2"}},
		{name: "is read", query: `is:read`, want: []string{"m3", "m4"}},
		{name: "is starred", query: `is:starred`, want: []string{"m1", "m4"}},
		{name: "combined unread and attachment", query: `is:unread has:attachment`, want: []string{"m2"}},
		{name: "combined unread and starred", query: `is:unread is:starred`, want: []string{"m1"}},
		{name: "combined operator and free text", query: `from:林小满 摄影展`, want: []string{"m3"}},
		{name: "multiple free text AND", query: `digest workspace`, want: []string{"m4"}},
		{name: "free text phrase exact order", query: `"weekly digest"`, want: []string{"m4"}},
		{name: "free text phrase wrong order", query: `"digest weekly"`, want: []string{"m4"}}, // Matches body "Digest weekly summary"
		{name: "free text phrase no match", query: `"changed workspace"`, want: nil},
		{name: "quoted operator literal is free text", query: `"from:literal"`, want: []string{"m3"}},
		{name: "escaped quotes in free text", query: `"Re: \"Plan\""`, want: []string{"m2"}},
		{name: "contradictory read state", query: `is:unread is:read`, want: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := matchedIDs(msgs, tc.query)
			if !equalStrings(got, tc.want) {
				t.Fatalf("query %q matched %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}

func TestSearchEmptyAndInvalidBoundaries(t *testing.T) {
	msgs := searchFixtureMessages()

	allIDs := []string{"m1", "m2", "m3", "m4"}
	for _, raw := range []string{"", "   \t\n  ", `""`, `"   "`, `"`, `from:`, `to:`, `subject:`, `has:`, `is:`, `from:"   "`} {
		got := matchedIDs(msgs, raw)
		if !equalStrings(got, allIDs) {
			t.Fatalf("boundary query %q matched %v, want all %v", raw, got, allIDs)
		}
	}

	// Unclosed quotes should degrade gracefully without dropping the token.
	if got := matchedIDs(msgs, `from:"Mozilla`); !equalStrings(got, []string{"m1"}) {
		t.Fatalf("unclosed operator quote matched %v, want [m1]", got)
	}
	if got := matchedIDs(msgs, `"calm place`); !equalStrings(got, []string{"m1"}) {
		t.Fatalf("unclosed phrase quote matched %v, want [m1]", got)
	}

	// Unknown prefixes with colons (URLs, Re:, unknown flags) remain free text.
	if got := matchedIDs(msgs, `https://example.com`); !equalStrings(got, []string{"m1"}) {
		t.Fatalf("URL query matched %v, want [m1]", got)
	}
	if got := matchedIDs(msgs, `Re: 周末`); !equalStrings(got, []string{"m3"}) {
		t.Fatalf("Re: query matched %v, want [m3]", got)
	}
	if got := matchedIDs(msgs, `is:unknown`); len(got) != 0 {
		t.Fatalf("unknown is: value matched %v, want empty", got)
	}
	if got := matchedIDs(msgs, `has:unknown`); len(got) != 0 {
		t.Fatalf("unknown has: value matched %v, want empty", got)
	}
}

func TestVisibleMessagesDemoStructuredSearch(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()

	a.search = `from:"Mozilla Thunderbird" is:unread`
	got := a.visibleMessages()
	if len(got) != 1 || got[0].ID != "m1" {
		t.Fatalf("demo structured search = %+v, want [m1]", got)
	}

	a.search = `is:unread has:attachment`
	got = a.visibleMessages()
	if len(got) != 1 || got[0].ID != "m2" {
		t.Fatalf("demo operator-only search = %+v, want [m2]", got)
	}

	// Folder scoping in demo mode still applies alongside structured search.
	a.folder = "starred"
	a.search = `is:unread`
	got = a.visibleMessages()
	if len(got) != 1 || got[0].ID != "m1" {
		t.Fatalf("demo starred folder search = %+v, want [m1]", got)
	}
}

func TestVisibleMessagesStoreStructuredAndOperatorOnlySearch(t *testing.T) {
	a := newCachedApp(t)
	ctx := context.Background()
	now := time.Now()
	if err := a.store.SaveSummaries(ctx, a.activeAccount, "inbox", []mail.MessageSummary{
		{
			UID:            1,
			MessageID:      "<1@example.com>",
			From:           mail.Address{Name: "Ada", Email: "ada@example.com"},
			To:             []mail.Address{{Email: "me@example.com"}},
			Subject:        "Quarterly budget",
			Preview:        "Numbers for Q4",
			Date:           now,
			Seen:           false,
			HasAttachments: true,
		},
		{
			UID:            2,
			MessageID:      "<2@example.com>",
			From:           mail.Address{Name: "Bo", Email: "bo@example.com"},
			To:             []mail.Address{{Email: "me@example.com"}},
			Subject:        "Annual budget",
			Preview:        "Read summary",
			Date:           now.Add(-time.Hour),
			Seen:           true,
			HasAttachments: false,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if !a.loadCachedMessages("inbox") {
		t.Fatal("failed to load cached inbox")
	}

	// Simulate FTS5 returning hits for the free-text term, then visibleMessages
	// performs secondary structured filtering over a.searchHits.
	hits, err := a.store.Search(ctx, "", "budget", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, hit := range hits {
		a.searchHits = append(a.searchHits, messageFromCache(hit))
	}
	a.search = "budget is:unread from:ada"
	got := a.visibleMessages()
	if len(got) != 1 || got[0].FromEmail != "ada@example.com" {
		t.Fatalf("secondary FTS5 filtering = %+v, want Ada", got)
	}

	// Operator-only query when FTS5 yields no searchHits falls back to filtering
	// the active message list smoothly.
	a.searchHits = nil
	a.search = "is:unread has:attachment"
	got = a.visibleMessages()
	if len(got) != 1 || got[0].FromEmail != "ada@example.com" {
		t.Fatalf("operator-only store fallback = %+v, want Ada", got)
	}
}

func TestSearchFocusAndClearShortcuts(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	a := newApp()

	tt := ui.NewTester(func(c *ui.Context) {
		a.handleShortcuts(c)
	}, 400, 200)

	tt.Key(ui.Cmd, ui.KeyF)
	if !a.focusSearch {
		t.Fatal("Cmd+F did not set focusSearch")
	}

	a.focusSearch = false
	tt.Key(0, ui.KeySlash)
	if !a.focusSearch {
		t.Fatal("/ did not set focusSearch")
	}

	a.search = "is:unread"
	a.searchScope = "is:unread"
	tt.Key(0, ui.KeyEscape)
	if a.search != "" || a.searchScope != "" {
		t.Fatalf("Escape did not clear search: search=%q scope=%q", a.search, a.searchScope)
	}

	// U and Cmd+Shift+U toggle read/unread safely even when a.win == nil.
	a.selected = 0
	before := a.messages[0].Unread
	tt.Key(0, ui.KeyU)
	if a.messages[0].Unread == before {
		t.Fatalf("U shortcut did not toggle unread state (remained %v)", before)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyU)
	if a.messages[0].Unread != before {
		t.Fatalf("Cmd+Shift+U shortcut did not toggle unread state back to %v", before)
	}
}

func TestEnsureSearchStructuredAndBodyOnlyQueries(t *testing.T) {
	a := newCachedApp(t)
	ctx := context.Background()
	now := time.Now()
	if err := a.store.SaveSummaries(ctx, a.activeAccount, "inbox", []mail.MessageSummary{
		{
			UID:            1,
			MessageID:      "<1@example.com>",
			From:           mail.Address{Name: "Ada", Email: "ada@example.com"},
			To:             []mail.Address{{Email: "me@example.com"}},
			Subject:        "Quarterly budget",
			Preview:        "Numbers for Q4",
			Date:           now,
			Seen:           false,
			HasAttachments: true,
		},
		{
			UID:       2,
			MessageID: "<2@example.com>",
			From:      mail.Address{Name: "Bo", Email: "bo@example.com"},
			To:        []mail.Address{{Email: "me@example.com"}},
			Subject:   "Plain note",
			Preview:   "Short intro",
			Date:      now.Add(-time.Hour),
			Seen:      false,
		},
	}); err != nil {
		t.Fatal(err)
	}
	// Save a body containing a keyword absent from subject/preview; SaveBody marks Seen=1,
	// so mark it unread again to test combining body search with is:unread.
	if err := a.store.SaveBody(ctx, a.activeAccount, "inbox", 2, "Confidential project nebula details", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.store.SetSeen(ctx, a.activeAccount, "inbox", 2, false); err != nil {
		t.Fatal(err)
	}
	if !a.loadCachedMessages("inbox") {
		t.Fatal("failed to load cached inbox")
	}

	waitSearch := func(query string) []Message {
		t.Helper()
		a.search = query
		a.ensureSearch()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if !a.searching {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if a.searching {
			t.Fatalf("ensureSearch(%q) timed out", query)
		}
		return a.visibleMessages()
	}

	// 1. Combined free-text + operators goes through FTS5 seed term, not raw operators.
	got := waitSearch("budget is:unread from:ada")
	if len(got) != 1 || got[0].FromEmail != "ada@example.com" {
		t.Fatalf("structured ensureSearch = %+v, want Ada", got)
	}

	// 2. Body-only FTS5 hit must not be dropped even though CachedMessage leaves m.Body empty.
	got = waitSearch("nebula is:unread from:bo")
	if len(got) != 1 || got[0].FromEmail != "bo@example.com" {
		t.Fatalf("body-only FTS5 ensureSearch = %+v, want Bo", got)
	}

	// 3. Operator-only query does not trigger a pointless FTS5 query and filters local list immediately.
	a.search = "is:unread has:attachment"
	a.ensureSearch()
	if a.searching {
		t.Fatal("operator-only query should not enter async FTS searching state")
	}
	got = a.visibleMessages()
	if len(got) != 1 || got[0].FromEmail != "ada@example.com" {
		t.Fatalf("operator-only ensureSearch = %+v, want Ada", got)
	}
}
