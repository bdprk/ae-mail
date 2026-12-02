package mail

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

type smtpCapture struct {
	data       string
	recipients []string
}

// startFakeSMTPServer runs a minimal SMTP server that accepts one message.
func startFakeSMTPServer(t *testing.T) (string, <-chan smtpCapture, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	captures := make(chan smtpCapture, 1)
	done := make(chan struct{})

	go func() {
		defer close(done)
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer connection.Close()

		reader := bufio.NewReader(connection)
		writer := bufio.NewWriter(connection)
		writeLine := func(line string) {
			_, _ = writer.WriteString(line + "\r\n")
			_ = writer.Flush()
		}
		writeLine("220 localhost ESMTP")

		var (
			inData     bool
			data       strings.Builder
			recipients []string
		)
		for {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					inData = false
					captures <- smtpCapture{data: data.String(), recipients: append([]string(nil), recipients...)}
					data.Reset()
					writeLine("250 2.0.0 OK")
					continue
				}
				if strings.HasPrefix(line, "..") {
					line = line[1:]
				}
				data.WriteString(line)
				data.WriteString("\r\n")
				continue
			}

			command := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(command, "EHLO"):
				writeLine("250-localhost")
				writeLine("250 SIZE 10485760")
			case strings.HasPrefix(command, "HELO"):
				writeLine("250 localhost")
			case strings.HasPrefix(command, "MAIL FROM"):
				writeLine("250 2.1.0 OK")
			case strings.HasPrefix(command, "RCPT TO"):
				start := strings.Index(line, "<")
				end := strings.Index(line, ">")
				if start >= 0 && end > start {
					recipients = append(recipients, line[start+1:end])
				}
				writeLine("250 2.1.5 OK")
			case command == "DATA":
				writeLine("354 End data with <CR><LF>.<CR><LF>")
				inData = true
			case command == "NOOP", command == "RSET":
				writeLine("250 2.0.0 OK")
			case command == "QUIT":
				writeLine("221 2.0.0 Bye")
				return
			default:
				writeLine("250 2.0.0 OK")
			}
		}
	}()

	closeFn := func() {
		_ = listener.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("fake SMTP server did not stop")
		}
	}
	return listener.Addr().String(), captures, closeFn
}

