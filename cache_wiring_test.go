package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ae-mail/internal/mail"
	"ae-mail/internal/store"
)

func newCachedApp(t *testing.T) *app {
	t.Helper()
	st, err := store.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &app{
		accounts:      []Account{{ID: "me@example.com", Name: "Me", Email: "me@example.com"}},
		activeAccount: "me@example.com",
		folders:       defaultFolders(),
		folder:        "inbox",
		sidebarWidth:  248,
		listWidth:     380,
		showSidebar:   true,
		store:         st,
		cacheDir:      t.TempDir(),
		secrets:       map[string]string{},
		loadingBody:   map[string]bool{},
		bodyErr:       map[string]string{},
	}
}

func TestCachedMessagesFeedTheList(t *testing.T) {
	a := newCachedApp(t)
	ctx := context.Background()
	now := time.Now()
	if err := a.store.SaveSummaries(ctx, a.activeAccount, "inbox", []mail.MessageSummary{
		{UID: 7, MessageID: "<one@example.com>", From: mail.Address{Name: "Ada", Email: "ada@example.com"}, Subject: "Quarterly budget", Preview: "Numbers for Q4", Date: now, Seen: true},
		{UID: 8, MessageID: "<two@example.com>", From: mail.Address{Name: "Bo", Email: "bo@example.com"}, Subject: "Lunch", Date: now.Add(-time.Hour), Seen: false, Flagged: true},
	}); err != nil {
		t.Fatal(err)
	}
	if !a.loadCachedMessages("inbox") {
		t.Fatal("cached inbox was not loaded")
	}
	if len(a.messages) != 2 {
		t.Fatalf("messages = %d, want 2", len(a.messages))
	}
	if a.messages[0].Subject != "Quarterly budget" || a.messages[0].FromName != "Ada" {
		t.Fatalf("unexpected first message: %+v", a.messages[0])
	}
	if a.messages[0].Folder != "inbox" {
		t.Fatalf("folder = %q, want inbox", a.messages[0].Folder)
	}

	// Starred is a cache view that spans folders.
	if !a.loadCachedMessages("starred") {
		t.Fatal("starred view was empty")
	}
	if len(a.messages) != 1 || a.messages[0].UID != 8 {
		t.Fatalf("starred = %+v", a.messages)
	}
}

