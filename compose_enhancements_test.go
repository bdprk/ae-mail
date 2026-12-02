package main

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo/ui"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func TestComposeAttachmentTotalBytesAndSummary(t *testing.T) {
	if got := composeAttachmentTotalBytes(nil); got != 0 {
		t.Fatalf("total(nil) = %d, want 0", got)
	}
	if got := composeAttachmentSummary(nil); got != "0 个附件" {
		t.Fatalf("summary(nil) = %q, want %q", got, "0 个附件")
	}

	atts := []mail.Attachment{
		{Filename: "a.bin", Size: 1024 * 1024, Data: make([]byte, 1024*1024)},
		{Filename: "b.bin", Data: make([]byte, 512*1024)}, // Size 0 falls back to len(Data)
	}
	wantBytes := 1536 * 1024
	if got := composeAttachmentTotalBytes(atts); got != wantBytes {
		t.Fatalf("total = %d, want %d", got, wantBytes)
	}
	if got := composeAttachmentSummary(atts); got != "2 个附件 · 1.5 MB" {
		t.Fatalf("summary = %q, want %q", got, "2 个附件 · 1.5 MB")
	}
}

func TestComposeAttachmentOverLimitWarningInView(t *testing.T) {
	a := &app{
		accounts:      demoAccounts(),
		activeAccount: "demo",
		folders:       defaultFolders(),
	}
	a.compose = &composeState{
		account: &a.accounts[0],
		mode:    "new",
		attachments: []mail.Attachment{
			{Filename: "big1.zip", Size: 15 * 1024 * 1024},
			{Filename: "big2.zip", Size: 11 * 1024 * 1024},
		},
	}

	tt := ui.NewTester(a.composeView, 780, 680)
	if !tt.HasText("2 个附件 · 26.0 MB") {
		t.Fatalf("expected attachment summary in compose view, texts=%v", tt.Texts())
	}
	if !tt.HasText("附件总大小已超过 25 MB，部分邮箱服务商可能会拒收") {
		t.Fatalf("expected >25MB warning in compose view, texts=%v", tt.Texts())
	}

	// Exactly 25 MB must not show the over-limit warning.
	a.compose.attachments = []mail.Attachment{
		{Filename: "exact.zip", Size: maxTotalAttachmentBytes},
	}
	tt = ui.NewTester(a.composeView, 780, 680)
	if tt.HasText("附件总大小已超过 25 MB，部分邮箱服务商可能会拒收") {
		t.Fatalf("unexpected over-limit warning at exact 25 MB")
	}
}

func TestApplySignatureRFC3676(t *testing.T) {
	sig := "Alice\r\nEngineering"

	// Empty / whitespace signature leaves body untouched.
	for _, mode := range []string{"new", "reply", "forward"} {
		body := "Original\n\n> quoted"
		if got := applySignature(body, "", mode); got != body {
			t.Fatalf("empty sig mode=%s got=%q, want=%q", mode, got, body)
		}
		if got := applySignature(body, "   \r\n  ", mode); got != body {
			t.Fatalf("whitespace sig mode=%s got=%q, want=%q", mode, got, body)
		}
	}

	// New compose with empty body.
	if got := applySignature("", sig, "new"); got != "\n\n-- \nAlice\nEngineering" {
		t.Fatalf("new empty body = %q", got)
	}
	// New compose with existing text.
	if got := applySignature("Hello team\n", sig, "new"); got != "Hello team\n\n-- \nAlice\nEngineering" {
		t.Fatalf("new with body = %q", got)
	}

	// Reply places signature below input area and above quoted original.
	replyBase := "\n\n2026-12-01 10:00，Bob 写道：\n> Hi Alice"
	wantReply := "\n\n-- \nAlice\nEngineering\n\n2026-12-01 10:00，Bob 写道：\n> Hi Alice"
	if got := applySignature(replyBase, sig, "reply"); got != wantReply {
		t.Fatalf("reply = %q, want %q", got, wantReply)
	}

	// Reply with pre-filled draft text before quote.
	if got := applySignature("Got it!\n\n> Hi Alice", sig, "reply"); got != "Got it!\n\n-- \nAlice\nEngineering\n\n> Hi Alice" {
		t.Fatalf("reply with text = %q", got)
	}

	// Forward places signature below input area and above forwarded header.
	fwdBase := "\n\n---------- 转发邮件 ----------\n发件人：Bob <bob@example.com>\n\nHello"
	wantFwd := "\n\n-- \nAlice\nEngineering\n\n---------- 转发邮件 ----------\n发件人：Bob <bob@example.com>\n\nHello"
	if got := applySignature(fwdBase, sig, "forward"); got != wantFwd {
		t.Fatalf("forward = %q, want %q", got, wantFwd)
	}

	// Signature already starting with RFC 3676 delimiter should not duplicate "-- \n".
	if got := applySignature("", "-- \nAlice", "new"); got != "\n\n-- \nAlice" {
		t.Fatalf("existing delimiter duplicated: %q", got)
	}
}

