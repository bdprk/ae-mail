package main

import (
	"testing"

	"ae-mail/internal/mail"
)

func TestFromMailFolderNormalizesWellKnownNames(t *testing.T) {
	cases := []struct {
		remote string
		id     string
		name   string
	}{
		{"INBOX", "inbox", "收件箱"},
		{"Sent Mail", "sent", "已发送"},
		{"Sent Items", "sent", "已发送"},
		{"Drafts", "drafts", "草稿"},
		{"Deleted Items", "trash", "废纸篓"},
		{"Junk E-mail", "junk", "垃圾邮件"},
		{"Archives", "archive", "归档"},
		{"Receipts", "Receipts", "Receipts"},
	}
	for _, tc := range cases {
		got := fromMailFolder(mail.Folder{Name: tc.remote})
		if got.ID != tc.id || got.Name != tc.name {
			t.Errorf("fromMailFolder(%q) = %q/%q, want %q/%q", tc.remote, got.ID, got.Name, tc.id, tc.name)
		}
		if got.RemoteName != tc.remote {
			t.Errorf("fromMailFolder(%q) kept remote %q", tc.remote, got.RemoteName)
		}
	}
}

func TestStandardFoldersAreDedupedAndOrdered(t *testing.T) {
	in := []Folder{
		{ID: "inbox", Name: "收件箱"},
		{ID: "sent", Name: "已发送", RemoteName: "Sent Mail"},
		{ID: "work", Name: "Work"},
		{ID: "sent", Name: "重复的已发送"},
	}
	out := withStandardFolders(in)
	seen := map[string]bool{}
	lastRank := -1
	for _, f := range out {
		if seen[f.ID] {
			t.Fatalf("duplicate folder %q in %v", f.ID, out)
		}
		seen[f.ID] = true
		if rank := folderRank(f.ID); rank < lastRank {
			t.Fatalf("folders out of order at %q: %v", f.ID, out)
		} else {
			lastRank = rank
		}
	}
	for _, want := range []string{"inbox", "drafts", "sent", "archive", "junk", "trash", "starred"} {
		if !seen[want] {
			t.Errorf("missing standard folder %q: %v", want, out)
		}
	}
	if !seen["work"] {
		t.Errorf("custom folder dropped: %v", out)
	}
}
