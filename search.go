package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// searchQuery represents a parsed mail search query combining structured
// operators (from:, to:, subject:, has:, is:) and free-text terms with AND
// semantics, following Gmail/Thunderbird/aerc conventions.
type searchQuery struct {
	from          []string
	to            []string
	subject       []string
	terms         []string
	hasAttachment bool
	wantUnread    bool
	wantRead      bool
	wantStarred   bool
}

func (q searchQuery) hasTextTerms() bool {
	return len(q.terms) > 0
}

// ftsSeedTerm picks the most selective term from fields indexed by SQLite FTS5
// (free-text terms, subject, from) so ensureSearch can query the cross-folder
// cache even when the query also includes structured operators.
func (q searchQuery) ftsSeedTerm() string {
	best := ""
	bestRunes := 0
	pick := func(list []string) {
		for _, item := range list {
			if n := utf8.RuneCountInString(item); n > bestRunes {
				best = item
				bestRunes = n
			}
		}
	}
	pick(q.terms)
	pick(q.subject)
	pick(q.from)
	return best
}

type searchToken struct {
	text         string
	startsQuoted bool
}

// parseSearchQuery parses a raw search string into structured operators and
// lowercased free-text terms. Unclosed quotes are closed gracefully at EOF.
func parseSearchQuery(raw string) searchQuery {
	var q searchQuery
	for _, tok := range tokenizeSearchQuery(raw) {
		if tok.text == "" {
			continue
		}
		if tok.startsQuoted {
			if strings.TrimSpace(tok.text) != "" {
				q.terms = append(q.terms, strings.ToLower(tok.text))
			}
			continue
		}
		colon := strings.IndexByte(tok.text, ':')
		if colon <= 0 {
			q.terms = append(q.terms, strings.ToLower(tok.text))
			continue
		}
		op := strings.ToLower(tok.text[:colon])
		val := tok.text[colon+1:]
		switch op {
		case "from":
			if v := strings.TrimSpace(val); v != "" {
				q.from = append(q.from, strings.ToLower(v))
			}
		case "to":
			if v := strings.TrimSpace(val); v != "" {
				q.to = append(q.to, strings.ToLower(v))
			}
		case "subject":
			if v := strings.TrimSpace(val); v != "" {
				q.subject = append(q.subject, strings.ToLower(v))
			}
		case "has":
			switch strings.ToLower(strings.TrimSpace(val)) {
			case "":
				// Ignore incomplete operator while the user is still typing.
			case "attachment", "attachments", "file", "files":
				q.hasAttachment = true
			default:
				q.terms = append(q.terms, strings.ToLower(tok.text))
			}
		case "is":
			switch strings.ToLower(strings.TrimSpace(val)) {
			case "":
				// Ignore incomplete operator while the user is still typing.
			case "unread":
				q.wantUnread = true
			case "read":
				q.wantRead = true
			case "starred":
				q.wantStarred = true
			default:
				q.terms = append(q.terms, strings.ToLower(tok.text))
			}
		default:
			q.terms = append(q.terms, strings.ToLower(tok.text))
		}
	}
	return q
}

func tokenizeSearchQuery(raw string) []searchToken {
	var tokens []searchToken
	runes := []rune(raw)
	n := len(runes)
	i := 0
	for i < n {
		for i < n && unicode.IsSpace(runes[i]) {
			i++
		}
		if i >= n {
			break
		}
		startsQuoted := runes[i] == '"'
		inQuote := false
		var b strings.Builder
		for i < n {
			r := runes[i]
			if !inQuote && unicode.IsSpace(r) {
				break
			}
			if r == '"' {
				inQuote = !inQuote
				i++
				continue
			}
			if inQuote && r == '\\' && i+1 < n && (runes[i+1] == '"' || runes[i+1] == '\\') {
				b.WriteRune(runes[i+1])
				i += 2
				continue
			}
			b.WriteRune(r)
			i++
		}
		tokens = append(tokens, searchToken{
			text:         b.String(),
			startsQuoted: startsQuoted,
		})
	}
	return tokens
}

// matchesSearchQuery reports whether m satisfies every operator and term in q.
func matchesSearchQuery(m Message, q searchQuery) bool {
	return matchesSearchQueryWithFTS(m, q, "")
}

// matchesSearchQueryWithFTS evaluates q against m. When m came from SQLite
// FTS5 using ftsSeed (which searches body_text even though cached summaries
// leave m.Body empty), a matching free-text seed term is not rejected solely
// because m.Body has not been loaded into memory.
func matchesSearchQueryWithFTS(m Message, q searchQuery, ftsSeed string) bool {
	if q.hasAttachment && !m.HasFiles && len(m.Attachments) == 0 {
		return false
	}
	if q.wantUnread && !m.Unread {
		return false
	}
	if q.wantRead && m.Unread {
		return false
	}
	if q.wantStarred && !m.Starred {
		return false
	}
	for _, f := range q.from {
		if !containsFold(m.FromName, f) && !containsFold(m.FromEmail, f) {
			return false
		}
	}
	for _, to := range q.to {
		if !matchesAnyFold(m.To, to) && !matchesAnyFold(m.Cc, to) {
			return false
		}
	}
	for _, subj := range q.subject {
		if !containsFold(m.Subject, subj) {
			return false
		}
	}
	for _, term := range q.terms {
		if ftsSeed != "" && term == ftsSeed && m.Body == "" {
			continue
		}
		if !containsFold(m.FromName, term) &&
			!containsFold(m.FromEmail, term) &&
			!containsFold(m.Subject, term) &&
			!containsFold(m.Preview, term) &&
			!containsFold(m.Body, term) {
			return false
		}
	}
	return true
}

func containsFold(s, lowerSub string) bool {
	return strings.Contains(strings.ToLower(s), lowerSub)
}

func matchesAnyFold(list []string, lowerSub string) bool {
	for _, item := range list {
		if containsFold(item, lowerSub) {
			return true
		}
	}
	return false
}