func TestAccountSignatureJSONAndComposeWiring(t *testing.T) {
	acc := Account{
		ID:        "a1",
		Name:      "Alice",
		Email:     "alice@example.com",
		Signature: "Alice\nProduct",
	}
	raw, err := json.Marshal(acc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"signature":"Alice\nProduct"`) {
		t.Fatalf("json = %s", raw)
	}
	var decoded Account
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Signature != acc.Signature {
		t.Fatalf("decoded Signature = %q, want %q", decoded.Signature, acc.Signature)
	}

	// newComposeState (used by openCompose)
	newCo := newComposeState(&acc, nil)
	if newCo.body != "\n\n-- \nAlice\nProduct" {
		t.Fatalf("newComposeState body = %q", newCo.body)
	}

	// prepareReply (used by openReply)
	a := &app{accounts: []Account{acc}, activeAccount: acc.ID}
	msg := &Message{
		ID:        "<m1@example.com>",
		AccountID: acc.ID,
		FromName:  "Bob",
		FromEmail: "bob@example.com",
		Subject:   "Status",
		Body:      "How is it going?",
		Date:      time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
	}
	replyCo := a.prepareReply(msg, false)
	if !strings.HasPrefix(replyCo.body, "\n\n-- \nAlice\nProduct\n\n") || !strings.Contains(replyCo.body, "> How is it going?") {
		t.Fatalf("prepareReply body = %q", replyCo.body)
	}

	// prepareForward (used by openForward)
	fwdCo := a.prepareForward(msg)
	if !strings.HasPrefix(fwdCo.body, "\n\n-- \nAlice\nProduct\n\n---------- 转发邮件 ----------") {
		t.Fatalf("prepareForward body = %q", fwdCo.body)
	}
}

func TestForwardAttachmentsFiltersInlineAndEmpty(t *testing.T) {
	atts := []Attachment{
		{Filename: "logo.png", ContentType: "image/png", ContentID: "logo@1", Inline: true, Size: 4, Data: []byte("1234")},
		{Filename: "empty.txt", ContentType: "text/plain", Inline: false, Size: 0, Data: nil},
		{Filename: "report.pdf", ContentType: "application/pdf", Inline: false, Size: 3, Data: []byte("pdf")},
	}
	got := forwardAttachments(atts)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1 (%+v)", len(got), got)
	}
	if got[0].Filename != "report.pdf" || string(got[0].Data) != "pdf" || got[0].Inline {
		t.Fatalf("got[0] = %+v", got[0])
	}

	// prepareForward prefills non-inline attachments directly when already downloaded.
	a := &app{accounts: demoAccounts(), activeAccount: "demo"}
	msg := &Message{
		ID:          "m-demo",
		AccountID:   "demo",
		Subject:     "With files",
		HasFiles:    true,
		Attachments: atts,
	}
	co := a.prepareForward(msg)
	if len(co.attachments) != 1 || co.attachments[0].Filename != "report.pdf" {
		t.Fatalf("prefilled attachments = %+v", co.attachments)
	}
	if co.loadingAttachments {
		t.Fatal("loadingAttachments = true when attachments already present")
	}
}

func startTestIMAPServer(t *testing.T, user, pass string, rawMsg []byte) (string, int, uint32) {
	t.Helper()
	memoryServer := imapmemserver.New()
	memoryServer.AddUser(imapmemserver.NewUser(user, pass))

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
	t.Cleanup(func() { _ = server.Close() })

	tcpAddr := listener.Addr().(*net.TCPAddr)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	acc := mail.Account{
		Email:    user + "@example.com",
		Username: user,
		Auth:     "password",
		Provider: "custom",
		IMAP:     mail.Server{Host: tcpAddr.IP.String(), Port: tcpAddr.Port, TLS: mail.TLSNone},
	}
	client, err := mail.Connect(ctx, acc, pass)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer client.Close()
	if err := client.CreateFolder(ctx, "INBOX"); err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	if err := client.Append(ctx, "INBOX", rawMsg, nil); err != nil {
		t.Fatalf("Append: %v", err)
	}
	summaries, err := client.SyncFolder(ctx, "INBOX", 10)
	if err != nil || len(summaries) == 0 {
		t.Fatalf("SyncFolder: summaries=%d err=%v", len(summaries), err)
	}
	return tcpAddr.IP.String(), tcpAddr.Port, summaries[0].UID
}

func TestPrepareForwardAutoFetchesRemoteAttachments(t *testing.T) {
	rawMsg := []byte("From: Bob <bob@example.com>\r\n" +
		"To: Alice <alice@example.com>\r\n" +
		"Subject: Report with inline logo\r\n" +
		"Date: Tue, 01 Dec 2026 10:00:00 +0000\r\n" +
		"Message-ID: <fwd-att@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"mix\"\r\n" +
		"\r\n" +
		"--mix\r\n" +
		"Content-Type: multipart/related; boundary=\"rel\"\r\n" +
		"\r\n" +
		"--rel\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"\r\n" +
		"<p>See <img src=\"cid:logo@example.com\"></p>\r\n" +
		"--rel\r\n" +
		"Content-Type: image/png\r\n" +
		"Content-ID: <logo@example.com>\r\n" +
		"Content-Disposition: inline; filename=\"logo.png\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"iVBORw0KGgo=\r\n" +
		"--rel--\r\n" +
		"--mix\r\n" +
		"Content-Type: application/pdf\r\n" +
		"Content-Disposition: attachment; filename=\"report.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"JVBERi0xLjQ=\r\n" +
		"--mix--\r\n")

	host, port, uid := startTestIMAPServer(t, "alice", "secret", rawMsg)
	acc := Account{
		ID:       "alice",
		Name:     "Alice",
		Email:    "alice@example.com",
		Username: "alice",
		Auth:     "password",
		Provider: "custom",
		IMAP:     Server{Host: host, Port: port, TLS: string(mail.TLSNone)},
	}
	a := &app{
		accounts:      []Account{acc},
		activeAccount: acc.ID,
		folders:       defaultFolders(),
		folder:        "inbox",
		secrets:       map[string]string{acc.ID: "secret"},
	}
	msg := &Message{
		ID:        "<fwd-att@example.com>",
		AccountID: acc.ID,
		Folder:    "inbox",
		UID:       uid,
		Subject:   "Report with inline logo",
		HasFiles:  true,
	}

	co := a.prepareForward(msg)
	if !co.loadingAttachments {
		t.Fatal("loadingAttachments = false immediately after prepareForward, want true")
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !co.loadingAttachments {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if co.loadingAttachments {
		t.Fatal("timed out waiting for forward attachments fetch")
	}
	if co.attachmentErr != "" {
		t.Fatalf("unexpected attachmentErr = %q", co.attachmentErr)
	}
	if len(co.attachments) != 1 || co.attachments[0].Filename != "report.pdf" {
		t.Fatalf("fetched attachments = %+v, want only report.pdf", co.attachments)
	}

	// Safety guard: closing the compose window before fetch finishes must not panic or mutate closed state.
	msg2 := *msg
	co2 := a.prepareForward(&msg2)
	a.compose = nil
	time.Sleep(200 * time.Millisecond)
	if a.compose != nil {
		t.Fatal("a.compose became non-nil after being closed")
	}
	_ = co2
}

func TestPrepareForwardAttachmentErrorCases(t *testing.T) {
	// Missing credentials.
	acc := Account{ID: "acc1", Email: "u@example.com", IMAP: Server{Host: "127.0.0.1", Port: 1, TLS: "none"}}
	a := &app{
		accounts:      []Account{acc},
		activeAccount: acc.ID,
		folders:       defaultFolders(),
		secrets:       map[string]string{},
	}
	msg := &Message{ID: "m1", AccountID: acc.ID, UID: 1, HasFiles: true}
	co := a.prepareForward(msg)
	if co.loadingAttachments {
		t.Fatal("loadingAttachments = true without credentials")
	}
	if co.attachmentErr == "" {
		t.Fatal("expected attachmentErr when secret is missing")
	}

	// Missing account.
	coMissing := a.prepareForward(&Message{ID: "m2", AccountID: "unknown-acc", UID: 1, HasFiles: true})
	if coMissing.loadingAttachments || coMissing.attachmentErr == "" {
		t.Fatalf("expected error for missing account, got loading=%v err=%q", coMissing.loadingAttachments, coMissing.attachmentErr)
	}

	// Network failure when IMAP endpoint is closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	a.accounts[0].IMAP.Port = closedPort
	a.secrets[acc.ID] = "secret"
	coNet := a.prepareForward(&Message{ID: "m3", AccountID: acc.ID, Folder: "inbox", UID: 1, HasFiles: true})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !coNet.loadingAttachments {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if coNet.loadingAttachments {
		t.Fatal("loadingAttachments remained true on connection failure")
	}
	if coNet.attachmentErr == "" {
		t.Fatal("expected attachmentErr on network error")
	}

	// Demo account does not trigger background IMAP fetch.
	demoApp := &app{accounts: demoAccounts(), activeAccount: "demo"}
	coDemo := demoApp.prepareForward(&Message{ID: "m-demo", AccountID: "demo", UID: 1, HasFiles: true})
	if coDemo.loadingAttachments || coDemo.attachmentErr != "" {
		t.Fatalf("demo account got loading=%v err=%q", coDemo.loadingAttachments, coDemo.attachmentErr)
	}
}

func TestComposeViewAttachmentStatesAndShortcutSend(t *testing.T) {
	a := &app{
		accounts:      demoAccounts(),
		activeAccount: "demo",
		folders:       defaultFolders(),
	}
	a.compose = &composeState{
		account:            &a.accounts[0],
		mode:               "forward",
		original:           &Message{ID: "orig", HasFiles: true},
		loadingAttachments: true,
	}

	tt := ui.NewTester(a.composeView, 780, 680)
	if !tt.HasText("正在加载原邮件附件…") {
		t.Fatalf("expected loading attachment hint, texts=%v", tt.Texts())
	}
	if tt.HasText("原邮件附件还没有下载；打开原邮件里的附件后再转发，或在此手动添加") {
		t.Fatal("obsolete manual attachment hint still rendered")
	}

	// Error state renders attachmentErr.
	a.compose.loadingAttachments = false
	a.compose.attachmentErr = "原邮件附件加载失败：连接超时"
	tt = ui.NewTester(a.composeView, 780, 680)
	if !tt.HasText("原邮件附件加载失败：连接超时") {
		t.Fatalf("expected attachmentErr in view, texts=%v", tt.Texts())
	}

	// Ctrl+Enter / Cmd+Enter sends and does not re-trigger while sending.
	a.compose = &composeState{
		account: &a.accounts[0],
		mode:    "new",
		to:      "bob@example.com",
		subject: "Quick send",
		body:    "Hello",
	}
	tt = ui.NewTester(a.composeView, 780, 680)
	tt.Key(ui.Cmd, ui.KeyEnter)
	if !a.compose.sending {
		t.Fatal("Ctrl/Cmd+Enter did not trigger sendCompose")
	}

	// Clear recipient while sending; pressing Ctrl/Cmd+Enter again must be ignored.
	a.compose.to = ""
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.compose.err != "" {
		t.Fatalf("sendCompose re-triggered while sending: err=%q", a.compose.err)
	}
}
