package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func TestNormalizeEmailLink(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://example.com/a?x=1&y=2", "https://example.com/a?x=1&y=2"},
		{" https://example.com/seven ", "https://example.com/seven"},
		{"https://example.com/verify?\ntoken=abc", "https://example.com/verify?token=abc"},
		{"https://example.com/a\tb", "https://example.com/ab"},
		{"//example.com/three", "https://example.com/three"},
		{"www.example.com/four", "https://www.example.com/four"},
		{"<https://example.com/eight>", "https://example.com/eight"},
		{"mailto:me@example.com", "mailto:me@example.com"},
		{"javascript:alert(1)", ""},
		{"java\nscript:alert(1)", ""},
		{"data:text/html,x", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := normalizeEmailLink(c.in); got != c.want {
			t.Errorf("normalizeEmailLink(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSanitizeEmailHTMLNormalizesHref(t *testing.T) {
	out := sanitizeEmailHTML(`<p><a href="//example.com/x">a</a><a href="javascript:alert(1)">b</a></p>`)
	if !strings.Contains(out, `href="https://example.com/x"`) {
		t.Fatalf("protocol-relative href was not resolved: %s", out)
	}
	if strings.Contains(strings.ToLower(out), "javascript:") {
		t.Fatalf("script link kept: %s", out)
	}
}

func TestImageButtonLinkIsClickable(t *testing.T) {
	html := `<p>Confirm your address</p><a href="https://example.com/verify?token=abc"><img src="https://example.com/btn.png" alt="Verify" width="200" height="44"></a>`
	clean := sanitizeEmailHTML(html)
	text := linkImageRuns(clean, richtext.ParseHTML(clean))
	var found bool
	for _, r := range text.Runs(0, text.Len()) {
		if r.Attributes.Attachment == nil {
			continue
		}
		found = true
		if r.Attributes.Link != "https://example.com/verify?token=abc" {
			t.Fatalf("image link = %q, want the enclosing anchor", r.Attributes.Link)
		}
	}
	if !found {
		t.Fatal("the image did not become an attachment")
	}
}

func TestImageButtonOpensOnClick(t *testing.T) {
	html := `<p>Confirm</p><a href="https://example.com/verify"><img src="https://example.com/btn.png" alt="Verify" width="200" height="44"></a>`
	clean := sanitizeEmailHTML(html)
	doc := richtext.NewDocument(linkImageRuns(clean, richtext.ParseHTML(clean)))
	var opened []string
	tt := ui.NewTester(func(c *ui.Context) {
		richtext.EditorBase(c, doc, richtext.EditorOptions{
			ReadOnly: true,
			OnLink:   func(s string) { opened = append(opened, s) },
		}).Fill()
	}, 600, 400)
	tt.Frame()
	for y := 0; y < 400 && len(opened) == 0; y += 4 {
		for x := 0; x < 600; x += 4 {
			tt.Advance(time.Second)
			tt.ClickAt(float32(x), float32(y))
			if len(opened) > 0 {
				break
			}
		}
	}
	if len(opened) != 1 || opened[0] != "https://example.com/verify" {
		t.Fatalf("clicking the image button opened %v", opened)
	}
}

func TestLinkAtCaretPrefersTheLinkUnderIt(t *testing.T) {
	text := richtext.ParseHTML(`<p><a href="https://example.com/a">Terms</a><a href="https://example.com/b">Privacy</a></p>`)
	doc := richtext.NewDocument(text)
	plain := text.PlainText()
	at := strings.Index(plain, "Privacy")
	if at < 0 {
		t.Fatalf("plain text %q has no second link", plain)
	}
	// A right-click at the start of the second link puts the caret there.
	doc.SetSelection(at, at)
	if got := linkAtCaret(doc); got != "https://example.com/b" {
		t.Fatalf("linkAtCaret at the start of the second link = %q", got)
	}
	// At the end of the first link the rune before the caret is its last.
	doc.SetSelection(at-1, at-1)
	if got := linkAtCaret(doc); got != "https://example.com/a" {
		t.Fatalf("linkAtCaret at the end of the first link = %q", got)
	}
}

func TestLinkAtCaretUsesSelection(t *testing.T) {
	text := richtext.ParseHTML(`<p><a href="https://example.com/a">Terms</a> <a href="https://example.com/b">Privacy</a></p>`)
	doc := richtext.NewDocument(text)
	plain := text.PlainText()
	at := strings.Index(plain, "Privacy")
	doc.SetSelection(at, at+3)
	if got := linkAtCaret(doc); got != "https://example.com/b" {
		t.Fatalf("linkAtCaret for a selection in the second link = %q", got)
	}
}

func TestTrimLinkEnd(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://example.com/verify.", "https://example.com/verify"},
		{"https://example.com/verify,", "https://example.com/verify"},
		{"https://example.com/verify?", "https://example.com/verify"},
		{"https://example.com/a_(b)", "https://example.com/a_(b)"},
		{"https://example.com/a)", "https://example.com/a"},
		{"https://example.com/verify。", "https://example.com/verify"},
		{"https://example.com/verify", "https://example.com/verify"},
	}
	for _, c := range cases {
		if got := trimLinkEnd(c.in); got != c.want {
			t.Errorf("trimLinkEnd(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestJoinWrappedLinks(t *testing.T) {
	// A whole URL on a line of its own is left alone.
	whole := "https://example.com/verify?token=abc123\nThanks"
	if got := joinWrappedLinks(whole); got != whole {
		t.Fatalf("a whole URL was changed: %q", got)
	}
	// A URL the sender wrapped at the end of a long line is joined.
	prefix := "Confirm your address by opening this link in a browser: "
	broken := prefix + "https://example.com/verify?token=abc123&\nuser=me%40example.com"
	joined := prefix + "https://example.com/verify?token=abc123&user=me%40example.com"
	if got := joinWrappedLinks(broken); got != joined {
		t.Fatalf("joinWrappedLinks = %q, want %q", got, joined)
	}
	// Prose after a URL is not part of it.
	prose := "Read the notes at https://example.com/notes and then reply to this message when you can, please.\nThanks for your time"
	if got := joinWrappedLinks(prose); got != prose {
		t.Fatalf("prose was joined into a URL: %q", got)
	}
}
