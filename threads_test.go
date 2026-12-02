package main

import (
	"testing"
	"time"
)

func TestBuildConversationsByReferences(t *testing.T) {
	now := time.Now()
	msgs := []Message{
		{ID: "a@example", AccountID: "me", Folder: "inbox", Subject: "Hello", Date: now.Add(-2 * time.Hour), Unread: true},
		{ID: "b@example", AccountID: "me", Folder: "inbox", Subject: "Re: Hello", InReplyTo: "a@example", References: []string{"a@example"}, Date: now.Add(-time.Hour), Unread: true},
		{ID: "c@example", AccountID: "me", Folder: "inbox", Subject: "Other", Date: now.Add(-30 * time.Minute)},
	}
	convs := buildConversations(msgs)
	if len(convs) != 2 {
		t.Fatalf("conversations = %d, want 2: %+v", len(convs), convs)
	}
	var thread *conversation
	for i := range convs {
		if len(convs[i].Messages) == 2 {
			thread = &convs[i]
		}
	}
	if thread == nil || thread.Messages[0].ID != "b@example" {
		t.Fatalf("thread = %+v", thread)
	}
	if thread.Unread != 2 {
		t.Fatalf("unread = %d, want 2", thread.Unread)
	}
}

func TestConversationSubjectFallback(t *testing.T) {
	now := time.Now()
	msgs := []Message{
		{ID: "a@example", AccountID: "me", Folder: "inbox", Subject: "Dinner", Date: now.Add(-time.Hour)},
		{ID: "b@example", AccountID: "me", Folder: "inbox", Subject: "Re: Dinner", Date: now},
	}
	convs := buildConversations(msgs)
	if len(convs) != 1 || len(convs[0].Messages) != 2 {
		t.Fatalf("subject fallback = %+v", convs)
	}
}

func TestThreadedMessagesAndFocus(t *testing.T) {
	now := time.Now()
	a := &app{
		accounts:      demoAccounts(),
		activeAccount: "demo",
		folder:        "inbox",
		threadView:    true,
		messages: []Message{
			{ID: "a@example", AccountID: "demo", Folder: "inbox", Subject: "Hello", Date: now.Add(-time.Hour), Unread: true},
			{ID: "b@example", AccountID: "demo", Folder: "inbox", Subject: "Re: Hello", InReplyTo: "a@example", References: []string{"a@example"}, Date: now},
		},
	}
	rows := a.displayedMessages()
	if len(rows) != 1 || rows[0].ThreadCount != 2 || rows[0].ID != "b@example" {
		t.Fatalf("threaded rows = %+v", rows)
	}
	thread := a.threadMessagesFor(&rows[0])
	if len(thread) != 2 || thread[0].ID != "b@example" || thread[1].ID != "a@example" {
		t.Fatalf("thread = %+v", thread)
	}
}
