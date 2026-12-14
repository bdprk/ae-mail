package mail

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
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

func startTestIMAPServer(t *testing.T) (Account, func()) {
	t.Helper()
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

	tcpAddress := listener.Addr().(*net.TCPAddr)
	account := Account{
		Email:    "alice@example.com",
		Username: "alice",
		Auth:     "password",
		Provider: "custom",
		IMAP:     Server{Host: tcpAddress.IP.String(), Port: tcpAddress.Port, TLS: TLSNone},
	}
	return account, func() { _ = server.Close() }
}

func TestClientSearchFolderPaging(t *testing.T) {
	account, cleanup := startTestIMAPServer(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	client, err := Connect(ctx, account, "secret")
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	defer client.Close()

	if err := client.CreateFolder(ctx, "INBOX"); err != nil {
		t.Fatalf("CreateFolder() error = %v", err)
	}

	type fixture struct {
		from    string
		to      string
		subject string
		body    string
		flags   []string
	}
	msgs := []fixture{
		{
			from:    "Alice <alice@example.com>",
			to:      "Team <team@example.com>",
			subject: "Project alpha #1",
			body:    "First budget milestone.",
			flags:   []string{"seen"},
		},
		{
			from:    "Bob <bob@example.com>",
			to:      "Ops <ops@example.com>",
			subject: "Project alpha #2",
			body:    "Second budget milestone.",
			flags:   []string{"flagged"},
		},
		{
			from:    "Alice <alice@example.com>",
			to:      "Ops <ops@example.com>",
			subject: "Weekly sync",
			body:    "No project term here.",
		},
		{
			from:    "Alice <alice@example.com>",
			to:      "Team <team@example.com>",
			subject: "Project alpha #3",
			body:    "Third budget milestone.",
			flags:   []string{"seen", "flagged"},
		},
		{
			from:    "Alice <alice@example.com>",
			to:      "Team <team@example.com>",
			subject: "Project alpha #4",
			body:    "Fourth budget milestone.",
		},
		{
			from:    "Carol <carol@example.com>",
			to:      "Team <team@example.com>",
			subject: "Project alpha #5",
			body:    "Fifth budget milestone with 周报.",
			flags:   []string{"flagged"},
		},
	}

	for i, m := range msgs {
		raw := fmt.Sprintf("From: %s\r\n"+
			"To: %s\r\n"+
			"Subject: %s\r\n"+
			"Date: Tue, 01 Dec 2026 10:%02d:00 +0000\r\n"+
			"Message-ID: <search-%d@example.com>\r\n"+
			"MIME-Version: 1.0\r\n"+
			"Content-Type: text/plain; charset=utf-8\r\n"+
			"\r\n"+
			"%s\r\n", m.from, m.to, m.subject, i, i+1, m.body)
		if err := client.Append(ctx, "INBOX", []byte(raw), m.flags); err != nil {
			t.Fatalf("Append(%d) error = %v", i, err)
		}
	}

	// Empty folder validation.
	if _, _, err := client.SearchFolder(ctx, " ", SearchCriteria{Text: "alpha"}, 10, 0); err == nil {
		t.Fatal("expected error for empty folder")
	}

	// Descending pagination over 5 "alpha" matches (UIDs 6, 5, 4, 2, 1).
	page1, hasMore, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{Text: "alpha"}, 2, 0)
	if err != nil {
		t.Fatalf("page1 error = %v", err)
	}
	if !hasMore || len(page1) != 2 {
		t.Fatalf("page1 len=%d hasMore=%v, want 2, true", len(page1), hasMore)
	}
	if page1[0].Subject != "Project alpha #5" || page1[1].Subject != "Project alpha #4" {
		t.Fatalf("page1 subjects = [%q, %q], want [#5, #4]", page1[0].Subject, page1[1].Subject)
	}

	page2, hasMore, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{Text: "alpha"}, 2, 2)
	if err != nil {
		t.Fatalf("page2 error = %v", err)
	}
	if !hasMore || len(page2) != 2 {
		t.Fatalf("page2 len=%d hasMore=%v, want 2, true", len(page2), hasMore)
	}
	if page2[0].Subject != "Project alpha #3" || page2[1].Subject != "Project alpha #2" {
		t.Fatalf("page2 subjects = [%q, %q], want [#3, #2]", page2[0].Subject, page2[1].Subject)
	}

	page3, hasMore, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{Text: "alpha"}, 2, 4)
	if err != nil {
		t.Fatalf("page3 error = %v", err)
	}
	if hasMore || len(page3) != 1 || page3[0].Subject != "Project alpha #1" {
		t.Fatalf("page3 = %+v hasMore=%v, want [#1], false", page3, hasMore)
	}

	// Offset past end returns empty slice and hasMore=false without error.
	pastEnd, hasMore, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{Text: "alpha"}, 2, 10)
	if err != nil {
		t.Fatalf("pastEnd error = %v", err)
	}
	if hasMore || len(pastEnd) != 0 {
		t.Fatalf("pastEnd len=%d hasMore=%v, want 0, false", len(pastEnd), hasMore)
	}

	// Negative offset and non-positive limit normalize cleanly (offset=0, limit=30).
	allAlpha, hasMore, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{Text: "alpha"}, -1, -5)
	if err != nil {
		t.Fatalf("normalized limit/offset error = %v", err)
	}
	if hasMore || len(allAlpha) != 5 {
		t.Fatalf("normalized limit/offset len=%d hasMore=%v, want 5, false", len(allAlpha), hasMore)
	}

	// Filter by From + To + UnreadOnly + FlaggedOnly + ReadOnly.
	fromAliceUnread, hasMore, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{
		From:       "alice@example.com",
		To:         "team@example.com",
		UnreadOnly: true,
	}, 30, 0)
	if err != nil {
		t.Fatalf("from+to+unread error = %v", err)
	}
	if hasMore || len(fromAliceUnread) != 1 || fromAliceUnread[0].Subject != "Project alpha #4" {
		t.Fatalf("from+to+unread = %+v, want [#4]", fromAliceUnread)
	}

	flaggedRead, _, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{
		Subject:     "alpha",
		ReadOnly:    true,
		FlaggedOnly: true,
	}, 30, 0)
	if err != nil {
		t.Fatalf("subject+read+flagged error = %v", err)
	}
	if len(flaggedRead) != 1 || flaggedRead[0].Subject != "Project alpha #3" {
		t.Fatalf("subject+read+flagged = %+v, want [#3]", flaggedRead)
	}

	// Contradictory read/unread flags short-circuit cleanly.
	contra, hasMore, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{
		UnreadOnly: true,
		ReadOnly:   true,
	}, 30, 0)
	if err != nil || hasMore || len(contra) != 0 {
		t.Fatalf("contradictory criteria = (%+v, %v, %v), want empty", contra, hasMore, err)
	}

	// UTF-8 search matches non-ASCII body text.
	utf8Hits, _, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{Text: "周报"}, 30, 0)
	if err != nil {
		t.Fatalf("UTF-8 search error = %v", err)
	}
	if len(utf8Hits) != 1 || utf8Hits[0].Subject != "Project alpha #5" {
		t.Fatalf("UTF-8 search = %+v, want [#5]", utf8Hits)
	}
}

