package mail

import (
	"bufio"
	"context"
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