func TestSearchResultsBecomeVisibleMessages(t *testing.T) {
	a := newCachedApp(t)
	ctx := context.Background()
	now := time.Now()
	_ = a.store.SaveSummaries(ctx, a.activeAccount, "inbox", []mail.MessageSummary{
		{UID: 1, MessageID: "<a@example.com>", From: mail.Address{Email: "ada@example.com"}, Subject: "Quarterly budget", Preview: "Numbers", Date: now, Seen: true},
		{UID: 2, MessageID: "<b@example.com>", From: mail.Address{Email: "bo@example.com"}, Subject: "Lunch", Date: now, Seen: true},
	})
	hits, err := a.store.Search(ctx, "", "budget", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, hit := range hits {
		a.searchHits = append(a.searchHits, messageFromCache(hit))
	}
	a.search = "budget"
	got := a.visibleMessages()
	if len(got) != 1 || got[0].Subject != "Quarterly budget" {
		t.Fatalf("visible search = %+v", got)
	}
	if a.folderLabel(got[0].Folder) != "收件箱" {
		t.Fatalf("folder label = %q", a.folderLabel(got[0].Folder))
	}
}

func TestDraftAutosaveCopiesAttachments(t *testing.T) {
	a := newCachedApp(t)
	co := &composeState{
		account:     &a.accounts[0],
		to:          "you@example.com",
		subject:     "Plan",
		body:        "Attached.",
		attachments: []mail.Attachment{{Filename: "note.txt", Size: 5, Data: []byte("hello")}},
	}
	a.saveDraft(co)
	if !co.draftSaved || co.draftID == "" {
		t.Fatal("draft id was not assigned")
	}
	var drafts []store.Draft
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drafts, _ = a.store.Drafts(context.Background(), a.activeAccount)
		if len(drafts) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(drafts) != 1 {
		t.Fatalf("drafts = %d, want 1", len(drafts))
	}
	d := drafts[0]
	if d.Subject != "Plan" || d.To != "you@example.com" {
		t.Fatalf("draft = %+v", d)
	}
	if len(d.AttachmentPaths) != 1 {
		t.Fatalf("paths = %v", d.AttachmentPaths)
	}
	data, err := os.ReadFile(d.AttachmentPaths[0])
	if err != nil || string(data) != "hello" {
		t.Fatalf("attachment copy = %q, %v", data, err)
	}
	if got := stripAttachmentPrefix(filepath.Base(d.AttachmentPaths[0])); got != "note.txt" {
		t.Fatalf("restored filename = %q", got)
	}

	list := messagesFromDrafts(drafts)
	if len(list) != 1 || !isDraftMessage(list[0]) {
		t.Fatalf("draft list = %+v", list)
	}
	if list[0].Subject != "Plan" || draftIDFromMessage(list[0]) != d.ID {
		t.Fatalf("draft message = %+v", list[0])
	}

	a.deleteDraft(d.ID)
	if left, _ := a.store.Drafts(context.Background(), a.activeAccount); len(left) != 0 {
		t.Fatalf("draft was not deleted: %+v", left)
	}
}

func TestEmptyComposeIsNotSaved(t *testing.T) {
	a := newCachedApp(t)
	co := &composeState{account: &a.accounts[0]}
	a.saveDraft(co)
	time.Sleep(80 * time.Millisecond)
	if drafts, _ := a.store.Drafts(context.Background(), a.activeAccount); len(drafts) != 0 {
		t.Fatalf("empty draft was saved: %+v", drafts)
	}
}

func TestOutboxEnqueueKeepsPayloadAndAttachments(t *testing.T) {
	a := newCachedApp(t)
	out := mail.Outgoing{
		From:        mail.Address{Name: "Me", Email: "me@example.com"},
		To:          []mail.Address{{Email: "you@example.com"}},
		Subject:     "Offline",
		Text:        "Sent later",
		HTML:        "<p>Sent later</p>",
		Attachments: []mail.Attachment{{Filename: "a.txt", Data: []byte("data")}},
	}
	if err := a.enqueueOutbox(&a.accounts[0], out); err != nil {
		t.Fatal(err)
	}
	items, err := a.store.Outbox(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("outbox = %+v, %v", items, err)
	}
	var q queuedMessage
	if err := json.Unmarshal([]byte(items[0].Payload), &q); err != nil {
		t.Fatal(err)
	}
	if q.Subject != "Offline" || q.Text != "Sent later" || len(q.To) != 1 {
		t.Fatalf("payload = %+v", q)
	}
	if len(items[0].AttachmentPaths) != 1 {
		t.Fatalf("attachment paths = %v", items[0].AttachmentPaths)
	}
	if data, err := os.ReadFile(items[0].AttachmentPaths[0]); err != nil || string(data) != "data" {
		t.Fatalf("attachment = %q, %v", data, err)
	}
}

func TestTransientSendErrors(t *testing.T) {
	cases := map[string]bool{
		"dial tcp: i/o timeout":             true,
		"connection reset by peer":          true,
		"no such host":                      true,
		"smtp: 535 authentication failed":   false,
		"550 mailbox unavailable":           false,
		"tls: failed to verify certificate": false,
	}
	for msg, want := range cases {
		if got := isTransientSendError(errString(msg)); got != want {
			t.Errorf("isTransientSendError(%q) = %v, want %v", msg, got, want)
		}
	}
	if isTransientSendError(nil) {
		t.Error("nil error must not be transient")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestOutboxBackoffGrows(t *testing.T) {
	prev := time.Duration(0)
	for attempt := 1; attempt <= 8; attempt++ {
		d := outboxBackoff(attempt)
		if d < prev {
			t.Fatalf("backoff went backwards at %d: %v < %v", attempt, d, prev)
		}
		prev = d
	}
	if outboxBackoff(1) != time.Minute {
		t.Fatalf("first retry = %v", outboxBackoff(1))
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"report.pdf":     "report.pdf",
		"../../evil.txt": "evil.txt",
		"a:b*c?.txt":     "a-b-c-.txt",
		"":               "attachment",
		"..":             "attachment",
	}
	for in, want := range cases {
		if got := sanitizeFilename(in); got != want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUndoSendRemovesQueuedMail(t *testing.T) {
	a := newCachedApp(t)
	out := mail.Outgoing{
		From:    mail.Address{Name: "Me", Email: "me@example.com"},
		To:      []mail.Address{{Email: "you@example.com"}},
		Subject: "undo me",
		Text:    "hello",
	}
	id, err := a.enqueueOutboxAfter(&a.accounts[0], out, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	items, err := a.store.Outbox(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("outbox = %d, err=%v", len(items), err)
	}
	if !items[0].NextAttempt.After(time.Now()) {
		t.Fatalf("NextAttempt = %v, want in the future", items[0].NextAttempt)
	}
	a.sendUndo = &sendUndo{outboxID: id, subject: out.Subject}
	a.showSendUndo = true
	a.undoPendingSend()
	items, err = a.store.Outbox(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("outbox after undo = %d, want 0", len(items))
	}
}