func TestClientSearchFolderUTF8CharsetFallback(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	var sawUTF8Reject bool
	var sawASCIIRetry bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()

		writeLine := func(line string) {
			_, _ = fmt.Fprintf(conn, "%s\r\n", line)
		}
		writeLine("* OK [CAPABILITY IMAP4rev1 AUTH=PLAIN] Mock IMAP ready")

		reader := bufio.NewReader(conn)
		for {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			// IMAP literals arrive as "{N}\r\n" followed by N bytes and a
			// CRLF. Consume them so the command can be classified by its
			// prefix; the old line scanner treated the literal as a new
			// command and answered it with a tagged OK.
			for {
				start := strings.LastIndex(line, "{")
				if start < 0 || !strings.HasSuffix(line, "}") {
					break
				}
				size, convErr := strconv.Atoi(line[start+1 : len(line)-1])
				if convErr != nil || size < 0 {
					break
				}
				writeLine("+ Ready for literal data")
				literal := make([]byte, size)
				if _, readErr := io.ReadFull(reader, literal); readErr != nil {
					return
				}
				if _, readErr := reader.ReadString('\n'); readErr != nil {
					return
				}
				line += string(literal)
			}
			parts := strings.SplitN(line, " ", 2)
			if len(parts) < 2 {
				continue
			}
			tag, rest := parts[0], parts[1]
			upper := strings.ToUpper(rest)
			switch {
			case strings.HasPrefix(upper, "CAPABILITY"):
				writeLine("* CAPABILITY IMAP4rev1 AUTH=PLAIN")
				writeLine(tag + " OK CAPABILITY completed")
			case strings.HasPrefix(upper, "LOGIN"):
				writeLine(tag + " OK LOGIN completed")
			case strings.HasPrefix(upper, "EXAMINE"), strings.HasPrefix(upper, "SELECT"):
				writeLine("* 1 EXISTS")
				writeLine("* FLAGS (\\Seen \\Flagged)")
				writeLine(tag + " OK [READ-ONLY] SELECT completed")
			case strings.HasPrefix(upper, "UID SEARCH CHARSET UTF-8"):
				sawUTF8Reject = true
				writeLine(tag + " NO [BADCHARSET (US-ASCII)] UTF-8 charset not supported")
			case strings.HasPrefix(upper, "UID SEARCH"):
				sawASCIIRetry = true
				writeLine("* SEARCH 7")
				writeLine(tag + " OK UID SEARCH completed")
			case strings.HasPrefix(upper, "UID FETCH"):
				writeLine(`* 1 FETCH (UID 7 FLAGS () INTERNALDATE "01-Dec-2026 10:00:00 +0000" RFC822.SIZE 128 ENVELOPE ("Tue, 01 Dec 2026 10:00:00 +0000" "Fallback subject" (("Alice" NIL "alice" "example.com")) NIL NIL (("Bob" NIL "bob" "example.com")) NIL NIL NIL "<fb@example.com>") BODYSTRUCTURE ("TEXT" "PLAIN" ("CHARSET" "utf-8") NIL NIL "7BIT" 12 1 NIL NIL NIL NIL) BODY[HEADER.FIELDS (REFERENCES)] {0}` + "\r\n)")
				writeLine(tag + " OK UID FETCH completed")
			case strings.HasPrefix(upper, "LOGOUT"):
				writeLine("* BYE logging out")
				writeLine(tag + " OK LOGOUT completed")
				return
			default:
				writeLine(tag + " OK completed")
			}
		}
	}()

	tcpAddr := listener.Addr().(*net.TCPAddr)
	account := Account{
		Email:    "alice@example.com",
		Username: "alice",
		Auth:     "password",
		Provider: "custom",
		IMAP:     Server{Host: tcpAddr.IP.String(), Port: tcpAddr.Port, TLS: TLSNone},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := Connect(ctx, account, "secret")
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	defer client.Close()

	// Mixed ASCII + non-ASCII query: first UID SEARCH sends CHARSET UTF-8,
	// server responds NO [BADCHARSET], client gracefully degrades to ASCII.
	hits, hasMore, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{
		Text: "hello 周报",
	}, 30, 0)
	if err != nil {
		t.Fatalf("SearchFolder() fallback error = %v", err)
	}
	if !sawUTF8Reject || !sawASCIIRetry {
		t.Fatalf("expected UTF-8 reject (%v) and ASCII retry (%v)", sawUTF8Reject, sawASCIIRetry)
	}
	if hasMore || len(hits) != 1 || hits[0].UID != 7 || hits[0].Subject != "Fallback subject" {
		t.Fatalf("fallback hits = %+v, hasMore=%v, want UID 7", hits, hasMore)
	}

	// Pure non-ASCII with no other criteria should return an error instead of SEARCH ALL.
	if _, _, err := client.SearchFolder(ctx, "INBOX", SearchCriteria{Text: "纯中文"}, 30, 0); err == nil {
		t.Fatal("expected error when no ASCII criteria remain after BADCHARSET")
	}

	_ = client.Close()
	<-done
}

