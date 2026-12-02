package mail

import (
	"strings"
	"testing"
)

func TestParseMessageMultipart(t *testing.T) {
	raw := []byte("From: =?utf-8?q?Alice_=E5=BC=A0?= <alice@example.com>\r\n" +
		"To: Bob <bob@example.com>\r\n" +
		"Subject: =?utf-8?q?Hello_=E4=B8=96=E7=95=8C?=\r\n" +
		"Date: Tue, 01 Dec 2026 10:00:00 +0000\r\n" +
		"Message-ID: <msg@example.com>\r\n" +
		"In-Reply-To: <parent@example.com>\r\n" +
		"References: <root@example.com> <parent@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"outer\"\r\n" +
		"\r\n" +
		"--outer\r\n" +
		"Content-Type: multipart/alternative; boundary=\"alt\"\r\n" +
		"\r\n" +
		"--alt\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"Hello world=2C this is plain.\r\n" +
		"--alt\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" +
		"<p>Hello <b>world</b></p>\r\n" +
		"--alt--\r\n" +
		"--outer\r\n" +
		"Content-Type: application/pdf\r\n" +
		"Content-Disposition: attachment; filename=\"=?utf-8?q?report=2Epdf?=\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"JVBERi0xLjQ=\r\n" +
		"--outer--\r\n")

	message, err := parseMessage(raw, MessageSummary{}, nil)
	if err != nil {
		t.Fatalf("parseMessage() error = %v", err)
	}
	if message.Subject != "Hello 世界" {
		t.Errorf("Subject = %q", message.Subject)
	}
	if message.From.Name != "Alice 张" || message.From.Email != "alice@example.com" {
		t.Errorf("From = %+v", message.From)
	}
	if message.MessageID != "msg@example.com" {
		t.Errorf("MessageID = %q", message.MessageID)
	}
	if message.InReplyTo != "parent@example.com" {
		t.Errorf("InReplyTo = %q", message.InReplyTo)
	}
	if len(message.References) != 2 || message.References[0] != "root@example.com" {
		t.Errorf("References = %v", message.References)
	}
	if !strings.Contains(message.Text, "Hello world, this is plain.") {
		t.Errorf("Text = %q", message.Text)
	}
	if !strings.Contains(message.HTML, "<b>world</b>") {
		t.Errorf("HTML = %q", message.HTML)
	}
	if len(message.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1", len(message.Attachments))
	}
	attachment := message.Attachments[0]
	if attachment.Filename != "report.pdf" {
		t.Errorf("Filename = %q", attachment.Filename)
	}
	if attachment.ContentType != "application/pdf" {
		t.Errorf("ContentType = %q", attachment.ContentType)
	}
	if string(attachment.Data) != "%PDF-1.4" {
		t.Errorf("Data = %q", attachment.Data)
	}
	if !strings.Contains(message.RawHeaders, "Subject:") {
		t.Errorf("RawHeaders missing Subject: %q", message.RawHeaders)
	}
	if !message.HasAttachments {
		t.Error("HasAttachments = false")
	}
}

func TestParseMessagePlainText(t *testing.T) {
	raw := []byte("From: sender@example.com\r\n" +
		"Subject: Plain\r\n" +
		"Content-Type: text/plain; charset=iso-8859-1\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"caf=E9\r\n")
	message, err := parseMessage(raw, MessageSummary{Subject: "old"}, nil)
	if err != nil {
		t.Fatalf("parseMessage() error = %v", err)
	}
	if message.Subject != "Plain" {
		t.Errorf("Subject = %q", message.Subject)
	}
	if strings.TrimSpace(message.Text) != "café" {
		t.Errorf("Text = %q", message.Text)
	}
}

func TestPreviewTextQuotedPrintable(t *testing.T) {
	part := &bodyPart{Encoding: "quoted-printable", Charset: "utf-8"}
	got := previewText([]byte("Hello=20world=0D=0A this is a preview"), part, false)
	if got != "Hello world this is a preview" {
		t.Errorf("previewText() = %q", got)
	}
}

func TestPreviewTextHTML(t *testing.T) {
	part := &bodyPart{Encoding: "8bit", Charset: "utf-8"}
	got := previewText([]byte("<p>Hello&nbsp;<b>world</b></p>"), part, true)
	if got != "Hello world" {
		t.Errorf("previewText() = %q", got)
	}
}

func TestCleanPreviewLimit(t *testing.T) {
	got := cleanPreview(strings.Repeat("word ", 100), false)
	if len([]rune(got)) > previewRuneLimit+1 {
		t.Errorf("preview length = %d, want <= %d", len([]rune(got)), previewRuneLimit+1)
	}
}

func TestParseMessageInlineImage(t *testing.T) {
	raw := []byte("From: sender@example.com\r\n" +
		"Subject: Inline\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/related; boundary=\"rel\"\r\n" +
		"\r\n" +
		"--rel\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"\r\n" +
		"<p><img src=\"cid:logo@example\" alt=\"Logo\"></p>\r\n" +
		"--rel\r\n" +
		"Content-Type: image/png\r\n" +
		"Content-ID: <logo@example>\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"iVBORw0KGgo=\r\n" +
		"--rel--\r\n")
	message, err := parseMessage(raw, MessageSummary{}, nil)
	if err != nil {
		t.Fatalf("parseMessage() error = %v", err)
	}
	if len(message.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1", len(message.Attachments))
	}
	att := message.Attachments[0]
	if !att.Inline {
		t.Error("Inline = false, want true")
	}
	if att.ContentID != "logo@example" {
		t.Errorf("ContentID = %q, want logo@example", att.ContentID)
	}
	if att.ContentType != "image/png" {
		t.Errorf("ContentType = %q", att.ContentType)
	}
}
