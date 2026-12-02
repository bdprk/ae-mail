package main

import (
	"os"
	"strings"
	"testing"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo/ui/richtext"
)

func TestSanitizeEmailHTML(t *testing.T) {
	in := `<style>body{display:none}</style><h2 onclick="steal()">Hello</h2>` +
		`<script>alert(1)</script><p>Read <a href="https://example.com">this</a>.</p>` +
		`<iframe src="https://evil.example"></iframe>`
	out := sanitizeEmailHTML(in)
	for _, forbidden := range []string{"script", "style", "iframe", "onclick"} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Errorf("sanitized HTML still contains %q: %s", forbidden, out)
		}
	}
	for _, wanted := range []string{"Hello", "Read", "https://example.com"} {
		if !strings.Contains(out, wanted) {
			t.Errorf("sanitized HTML lost %q: %s", wanted, out)
		}
	}
}

func TestSafeAttachmentName(t *testing.T) {
	cases := map[string]string{
		`..\..\Windows\system.ini`: "system.ini",
		`report:2026?.pdf`:         "report_2026_.pdf",
		"":                         "attachment",
		".":                        "attachment",
		"normal.txt":               "normal.txt",
	}
	for in, want := range cases {
		if got := safeAttachmentName(in); got != want {
			t.Errorf("safeAttachmentName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFromMailMessageKeepsAttachments(t *testing.T) {
	in := &mail.Message{
		MessageSummary: mail.MessageSummary{UID: 7, Subject: "hello", HasAttachments: true},
		Text:           "body",
		Attachments: []mail.Attachment{{
			Filename:    "note.txt",
			ContentType: "text/plain",
			Size:        5,
			Data:        []byte("hello"),
		}},
	}
	out := fromMailMessage("acc", in)
	if len(out.Attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(out.Attachments))
	}
	att := out.Attachments[0]
	if att.Filename != "note.txt" || string(att.Data) != "hello" || att.Size != 5 {
		t.Fatalf("attachment = %+v", att)
	}
}

func TestInlineCIDImagesAndFileFilter(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	atts := []Attachment{
		{Filename: "logo", ContentType: "image/png", ContentID: "logo@example", Inline: true, Data: png},
		{Filename: "report.pdf", ContentType: "application/pdf", Size: 10},
	}
	html := `<p>Hello <img src="cid:logo@example"></p>`
	out := inlineCIDImages(html, atts)
	if !strings.Contains(out, "data:image/png;base64,") {
		t.Fatalf("cid was not inlined: %s", out)
	}
	files := fileAttachments(atts)
	if len(files) != 1 || files[0].Filename != "report.pdf" {
		t.Fatalf("fileAttachments = %+v", files)
	}
	if !attachmentsHaveData(atts) {
		t.Fatal("attachmentsHaveData = false, want true")
	}
}

func TestLinkAtCaret(t *testing.T) {
	text := richtext.ParseHTML(`<p>See <a href="https://example.com">this</a>.</p>`)
	doc := richtext.NewDocument(text)
	plain := text.PlainText()
	at := strings.Index(plain, "this")
	if at < 0 {
		t.Fatalf("plain text %q has no link label", plain)
	}
	doc.SetSelection(at+1, at+1)
	if got := linkAtCaret(doc); got != "https://example.com" {
		t.Fatalf("linkAtCaret = %q, want https://example.com", got)
	}
}

func TestRemoteImageAttributesDoNotBecomeText(t *testing.T) {
	html := `<p>before</p><img alt="GitHub" src="https://example.com/logo.png" width="40" height="38" style="outline: none; width: auto; max-width: 100%"><p>after</p>`
	text := richtext.ParseHTML(sanitizeEmailHTML(removeRemoteImages(html)))
	plain := text.PlainText()
	for _, leaked := range []string{"width=", "height=", "style=", "max-width"} {
		if strings.Contains(plain, leaked) {
			t.Fatalf("image attribute leaked into text: %q", plain)
		}
	}
	if !strings.Contains(plain, "before") || !strings.Contains(plain, "after") {
		t.Fatalf("body text lost: %q", plain)
	}
}

func TestWriteAttachmentTemp(t *testing.T) {
	path, err := writeAttachmentTemp(Attachment{Filename: `..\..\note.txt`, Data: []byte("hello")})
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Fatalf("data = %q", data)
	}
	if strings.Contains(path, "..") {
		t.Fatalf("temp path kept traversal: %s", path)
	}
}

func TestRemoteImageFilter(t *testing.T) {
	html := `<p><img src="https://example.com/a.png" alt="remote" width="40" height="38" style="width:auto"><img src="cid:local" alt="local"></p>`
	if !hasRemoteImages(html) {
		t.Fatal("hasRemoteImages = false")
	}
	out := removeRemoteImages(html)
	if strings.Contains(out, "https://example.com") {
		t.Fatalf("remote image kept: %s", out)
	}
	if strings.Contains(out, `width="40"`) || strings.Contains(out, "width:auto") {
		t.Fatalf("image attributes leaked into text: %s", out)
	}
	if !strings.Contains(out, "cid:local") {
		t.Fatalf("inline image removed: %s", out)
	}
}