func TestClientDeleteAndEmptyFolder(t *testing.T) {
	account, cleanup := startTestIMAPServer(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	client, err := Connect(ctx, account, "secret")
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	defer client.Close()

	if err := client.CreateFolder(ctx, "INBOX"); err != nil {
		t.Fatalf("CreateFolder() error = %v", err)
	}
	for _, subject := range []string{"one", "two", "three"} {
		raw := []byte("From: Alice <alice@example.com>\r\n" +
			"To: Bob <bob@example.com>\r\n" +
			"Subject: " + subject + "\r\n" +
			"Date: Tue, 01 Dec 2026 10:00:00 +0000\r\n" +
			"Message-ID: <" + subject + "@example.com>\r\n" +
			"MIME-Version: 1.0\r\n" +
			"Content-Type: text/plain; charset=utf-8\r\n" +
			"\r\n" +
			"Body of " + subject + ".\r\n")
		if err := client.Append(ctx, "INBOX", raw, nil); err != nil {
			t.Fatalf("Append(%s) error = %v", subject, err)
		}
	}
	summaries, err := client.SyncFolder(ctx, "INBOX", 10)
	if err != nil {
		t.Fatalf("SyncFolder() error = %v", err)
	}
	if len(summaries) != 3 {
		t.Fatalf("SyncFolder() returned %d messages, want 3", len(summaries))
	}

	if err := client.Delete(ctx, "INBOX", []uint32{summaries[0].UID}); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	summaries, err = client.SyncFolder(ctx, "INBOX", 10)
	if err != nil {
		t.Fatalf("SyncFolder() after Delete error = %v", err)
	}
	if len(summaries) != 2 {
		t.Fatalf("after Delete SyncFolder() returned %d messages, want 2", len(summaries))
	}

	if err := client.EmptyFolder(ctx, "INBOX"); err != nil {
		t.Fatalf("EmptyFolder() error = %v", err)
	}
	summaries, err = client.SyncFolder(ctx, "INBOX", 10)
	if err != nil {
		t.Fatalf("SyncFolder() after EmptyFolder error = %v", err)
	}
	if len(summaries) != 0 {
		t.Fatalf("after EmptyFolder SyncFolder() returned %d messages, want 0", len(summaries))
	}
}

func TestClientMoveBatchFallbackAndSetFlagBatch(t *testing.T) {
	for _, withMoveCap := range []bool{false, true} {
		name := "without_move_cap"
		if withMoveCap {
			name = "with_move_cap"
		}
		t.Run(name, func(t *testing.T) {
			memoryServer := imapmemserver.New()
			memoryServer.AddUser(imapmemserver.NewUser("alice", "secret"))
			caps := imap.CapSet{
				imap.CapIMAP4rev1: {},
				imap.CapUIDPlus:   {},
			}
			if withMoveCap {
				caps[imap.CapMove] = struct{}{}
			}
			server := imapserver.New(&imapserver.Options{
				NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
					return memoryServer.NewSession(), nil, nil
				},
				Caps:         caps,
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

			if err := client.CreateFolder(ctx, "INBOX"); err != nil {
				t.Fatalf("CreateFolder(INBOX) error = %v", err)
			}
			if err := client.CreateFolder(ctx, "Trash"); err != nil {
				t.Fatalf("CreateFolder(Trash) error = %v", err)
			}
			for i := 1; i <= 3; i++ {
				raw := fmt.Sprintf("From: Alice <alice@example.com>\r\nSubject: Batch %d\r\nMessage-ID: <batch-%d@example.com>\r\n\r\nBody %d\r\n", i, i, i)
				if err := client.Append(ctx, "INBOX", []byte(raw), nil); err != nil {
					t.Fatalf("Append(%d) error = %v", i, err)
				}
			}

			inboxMsgs, err := client.SyncFolder(ctx, "INBOX", 10)
			if err != nil || len(inboxMsgs) != 3 {
				t.Fatalf("SyncFolder(INBOX) = %d, err = %v", len(inboxMsgs), err)
			}
			uids := []uint32{inboxMsgs[0].UID, inboxMsgs[1].UID, inboxMsgs[2].UID}

			if err := client.SetFlagBatch(ctx, "INBOX", uids, "seen", true); err != nil {
				t.Fatalf("SetFlagBatch() error = %v", err)
			}
			afterFlag, err := client.SyncFolder(ctx, "INBOX", 10)
			if err != nil {
				t.Fatalf("SyncFolder after flag error = %v", err)
			}
			for _, m := range afterFlag {
				if !m.Seen {
					t.Errorf("message UID %d not marked Seen", m.UID)
				}
			}

			if err := client.MoveBatch(ctx, "INBOX", uids, "Trash"); err != nil {
				t.Fatalf("MoveBatch() error = %v", err)
			}
			inboxAfter, err := client.SyncFolder(ctx, "INBOX", 10)
			if err != nil {
				t.Fatalf("SyncFolder(INBOX) after move error = %v", err)
			}
			if len(inboxAfter) != 0 {
				t.Fatalf("INBOX has %d messages after MoveBatch, want 0", len(inboxAfter))
			}
			trashAfter, err := client.SyncFolder(ctx, "Trash", 10)
			if err != nil {
				t.Fatalf("SyncFolder(Trash) after move error = %v", err)
			}
			if len(trashAfter) != 3 {
				t.Fatalf("Trash has %d messages after MoveBatch, want 3", len(trashAfter))
			}
		})
	}
}
