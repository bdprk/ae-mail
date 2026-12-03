package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func trashTestApp() *app {
	a := newTestListApp()
	a.threadView = false
	a.folder = "trash"
	now := time.Now()
	a.messages = []Message{
		{ID: "t1", AccountID: "demo", Folder: "trash", UID: 1, FromName: "Ada", FromEmail: "ada@example.com", Subject: "first trashed", Date: now.Add(-time.Hour)},
		{ID: "t2", AccountID: "demo", Folder: "trash", UID: 2, FromName: "Bo", FromEmail: "bo@example.com", Subject: "second trashed", Date: now},
	}
	a.selected = 0
	return a
}

func TestDeletingInTrashIsPermanent(t *testing.T) {
	a := trashTestApp()
	msg := a.messages[0]
	// Deleting in the trash has nowhere to move the message to: it goes.
	a.moveMessage(&msg, "trash")
	if len(a.messages) != 1 || a.messages[0].ID != "t2" {
		t.Fatalf("messages = %+v", a.messages)
	}
	if a.status != "已永久删除" {
		t.Fatalf("status = %q", a.status)
	}
}

func TestEmptyTrashClearsTheFolder(t *testing.T) {
	a := trashTestApp()
	a.emptyTrash()
	if len(a.messages) != 0 {
		t.Fatalf("messages = %+v", a.messages)
	}
	if a.status != "已清空废纸篓" {
		t.Fatalf("status = %q", a.status)
	}
}

func TestBulkDeleteInTrash(t *testing.T) {
	a := trashTestApp()
	a.selectedIDs.Add("t1")
	a.selectedIDs.Add("t2")
	a.bulkMove("trash")
	if len(a.messages) != 0 {
		t.Fatalf("messages = %+v", a.messages)
	}
	if a.selectedIDs.Len() != 0 {
		t.Fatal("the bulk choice was not cleared")
	}
}

func TestTrashFolderOffersSelectAllAndEmpty(t *testing.T) {
	a := trashTestApp()
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)

	if !tt.HasText("清空废纸篓") {
		t.Fatal("the trash has no empty-trash action")
	}
	if err := tt.Click("全选"); err != nil {
		t.Fatalf("Click(全选): %v", err)
	}
	tt.Frame()
	if a.selectedIDs.Len() != 2 {
		t.Fatalf("全选 chose %d messages", a.selectedIDs.Len())
	}
	if !tt.HasText("已选 2 封") {
		t.Fatal("no bulk bar after 全选")
	}

	if err := tt.Click("清空废纸篓"); err != nil {
		t.Fatalf("Click(清空废纸篓): %v", err)
	}
	if err := tt.ChooseMenuItem("清空废纸篓（不可恢复）"); err != nil {
		t.Fatalf("ChooseMenuItem: %v", err)
	}
	tt.Frame()
	if len(a.messages) != 0 {
		t.Fatalf("messages = %+v", a.messages)
	}
}