func TestSendSMTPEnvelopeAndBcc(t *testing.T) {
	address, captures, closeServer := startFakeSMTPServer(t)
	defer closeServer()

	host, portString, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatalf("SplitHostPort: %v", err)
	}
	port, err := strconv.Atoi(portString)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}

	account := Account{
		Email:    "alice@example.com",
		Username: "alice@example.com",
		Auth:     "password",
		SMTP:     Server{Host: host, Port: port, TLS: TLSNone},
	}
	out := Outgoing{
		From:       Address{Name: "Alice", Email: "alice@example.com"},
		To:         []Address{{Name: "Bob", Email: "bob@example.com"}},
		Cc:         []Address{{Email: "carol@example.com"}},
		Bcc:        []Address{{Email: "bcc@example.com"}},
		Subject:    "Test subject",
		Text:       "Hello from AE Mail",
		HTML:       "<p>Hello from AE Mail</p>",
		InReplyTo:  []string{"parent@example.com"},
		References: []string{"root@example.com", "parent@example.com"},
		Attachments: []Attachment{{
			Filename:    "note.txt",
			ContentType: "text/plain",
			Data:        []byte("attached contents"),
		}},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := Send(ctx, account, "", out); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	select {
	case capture := <-captures:
		if !contains(capture.recipients, "bcc@example.com") {
			t.Errorf("RCPT TO did not include Bcc: %v", capture.recipients)
		}
		if strings.Contains(strings.ToLower(capture.data), "bcc:") || strings.Contains(capture.data, "bcc@example.com") {
			t.Errorf("message data leaked Bcc header: %s", capture.data)
		}
		if !strings.Contains(capture.data, "Subject: Test subject") {
			t.Errorf("message data missing subject: %s", capture.data)
		}
		if !strings.Contains(capture.data, "Message-ID: <") {
			t.Errorf("message data missing Message-ID: %s", capture.data)
		}
		if !strings.Contains(capture.data, "In-Reply-To: <parent@example.com>") {
			t.Errorf("message data missing In-Reply-To: %s", capture.data)
		}
		if !strings.Contains(capture.data, "References: <root@example.com> <parent@example.com>") {
			t.Errorf("message data missing References: %s", capture.data)
		}
		if !strings.Contains(capture.data, "Hello from AE Mail") {
			t.Errorf("message data missing text body: %s", capture.data)
		}
		if !strings.Contains(capture.data, "note.txt") {
			t.Errorf("message data missing attachment: %s", capture.data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no SMTP message captured")
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(value, want) {
			return true
		}
	}
	return false
}

func TestBuildGoMailMessageSanitizesHeaders(t *testing.T) {
	out := Outgoing{
		From:       Address{Name: "Alice\r\nBcc: evil@attacker.com", Email: "alice@example.com"},
		To:         []Address{{Name: "Bob\r\nX-Injected: yes", Email: "bob@example.com"}},
		Cc:         []Address{{Name: "Carol\nX-Cc-Injected: yes", Email: "carol@example.com"}},
		Subject:    "Hello\r\nBcc: leak@attacker.com",
		Text:       "Body text",
		InReplyTo:  []string{"id1@example.com\r\nX-Reply-Inject: 1"},
		References: []string{"ref1@example.com\nX-Ref-Inject: 2"},
		Attachments: []Attachment{{
			Filename:    "note\r\nContent-Type: text/html.txt",
			ContentType: "text/plain",
			Data:        []byte("hi"),
		}},
	}
	msg, err := buildGoMailMessage(out)
	if err != nil {
		t.Fatalf("buildGoMailMessage: %v", err)
	}
	var buf bytes.Buffer
	if _, err := msg.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	raw := buf.String()
	for _, line := range strings.Split(raw, "\r\n") {
		if line == "" {
			break // end of headers
		}
		lower := strings.ToLower(line)
		for _, injected := range []string{"bcc:", "x-injected:", "x-cc-injected:", "x-reply-inject:", "x-ref-inject:"} {
			if strings.HasPrefix(lower, injected) {
				t.Errorf("header injection succeeded with line %q in:\n%s", line, raw)
			}
		}
	}
	if strings.Contains(raw, "Content-Type: text/html.txt") && strings.Contains(raw, "note\r\n") {
		t.Errorf("attachment filename retained CRLF: %s", raw)
	}
}

func selfSignedCertForHost(t *testing.T, host string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		DNSNames:     []string{host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
	}
}

func TestNewSMTPClientTLSConfig(t *testing.T) {
	cfg := tlsConfigForHost("smtp.example.test")
	if cfg.ServerName != "smtp.example.test" || cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("tlsConfigForHost = %+v, want ServerName=smtp.example.test MinVersion=TLS1.2", cfg)
	}

	// Verify TLSSSL enforces MinVersion TLS 1.2 and sends ServerName via SNI.
	cert := selfSignedCertForHost(t, "localhost")
	var gotServerName string
	var gotVersions []uint16

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		tlsConn := tls.Server(conn, &tls.Config{
			Certificates: []tls.Certificate{cert},
			MaxVersion:   tls.VersionTLS11, // force failure if client enforces MinVersion TLS 1.2
			GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
				gotServerName = hello.ServerName
				gotVersions = append([]uint16(nil), hello.SupportedVersions...)
				return nil, nil
			},
		})
		_ = tlsConn.Handshake()
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	clientSSL, err := newSMTPClient(Account{
		SMTP: Server{Host: "localhost", Port: port, TLS: TLSSSL},
	}, "")
	if err != nil {
		t.Fatalf("newSMTPClient(TLSSSL): %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := clientSSL.DialWithContext(ctx); err == nil {
		t.Fatal("expected TLS 1.1 server to be rejected by MinVersion TLS 1.2")
	}
	<-done
	if gotServerName != "localhost" {
		t.Errorf("ServerName = %q, want %q", gotServerName, "localhost")
	}
	for _, v := range gotVersions {
		if v < tls.VersionTLS12 {
			t.Errorf("client offered TLS version %#x < TLS 1.2", v)
		}
	}

	clientStartTLS, err := newSMTPClient(Account{
		SMTP: Server{Host: "smtp.example.test", Port: 587, TLS: TLSStartTLS},
	}, "")
	if err != nil {
		t.Fatalf("newSMTPClient(TLSStartTLS): %v", err)
	}
	if got := clientStartTLS.TLSPolicy(); got != "TLSMandatory" {
		t.Errorf("StartTLS policy = %q, want TLSMandatory", got)
	}
}
