package mail

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func TestSyncFolderIncremental(t *testing.T) {
	memoryServer := imapmemserver.New()
	memoryServer.AddUser(imapmemserver.NewUser("alice", "secret"))
	server := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return memoryServer.NewSession(), nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}},
		InsecureAuth: true,
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = server.Serve(listener) }()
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

	_ = client.CreateFolder(ctx, "INBOX")
	for i := 1; i <= 2; i++ {
		raw := fmt.Sprintf("From: Alice <alice@example.com>\r\nSubject: Msg %d\r\nMessage-ID: <inc-%d@example.com>\r\n\r\nBody %d\r\n", i, i, i)
		if err := client.Append(ctx, "INBOX", []byte(raw), nil); err != nil {
			t.Fatalf("Append(%d) error = %v", i, err)
		}
	}

	first, err := client.SyncFolderIncremental(ctx, "INBOX", FolderSyncState{}, 50)
	if err != nil {
		t.Fatalf("first SyncFolderIncremental error = %v", err)
	}
	if !first.Reset || len(first.Added) != 2 {
		t.Fatalf("first sync Reset=%v Added=%d, want true, 2", first.Reset, len(first.Added))
	}

	knownUIDs := []uint32{first.Added[0].UID, first.Added[1].UID}
	if err := client.SetFlag(ctx, "INBOX", knownUIDs[0], "seen", true); err != nil {
		t.Fatalf("SetFlag error = %v", err)
	}
	if err := client.Delete(ctx, "INBOX", []uint32{knownUIDs[1]}); err != nil {
		t.Fatalf("Delete error = %v", err)
	}
	raw3 := "From: Alice <alice@example.com>\r\nSubject: Msg 3\r\nMessage-ID: <inc-3@example.com>\r\n\r\nBody 3\r\n"
	if err := client.Append(ctx, "INBOX", []byte(raw3), nil); err != nil {
		t.Fatalf("Append(3) error = %v", err)
	}

	second, err := client.SyncFolderIncremental(ctx, "INBOX", FolderSyncState{
		UIDValidity: first.UIDValidity,
		MaxUID:      first.MaxUID,
		KnownUIDs:   knownUIDs,
	}, 50)
	if err != nil {
		t.Fatalf("second SyncFolderIncremental error = %v", err)
	}
	if second.Reset {
		t.Fatalf("second sync Reset = true, want false")
	}
	if len(second.Added) != 1 || second.Added[0].Subject != "Msg 3" {
		t.Fatalf("second sync Added = %+v, want 1 message 'Msg 3'", second.Added)
	}
	if len(second.RemovedUIDs) != 1 || second.RemovedUIDs[0] != knownUIDs[1] {
		t.Fatalf("second sync RemovedUIDs = %v, want [%d]", second.RemovedUIDs, knownUIDs[1])
	}
	flags, ok := second.FlagUpdates[knownUIDs[0]]
	if !ok || !flags.Seen {
		t.Fatalf("second sync FlagUpdates[%d] = %+v (ok=%v), want Seen=true", knownUIDs[0], flags, ok)
	}
}
