package mail

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func TestClientFolderSyncFetch(t *testing.T) {
	memoryServer := imapmemserver.New()
	memoryServer.AddUser(imapmemserver.NewUser("alice", "secret"))

	server := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return memoryServer.NewSession(), nil, nil
		},
		Caps: imap.CapSet{
			imap.CapIMAP4rev1:    {},
			imap.CapListExtended: {},
			imap.CapListStatus:   {},
			imap.CapSpecialUse:   {},
		},
		InsecureAuth: true,
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() {
		_ = server.Serve(listener)
	}()
	defer server.Close()

	tcpAddress := listener.Addr().(*net.TCPAddr)
	account := Account{
		Email:    "alice@example.com",
		Username: "alice",
		Auth:     "password",
		Provider: "custom",
		IMAP:     Server{Host: tcpAddress.IP.String(), Port: tcpAddress.Port, TLS: TLSNone},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client, err := Connect(ctx, account, "secret")
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	defer client.Close()

	if err := client.CreateFolder(ctx, "INBOX"); err != nil {
		t.Fatalf("CreateFolder() error = %v", err)
	}
	raw := []byte("From: Alice <alice@example.com>\r\n" +
		"To: Bob <bob@example.com>\r\n" +
		"Subject: IMAP test\r\n" +
		"Date: Tue, 01 Dec 2026 10:00:00 +0000\r\n" +
		"Message-ID: <imap-test@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"Hello IMAP preview text.\r\n")
	if err := client.Append(ctx, "INBOX", raw, nil); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	folders, err := client.ListFolders(ctx)
	if err != nil {
		t.Fatalf("ListFolders() error = %v", err)
	}
	var inbox *Folder
	for i := range folders {
		if folders[i].Name == "INBOX" {
			inbox = &folders[i]
		}
	}
	if inbox == nil {
		t.Fatalf("ListFolders() did not include INBOX: %+v", folders)
	}
	if inbox.SpecialUse != SpecialUseInbox {
		t.Errorf("INBOX SpecialUse = %q", inbox.SpecialUse)
	}
	if inbox.Total != 1 {
		t.Errorf("INBOX Total = %d, want 1", inbox.Total)
	}

	summaries, err := client.SyncFolder(ctx, "INBOX", 10)
	if err != nil {
		t.Fatalf("SyncFolder() error = %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("SyncFolder() returned %d messages, want 1", len(summaries))
	}
	if summaries[0].Subject != "IMAP test" {
		t.Errorf("Subject = %q", summaries[0].Subject)
	}
	if !strings.Contains(summaries[0].Preview, "Hello IMAP preview text") {
		t.Errorf("Preview = %q", summaries[0].Preview)
	}
	if summaries[0].Seen {
		t.Error("Seen = true before FetchMessage")
	}

	message, err := client.FetchMessage(ctx, "INBOX", summaries[0].UID, true)
	if err != nil {
		t.Fatalf("FetchMessage() error = %v", err)
	}
	if !strings.Contains(message.Text, "Hello IMAP preview text") {
		t.Errorf("Text = %q", message.Text)
	}
	if !message.Seen {
		t.Error("Seen = false after markSeen fetch")
	}

	if err := client.SetFlag(ctx, "INBOX", summaries[0].UID, "flagged", true); err != nil {
		t.Fatalf("SetFlag() error = %v", err)
	}
	flaggedMessage, err := client.FetchMessage(ctx, "INBOX", summaries[0].UID, false)
	if err != nil {
		t.Fatalf("FetchMessage() after flag error = %v", err)
	}
	if !flaggedMessage.Flagged {
		t.Error("Flagged = false after SetFlag")
	}
}
