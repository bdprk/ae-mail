package main

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// openLink opens a link from a message in the system's browser or mail app,
// and says so when it cannot.
func (a *app) openLink(link string) {
	link = strings.TrimSpace(link)
	if !openableLink(link) {
		a.status = "无法打开该链接"
		a.refresh()
		return
	}
	go func() {
		if err := openURLExternal(link); err != nil {
			a.update(func() { a.status = "无法打开链接：" + err.Error() })
		}
	}()
}

// shellURLBudget is the URL length ShellExecute, which the UI toolkit uses,
// handles: it is built on the WinINet URL size, so longer links, as the
// button of a sign-up mail, fail to open. Those go straight to the URL
// protocol handler instead.
const shellURLBudget = 2000

// shellOpenExternal and protocolOpenURL open a link; tests replace them.
var (
	shellOpenExternal = platformShellOpenExternal
	protocolOpenURL   = platformProtocolOpenURL
	openURLExternal   = openURLInSystem
)

func openURLInSystem(link string) error {
	if len(link) > shellURLBudget {
		return protocolOpenURL(link)
	}
	if err := shellOpenExternal(link); err != nil {
		return protocolOpenURL(link)
	}
	return nil
}

// normalizeEmailLink cleans the href of a link in an email the way a
// browser reads it before it opens it: no room around it, no tabs or line
// breaks within it, angle brackets stripped, and a protocol added to the
// protocol-relative and bare-host forms senders write. It returns "" for a
// link that must not open.
func normalizeEmailLink(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > 2 && strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\f':
			continue
		}
		b.WriteRune(r)
	}
	s = b.String()
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	for _, bad := range []string{"javascript:", "vbscript:", "data:"} {
		if strings.HasPrefix(lower, bad) {
			return ""
		}
	}
	switch {
	case strings.HasPrefix(s, "//"):
		return "https:" + s
	case strings.HasPrefix(lower, "www."):
		return "https://" + s
	}
	return s
}

// openableLink reports whether the app may hand link to the system. Links in
// a message body were already sanitized; this is the second check for the
// plain-text path and for menu actions.
func openableLink(link string) bool {
	scheme, _, ok := strings.Cut(strings.TrimSpace(link), ":")
	if !ok {
		return false
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "mailto", "tel":
		return true
	}
	return false
}

// linkLabel shortens a URL for a menu item, keeping both its start and its
// end so the target stays recognizable.
func linkLabel(link string, max int) string {
	runes := []rune(link)
	if len(runes) <= max {
		return link
	}
	head := max * 2 / 3
	tail := max - head - 1
	return string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
}

// imageLinkTargets returns, in document order, the link of every <img> the
// rich text reader will show: its enclosing <a href>, or "".
func imageLinkTargets(src string) []string {
	root, err := xhtml.Parse(strings.NewReader(src))
	if err != nil {
		return nil
	}
	var out []string
	var walk func(n *xhtml.Node, link string)
	walk = func(n *xhtml.Node, link string) {
		if n.Type == xhtml.ElementNode {
			switch n.DataAtom {
			case atom.Script, atom.Style, atom.Head, atom.Title, atom.Template, atom.Noscript:
				return
			case atom.A:
				link = normalizeEmailLink(attrValue(n, "href"))
			case atom.Img:
				out = append(out, link)
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, link)
		}
	}
	walk(root, "")
	return out
}

// linkImageRuns restores the link of images inside anchors. MyGo's HTML
// reader turns an <img> into an attachment run without the link around it,
// so a "Verify" button drawn as a picture would not be clickable.
func linkImageRuns(src string, text richtext.Text) richtext.Text {
	targets := imageLinkTargets(src)
	if len(targets) == 0 {
		return text
	}
	var runs []int
	for i, r := range text.Runs(0, text.Len()) {
		if r.Attributes.Attachment != nil {
			runs = append(runs, i)
		}
	}
	// Every image becomes one attachment run; anything else means the two
	// walks disagree, and then no link is better than a wrong one.
	if len(runs) != len(targets) {
		return text
	}
	for k, i := range runs {
		if targets[k] == "" {
			continue
		}
		link := targets[k]
		text = text.Format(i, i+1, func(a *richtext.Attributes) { a.Link = link })
	}
	return text
}

// attrValue returns the attribute key of n, or "".
func attrValue(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

// trimLinkEnd drops the sentence punctuation a linkified URL picked up from
// the prose around it, so a period at the end of a sentence does not become
// part of the address. Brackets close only when they were opened.
func trimLinkEnd(s string) string {
	for len(s) > 0 {
		r, size := utf8.DecodeLastRuneInString(s)
		switch r {
		case '.', ',', ';', ':', '!', '?', '\'', '"', '”', '’', '»',
			'。', '，', '、', '；', '：', '！', '？', '）', '】', '》', '」', '』':
			s = s[:len(s)-size]
			continue
		case ')':
			if strings.Count(s, "(") < strings.Count(s, ")") {
				s = s[:len(s)-size]
				continue
			}
		case ']':
			if strings.Count(s, "[") < strings.Count(s, "]") {
				s = s[:len(s)-size]
				continue
			}
		case '}':
			if strings.Count(s, "{") < strings.Count(s, "}") {
				s = s[:len(s)-size]
				continue
			}
		}
		break
	}
	return s
}

// joinWrappedLinks joins a URL that a plain-text sender soft-wrapped over
// two lines, so the reader opens the whole address instead of the part on
// the first line. Only a line long enough to be a wrapped line, ending in a
// URL, whose next line starts like the rest of that URL, is joined.
func joinWrappedLinks(s string) string {
	if !strings.Contains(s, "\n") {
		return s
	}
	lines := strings.Split(s, "\n")
	var out strings.Builder
	out.Grow(len(s))
	for i, line := range lines {
		out.WriteString(line)
		if i == len(lines)-1 {
			break
		}
		if wrappedLinkContinues(line, lines[i+1]) {
			continue
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func wrappedLinkContinues(line, next string) bool {
	if strings.HasSuffix(line, " ") || strings.HasSuffix(line, "\t") {
		// A URL never contains a space: one before the break is whole.
		return false
	}
	trimmed := line
	if len(trimmed) < 60 {
		// Too short to be a line the sender wrapped.
		return false
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return false
	}
	last := fields[len(fields)-1]
	lower := strings.ToLower(last)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "mailto:") {
		return false
	}
	// A URL that ends a sentence is whole, however the line breaks.
	if trimLinkEnd(last) != last {
		return false
	}
	rest := next
	if rest == "" || strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, "\t") {
		// An indented line starts a new block, not the rest of a URL.
		return false
	}
	// The next line must look like the rest of a URL: a query, a path or a
	// percent-encoded part, not a new sentence.
	first := rest
	if i := strings.IndexAny(first, " \t"); i >= 0 {
		first = first[:i]
	}
	switch {
	case strings.HasPrefix(last, "mailto:"):
		return true
	case strings.ContainsAny(last[len(last)-1:], "=&?/%#+-_:"):
		return true
	case strings.HasPrefix(first, "&"), strings.HasPrefix(first, "?"), strings.HasPrefix(first, "#"),
		strings.HasPrefix(first, "="), strings.HasPrefix(first, "%"), strings.HasPrefix(first, "/"),
		strings.HasPrefix(first, "+"), strings.HasPrefix(first, ":"),
		strings.Contains(first, "="), strings.Contains(first, "%"):
		return true
	}
	return false
}
