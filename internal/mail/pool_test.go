package mail

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func TestPoolReusesConnections(t *testing.T) {
	memoryServer := imapmemserver.New()
	memoryServer.AddUser(imapmemserver.NewUser("alice", "secret"))

	var sessions atomic.Int32
	server := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			sessions.Add(1)
			return memoryServer.NewSession(), nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}},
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
		ID:       "acc-1",
		Email:    "alice@example.com",
		Username: "alice",
		Auth:     "password",
		Provider: "custom",
		IMAP:     Server{Host: tcpAddress.IP.String(), Port: tcpAddress.Port, TLS: TLSNone},
	}

	pool := NewPool(2)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	for i := 0; i < 4; i++ {
		if err := pool.Do(ctx, account, "secret", func(c *Client) error {
			_, err := c.ListFolders(ctx)
			return err
		}); err != nil {
			t.Fatalf("pool.Do #%d error = %v", i, err)
		}
	}

	if got := sessions.Load(); got != 1 {
		t.Fatalf("server saw %d sessions for 4 sequential operations, want 1", got)
	}
	if got := pool.IdleCount("acc-1"); got != 1 {
		t.Fatalf("IdleCount = %d, want 1", got)
	}
}
