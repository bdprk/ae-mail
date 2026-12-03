package store

import (
	"context"
	"testing"
	"time"

	"ae-mail/internal/mail"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenMemory(context.Background())
	if err != nil {
		t.Skipf("sqlite plugin is not available here: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func testSummary(uid uint32, subject, preview string, date time.Time) mail.MessageSummary {
	return mail.MessageSummary{
		UID:       uid,
		MessageID: "<" + subject + "@example.com>",
		From:      mail.Address{Name: "林小满", Email: "lin@example.com"},
		To:        []mail.Address{{Name: "You", Email: "you@example.com"}},
		Subject:   subject,
		Preview:   preview,
		Date:      date,
		Size:      2048,
	}
}

func TestStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	folders := []Folder{
		{ID: "inbox", Name: "收件箱", Icon: "inbox", Remote: "INBOX", Special: "inbox", Unread: 2, Total: 2},
		{ID: "sent", Name: "已发送", Icon: "send", Remote: "Sent", Special: "sent"},
	}
	if err := s.SaveFolders(ctx, "you@example.com", folders); err != nil {
		t.Fatalf("SaveFolders: %v", err)
	}
	gotFolders, err := s.Folders(ctx, "you@example.com")
	if err != nil {
		t.Fatalf("Folders: %v", err)
	}
	if len(gotFolders) != 2 || gotFolders[0].ID != "inbox" || gotFolders[0].Unread != 2 {
		t.Fatalf("Folders = %+v", gotFolders)
	}

	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	first := testSummary(11, "周末的展览邀请", "这周六下午有空吗？美术馆有一个摄影展。", base)
	second := testSummary(12, "Deployment ready for ae-mail", "Your production deployment is live.", base.Add(time.Hour))
	if err := s.SaveSummaries(ctx, "you@example.com", "inbox", []mail.MessageSummary{first, second}); err != nil {
		t.Fatalf("SaveSummaries: %v", err)
	}

	messages, err := s.Messages(ctx, "you@example.com", "inbox", 50)
	if err != nil {
		t.Fatalf("Messages: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("Messages = %d rows, want 2", len(messages))
	}
	if messages[0].Subject != second.Subject {
		t.Errorf("newest first: got %q", messages[0].Subject)
	}
	if messages[0].HasBody {
		t.Error("a header-only message reports a body")
	}
	if messages[1].References != nil {
		t.Errorf("References = %v, want nil", messages[1].References)
	}

	if err := s.SaveBody(ctx, "you@example.com", "inbox", 11, "这周六下午有空吗？美术馆有一个摄影展，想约你一起去。", "<p>html</p>"); err != nil {
		t.Fatalf("SaveBody: %v", err)
	}
	text, html, ok, err := s.Body(ctx, "you@example.com", "inbox", 11)
	if err != nil || !ok {
		t.Fatalf("Body: ok=%v err=%v", ok, err)
	}
	if text == "" || html != "<p>html</p>" {
		t.Errorf("Body = %q / %q", text, html)
	}
	messages, _ = s.Messages(ctx, "you@example.com", "inbox", 50)
	for _, m := range messages {
		if m.UID == 11 && (!m.Seen || !m.HasBody) {
			t.Errorf("saved body did not mark the message seen: %+v", m)
		}
	}

	// Re-saving headers must keep the body that was fetched.
	if err := s.SaveSummaries(ctx, "you@example.com", "inbox", []mail.MessageSummary{first}); err != nil {
		t.Fatalf("SaveSummaries again: %v", err)
	}
	if _, _, ok, _ := s.Body(ctx, "you@example.com", "inbox", 11); !ok {
		t.Error("re-saving headers dropped the cached body")
	}
	// A header refresh carries the server's flags; the next fetch would report
	// this one read as well.
	if err := s.SetSeen(ctx, "you@example.com", "inbox", 11, true); err != nil {
		t.Fatalf("SetSeen: %v", err)
	}

	if s.FTS() {
		hits, err := s.Search(ctx, "you@example.com", "摄影展", 10)
		if err != nil {
			t.Fatalf("Search FTS: %v", err)
		}
		if len(hits) != 1 || hits[0].UID != 11 {
			t.Errorf("FTS search for 摄影展 = %+v", hits)
		}
		hits, err = s.Search(ctx, "you@example.com", "deployment", 10)
		if err != nil || len(hits) != 1 || hits[0].UID != 12 {
			t.Errorf("FTS search for deployment = %+v, %v", hits, err)
		}
	}
	// Two-character Chinese queries take the LIKE path on purpose.
	hits, err := s.Search(ctx, "", "展览", 10)
	if err != nil {
		t.Fatalf("Search LIKE: %v", err)
	}
	if len(hits) != 1 || hits[0].UID != 11 {
		t.Errorf("LIKE search for 展览 = %+v", hits)
	}

	if err := s.SetSeen(ctx, "you@example.com", "inbox", 12, true); err != nil {
		t.Fatalf("SetSeen: %v", err)
	}
	if err := s.SetFlagged(ctx, "you@example.com", "inbox", 12, true); err != nil {
		t.Fatalf("SetFlagged: %v", err)
	}
	starred, err := s.Messages(ctx, "you@example.com", "starred", 10)
	if err != nil || len(starred) != 1 || starred[0].UID != 12 {
		t.Fatalf("starred = %+v, %v", starred, err)
	}
	unread, err := s.CountUnread(ctx, "you@example.com")
	if err != nil || unread != 0 {
		t.Errorf("CountUnread = %d, %v, want 0", unread, err)
	}

	if err := s.MoveMessage(ctx, "you@example.com", "inbox", 12, "archive"); err != nil {
		t.Fatalf("MoveMessage: %v", err)
	}
	if left, _ := s.Messages(ctx, "you@example.com", "inbox", 10); len(left) != 1 {
		t.Errorf("inbox after move = %d rows", len(left))
	}
	if archived, _ := s.Messages(ctx, "you@example.com", "archive", 10); len(archived) != 1 {
		t.Errorf("archive after move = %d rows", len(archived))
	}
	if err := s.DeleteMessage(ctx, "you@example.com", "archive", 12); err != nil {
		t.Fatalf("DeleteMessage: %v", err)
	}
	if archived, _ := s.Messages(ctx, "you@example.com", "archive", 10); len(archived) != 0 {
		t.Errorf("archive after delete = %d rows", len(archived))
	}
}

func TestStoreDraftsAndOutbox(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	d := Draft{
		ID:              "draft-1",
		AccountID:       "you@example.com",
		To:              "林小满 <lin@example.com>",
		Cc:              "a@example.com, b@example.com",
		Subject:         "周末的展览",
		Body:            "周六下午三点见？",
		InReplyTo:       []string{"<m1@example.com>"},
		References:      []string{"<m0@example.com>", "<m1@example.com>"},
		AttachmentPaths: []string{`C:\Users\trevv\Desktop\a.png`},
		UpdatedAt:       time.Now(),
	}
	if err := s.SaveDraft(ctx, d); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	got, ok, err := s.Draft(ctx, "draft-1")
	if err != nil || !ok {
		t.Fatalf("Draft: ok=%v err=%v", ok, err)
	}
	if got.Subject != d.Subject || got.To != d.To || len(got.References) != 2 || len(got.AttachmentPaths) != 1 {
		t.Errorf("Draft = %+v", got)
	}
	if list, _ := s.Drafts(ctx, ""); len(list) != 1 {
		t.Errorf("Drafts = %d rows", len(list))
	}
	if err := s.DeleteDraft(ctx, "draft-1"); err != nil {
		t.Fatalf("DeleteDraft: %v", err)
	}
	if _, ok, _ := s.Draft(ctx, "draft-1"); ok {
		t.Error("draft still exists after delete")
	}

	item := OutboxItem{
		ID:              "out-1",
		AccountID:       "you@example.com",
		Payload:         `{"subject":"hi"}`,
		AttachmentPaths: []string{`C:\tmp\a.png`},
		CreatedAt:       time.Now(),
	}
	if err := s.Enqueue(ctx, item); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	outbox, err := s.Outbox(ctx)
	if err != nil || len(outbox) != 1 || outbox[0].Payload != item.Payload {
		t.Fatalf("Outbox = %+v, %v", outbox, err)
	}
	if err := s.MarkOutboxAttempt(ctx, "out-1", 1, "network down", time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("MarkOutboxAttempt: %v", err)
	}
	outbox, _ = s.Outbox(ctx)
	if outbox[0].Attempts != 1 || outbox[0].LastError != "network down" {
		t.Errorf("outbox item = %+v", outbox[0])
	}
	if _, err := s.OutboxDir("out-1"); err != nil {
		t.Errorf("OutboxDir: %v", err)
	}
	if _, err := s.OutboxDir("../escape"); err == nil {
		t.Error("OutboxDir accepted an unsafe ID")
	}
	if err := s.RemoveOutbox(ctx, "out-1"); err != nil {
		t.Fatalf("RemoveOutbox: %v", err)
	}
	if outbox, _ := s.Outbox(ctx); len(outbox) != 0 {
		t.Errorf("outbox after remove = %d rows", len(outbox))
	}
}

func TestDeleteAccountClearsOnlyThatMailbox(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	if err := s.SaveSummaries(ctx, "a@example.com", "inbox", []mail.MessageSummary{testSummary(1, "A", "a", base)}); err != nil {
		t.Fatalf("SaveSummaries a: %v", err)
	}
	if err := s.SaveSummaries(ctx, "b@example.com", "inbox", []mail.MessageSummary{testSummary(2, "B", "b", base)}); err != nil {
		t.Fatalf("SaveSummaries b: %v", err)
	}
	if err := s.SaveDraft(ctx, Draft{ID: "d1", AccountID: "a@example.com", Subject: "draft", UpdatedAt: base}); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if err := s.Enqueue(ctx, OutboxItem{ID: "o1", AccountID: "a@example.com", Payload: "{}", CreatedAt: base}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if err := s.SnoozeMessage(ctx, SnoozeItem{
		AccountID: "a@example.com",
		Folder:    "inbox",
		UID:       1,
		MessageID: "<a1@example.com>",
		WakeAt:    base.Add(2 * time.Hour),
		CreatedAt: base,
	}); err != nil {
		t.Fatalf("SnoozeMessage a: %v", err)
	}
	if err := s.SnoozeMessage(ctx, SnoozeItem{
		AccountID: "b@example.com",
		Folder:    "inbox",
		UID:       2,
		MessageID: "<b2@example.com>",
		WakeAt:    base.Add(2 * time.Hour),
		CreatedAt: base,
	}); err != nil {
		t.Fatalf("SnoozeMessage b: %v", err)
	}
	if err := s.DeleteAccount(ctx, "a@example.com"); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	gone, _ := s.Messages(ctx, "a@example.com", "inbox", 10)
	if len(gone) != 0 {
		t.Errorf("messages for removed account = %d", len(gone))
	}
	kept, _ := s.Messages(ctx, "b@example.com", "inbox", 10)
	if len(kept) != 1 {
		t.Errorf("messages for kept account = %d, want 1", len(kept))
	}
	drafts, _ := s.Drafts(ctx, "a@example.com")
	if len(drafts) != 0 {
		t.Errorf("drafts for removed account = %d", len(drafts))
	}
	outbox, _ := s.Outbox(ctx)
	if len(outbox) != 0 {
		t.Errorf("outbox for removed account = %d", len(outbox))
	}
	snoozedA, _ := s.ListSnoozed(ctx, "a@example.com")
	if len(snoozedA) != 0 {
		t.Errorf("snoozed for removed account = %d, want 0", len(snoozedA))
	}
	snoozedB, _ := s.ListSnoozed(ctx, "b@example.com")
	if len(snoozedB) != 1 {
		t.Errorf("snoozed for kept account = %d, want 1", len(snoozedB))
	}
}

func TestStoreSnoozeCRUDAndDue(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	base := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	early := SnoozeItem{
		AccountID: "a@example.com",
		Folder:    "inbox",
		UID:       101,
		MessageID: "<m101@example.com>",
		WakeAt:    base.Add(30 * time.Minute),
		CreatedAt: base,
	}
	later := SnoozeItem{
		AccountID: "a@example.com",
		Folder:    "inbox",
		UID:       102,
		MessageID: "<m102@example.com>",
		WakeAt:    base.Add(3 * time.Hour),
		CreatedAt: base,
	}
	otherAcc := SnoozeItem{
		AccountID: "b@example.com",
		Folder:    "work",
		UID:       201,
		MessageID: "<m201@example.com>",
		WakeAt:    base.Add(time.Hour),
		CreatedAt: base,
	}
	for _, item := range []SnoozeItem{later, otherAcc, early} {
		if err := s.SnoozeMessage(ctx, item); err != nil {
			t.Fatalf("SnoozeMessage(%d): %v", item.UID, err)
		}
	}

	// Re-snoozing the same (account, folder, uid) updates wake_at without duplicating rows.
	updatedEarly := early
	updatedEarly.WakeAt = base.Add(45 * time.Minute)
	if err := s.SnoozeMessage(ctx, updatedEarly); err != nil {
		t.Fatalf("SnoozeMessage upsert: %v", err)
	}

	all, err := s.ListSnoozed(ctx, "")
	if err != nil {
		t.Fatalf("ListSnoozed all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("ListSnoozed all = %d rows, want 3", len(all))
	}
	if all[0].UID != 101 || all[1].UID != 201 || all[2].UID != 102 {
		t.Fatalf("ListSnoozed ordering = %+v", all)
	}
	if !all[0].WakeAt.Equal(updatedEarly.WakeAt) {
		t.Fatalf("upserted WakeAt = %v, want %v", all[0].WakeAt, updatedEarly.WakeAt)
	}

	acctA, err := s.ListSnoozed(ctx, "a@example.com")
	if err != nil || len(acctA) != 2 {
		t.Fatalf("ListSnoozed account = %+v, err=%v", acctA, err)
	}

	// Before any item is due.
	due, err := s.DueSnoozed(ctx, base.Add(44*time.Minute))
	if err != nil || len(due) != 0 {
		t.Fatalf("DueSnoozed before wake = %+v, err=%v", due, err)
	}

	// Exactly at first wake_at (45m) and past second (1h).
	due, err = s.DueSnoozed(ctx, base.Add(time.Hour))
	if err != nil || len(due) != 2 {
		t.Fatalf("DueSnoozed at +1h = %+v, err=%v", due, err)
	}
	if due[0].UID != 101 || due[1].UID != 201 {
		t.Fatalf("DueSnoozed items = %+v", due)
	}

	if err := s.UnsnoozeMessage(ctx, "a@example.com", "inbox", 101); err != nil {
		t.Fatalf("UnsnoozeMessage: %v", err)
	}
	remaining, err := s.ListSnoozed(ctx, "a@example.com")
	if err != nil || len(remaining) != 1 || remaining[0].UID != 102 {
		t.Fatalf("remaining after unsnooze = %+v, err=%v", remaining, err)
	}

	if err := s.SnoozeMessage(ctx, SnoozeItem{Folder: "inbox", UID: 1}); err == nil {
		t.Fatal("expected error for empty AccountID")
	}
}

func TestEmptyFolderClearsOnlyThatFolder(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	account := "you@example.com"
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	if err := s.SaveSummaries(ctx, account, "trash", []mail.MessageSummary{
		testSummary(1, "trashed one", "preview", base),
		testSummary(2, "trashed two", "preview", base),
	}); err != nil {
		t.Fatalf("SaveSummaries trash: %v", err)
	}
	if err := s.SaveSummaries(ctx, account, "inbox", []mail.MessageSummary{
		testSummary(3, "kept", "preview", base),
	}); err != nil {
		t.Fatalf("SaveSummaries inbox: %v", err)
	}
	if err := s.EmptyFolder(ctx, account, "trash"); err != nil {
		t.Fatalf("EmptyFolder: %v", err)
	}
	trash, err := s.Messages(ctx, account, "trash", 50)
	if err != nil {
		t.Fatalf("Messages trash: %v", err)
	}
	if len(trash) != 0 {
		t.Fatalf("trash has %d messages after EmptyFolder", len(trash))
	}
	inbox, err := s.Messages(ctx, account, "inbox", 50)
	if err != nil {
		t.Fatalf("Messages inbox: %v", err)
	}
	if len(inbox) != 1 {
		t.Fatalf("inbox has %d messages after emptying trash, want 1", len(inbox))
	}
}
