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

func TestSanitizeEmailHTMLDeep(t *testing.T) {
	in := `<meta http-equiv="refresh" content="0;url=https://evil.example">` +
		`<base href="https://evil.example/">` +
		`<link rel="stylesheet" href="https://evil.example/a.css">` +
		`<embed src="https://evil.example/a.swf">` +
		`<svg onload="alert(1)"><circle cx="10" cy="10" r="5"/></svg>` +
		`<math><mi>x</mi></math>` +
		`<noscript><img src="https://evil.example/track.png"></noscript>` +
		`<form action="https://evil.example/steal"><input name="pw"/></form>` +
		`<object data="https://evil.example/obj"></object>` +
		`<iframe src="https://evil.example/frame" />` +
		`<p onmouseover="evil()">Safe <a href="JaVa` + "\t" + `ScRiPt:alert(1)">badlink</a> ` +
		`<a href="&#106;&#97;vascript:alert(2)">entitylink</a> ` +
		`<a href="vbscript:msgbox(1)">vblink</a> ` +
		`<a href="data:text/html,<script>alert(1)</script>">datalink</a> ` +
		`<a href="https://example.com/ok">goodlink</a></p>` +
		`<img src="data:image/png;base64,iVBORw0KGgo=" alt="ok">` +
		`<img src="data:image/svg+xml;base64,PHN2Zz4=" alt="badsvg">` +
		`<img srcset="javascript:alert(3) 1x" alt="badsrcset">` +
		`<script>unclosed_payload()`

	out := sanitizeEmailHTML(in)
	lower := strings.ToLower(out)
	for _, forbidden := range []string{
		"<script", "<style", "<iframe", "<object", "<embed", "<form",
		"<svg", "<math", "<meta", "<base", "<link", "<noscript",
		"onmouseover", "onload", "javascript:", "vbscript:",
		"data:text/html", "data:image/svg+xml", "unclosed_payload",
	} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("sanitized HTML still contains %q: %s", forbidden, out)
		}
	}
	for _, wanted := range []string{
		"Safe", "badlink", "entitylink", "vblink", "datalink",
		"https://example.com/ok", "data:image/png;base64,iVBORw0KGgo=",
	} {
		if !strings.Contains(out, wanted) {
			t.Errorf("sanitized HTML lost %q: %s", wanted, out)
		}
	}
}

func TestSafeAttachmentNameHardening(t *testing.T) {
	cases := map[string]string{
		"report\x00\x1f\x7f.pdf":     "report.pdf",
		"invoice\u202efdp.exe":       "invoicefdp.exe",
		"\u202a\u2066name\u2069.txt": "name.txt",
		"  report.pdf. . ":           "report.pdf",
		"..note.txt":                 "note.txt",
		"  .CON .txt ":               "_CON .txt",
		"...":                        "attachment",
		"CON":                        "_CON",
		"con.txt":                    "_con.txt",
		"PRN.pdf":                    "_PRN.pdf",
		"aux":                        "_aux",
		"NUL.tar.gz":                 "_NUL.tar.gz",
		"COM1":                       "_COM1",
		"com9.log":                   "_com9.log",
		"LPT1":                       "_LPT1",
		"lpt9.exe":                   "_lpt9.exe",
		"normal-file.pdf":            "normal-file.pdf",
	}
	for in, want := range cases {
		if got := safeAttachmentName(in); got != want {
			t.Errorf("safeAttachmentName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsDangerousAttachmentAndOpenBlocked(t *testing.T) {
	dangerous := []string{
		"a.exe", "a.BAT", "a.cmd", "a.com", "a.pif", "a.scr",
		"a.msi", "a.msp", "a.ps1", "a.psm1", "a.vbs", "a.vbe",
		"a.js", "a.jse", "a.wsf", "a.wsh", "a.hta", "a.lnk",
		"a.reg", "a.msc", "a.dll", "a.cpl", "a.jar", "a.chm",
		"a.iso", "a.img", "a.vhd", "a.vhdx",
		"invoice\u202efdp.exe", "payload.exe. ",
	}
	for _, name := range dangerous {
		if !isDangerousAttachment(name) {
			t.Errorf("isDangerousAttachment(%q) = false, want true", name)
		}
	}

	safe := []string{"report.pdf", "note.txt", "photo.png", "data.csv", "archive.zip"}
	for _, name := range safe {
		if isDangerousAttachment(name) {
			t.Errorf("isDangerousAttachment(%q) = true, want false", name)
		}
	}

	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.openAttachment(&Message{ID: "m1"}, Attachment{
		Filename: "update\u202egnp.exe",
		Data:     []byte("MZ"),
	})
	if a.err == "" {
		t.Fatal("openAttachment allowed dangerous attachment without error")
	}
	if !strings.Contains(a.err, "保存") {
		t.Fatalf("error message should guide user to save: %q", a.err)
	}
}
