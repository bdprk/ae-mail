//go:build integration

// Live IMAP/SMTP checks against a disposable Ethereal mailbox. They only run
// when AE_TEST_EMAIL and AE_TEST_PASSWORD are set:
//
//	$env:AE_TEST_EMAIL='...'; $env:AE_TEST_PASSWORD='...'
//	go test -tags integration ./internal/mail -run TestLive -v
package mail

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func liveAccount(t *testing.T) (Account, string) {
	t.Helper()
	email := os.Getenv("AE_TEST_EMAIL")
	secret := os.Getenv("AE_TEST_PASSWORD")
	if email == "" || secret == "" {
		t.Skip("AE_TEST_EMAIL / AE_TEST_PASSWORD not set")
	}
	acc := Account{
		ID:       email,
		Name:     "AE Mail 联调",
		Email:    email,
		Username: email,
		Auth:     "password",
		Provider: "ethereal",
		IMAP:     Server{Host: "imap.ethereal.email", Port: 993, TLS: TLSSSL},
		SMTP:     Server{Host: "smtp.ethereal.email", Port: 587, TLS: TLSStartTLS},
	}
	return acc, secret
}

func TestLiveConnectAndFolders(t *testing.T) {
	acc, secret := liveAccount(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c, err := Connect(ctx, acc, secret)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()
	folders, err := c.ListFolders(ctx)
	if err != nil {
		t.Fatalf("folders: %v", err)
	}
	if len(folders) == 0 {
		t.Fatal("no folders")
	}
	seenInbox := false
	for _, f := range folders {
		t.Logf("folder %q special=%q unread=%d total=%d", f.Name, f.SpecialUse, f.Unread, f.Total)
		if strings.EqualFold(f.Name, "INBOX") {
			seenInbox = true
		}
	}
	if !seenInbox {
		t.Error("INBOX missing")
	}
}

func TestLiveSendAndReceive(t *testing.T) {
	acc, secret := liveAccount(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	subject := "AE Mail 联调 " + time.Now().Format("15:04:05")
	out := Outgoing{
		From:    Address{Name: "AE Mail", Email: acc.Email},
		To:      []Address{{Name: "AE Mail", Email: acc.Email}},
		Subject: subject,
		Text:    "这是一封由 AE Mail 集成测试发出的邮件。\n\n用于验证 SMTP 发送与 IMAP 收取。\n",
	}
	if err := Send(ctx, acc, secret, out); err != nil {
		t.Fatalf("send: %v", err)
	}

	c, err := Connect(ctx, acc, secret)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	var found *MessageSummary
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		msgs, err := c.SyncFolder(ctx, "INBOX", 20)
		if err != nil {
			t.Fatalf("sync: %v", err)
		}
		for i := range msgs {
			if msgs[i].Subject == subject {
				found = &msgs[i]
				break
			}
		}
		if found != nil {
			break
		}
		time.Sleep(3 * time.Second)
	}
	if found == nil {
		t.Fatalf("sent message %q not found in INBOX", subject)
	}
	full, err := c.FetchMessage(ctx, "INBOX", found.UID, false)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !strings.Contains(full.Text, "集成测试") {
		t.Errorf("body = %q", full.Text)
	}
	t.Logf("received %q from %s body=%q", full.Subject, full.From.Email, full.Text)

	if err := c.SetFlag(ctx, "INBOX", found.UID, `\Seen`, true); err != nil {
		t.Errorf("set seen: %v", err)
	}
}

func TestLiveArchiveMove(t *testing.T) {
	acc, secret := liveAccount(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := Connect(ctx, acc, secret)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	folders, err := c.ListFolders(ctx)
	if err != nil {
		t.Fatalf("folders: %v", err)
	}
	hasArchive := false
	for _, f := range folders {
		if strings.EqualFold(f.Name, "Archive") {
			hasArchive = true
		}
	}
	if !hasArchive {
		if err := c.CreateFolder(ctx, "Archive"); err != nil {
			t.Fatalf("create Archive: %v", err)
		}
	}
	msgs, err := c.SyncFolder(ctx, "INBOX", 5)
	if err != nil || len(msgs) == 0 {
		t.Fatalf("sync inbox: %v (%d)", err, len(msgs))
	}
	uid := msgs[0].UID
	if err := c.Move(ctx, "INBOX", uid, "Archive"); err != nil {
		t.Fatalf("move: %v", err)
	}
	arch, err := c.SyncFolder(ctx, "Archive", 10)
	if err != nil {
		t.Fatalf("sync archive: %v", err)
	}
	found := false
	for _, m := range arch {
		if m.UID == uid {
			found = true
		}
	}
	if !found {
		t.Errorf("message %d not in Archive (%d messages)", uid, len(arch))
	}
	if err := c.Move(ctx, "Archive", uid, "INBOX"); err != nil {
		t.Errorf("move back: %v", err)
	}
	t.Logf("archive move ok, archive now has %d messages", len(arch))
}
