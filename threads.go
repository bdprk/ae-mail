package main

import (
	"sort"
	"strings"
	"time"
)

// conversation is the UI's grouping of messages that belong to one exchange.
// Messages are newest first; the first one is the row the list shows.
type conversation struct {
	Key      string
	Messages []Message
	Unread   int
}

// displayedMessages is what the list and the reading pane navigate: one row per
// conversation when conversation view is on, otherwise every message.
func (a *app) displayedMessages() []Message {
	if a.threadView {
		return a.threadedMessages()
	}
	return a.visibleMessages()
}

// threadedMessages collapses the visible messages into one row per
// conversation. The row carries the latest message and the thread counts.
func (a *app) threadedMessages() []Message {
	convs := buildConversations(a.visibleMessages())
	out := make([]Message, 0, len(convs))
	for _, conv := range convs {
		if len(conv.Messages) == 0 {
			continue
		}
		latest := conv.Messages[0]
		latest.ThreadCount = len(conv.Messages)
		latest.ThreadUnread = conv.Unread
		out = append(out, latest)
	}
	return out
}

// buildConversations groups messages by Message-ID, In-Reply-To and References,
// with a subject fallback for mail whose headers lost their thread. The result
// is newest conversation first.
func buildConversations(msgs []Message) []conversation {
	if len(msgs) == 0 {
		return nil
	}
	ordered := append([]Message(nil), msgs...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Date.Before(ordered[j].Date)
	})

	type group struct {
		key  string
		ids  map[string]bool
		msgs []Message
	}
	var groups []*group

	for _, msg := range ordered {
		keys := threadKeys(msg)
		var matches []*group
		for _, g := range groups {
			for _, key := range keys {
				if key != "" && g.ids[key] {
					matches = append(matches, g)
					break
				}
			}
		}
		var g *group
		if len(matches) == 0 {
			key := ""
			if len(keys) > 0 {
				key = keys[0]
			}
			if key == "" {
				key = "subject:" + msg.AccountID + ":" + normalizedSubject(msg.Subject)
			}
			g = &group{key: key, ids: map[string]bool{}}
			groups = append(groups, g)
		} else {
			g = matches[0]
			for _, other := range matches[1:] {
				if other == g {
					continue
				}
				for k := range other.ids {
					g.ids[k] = true
				}
				g.msgs = append(g.msgs, other.msgs...)
				for i := range groups {
					if groups[i] == other {
						groups = append(groups[:i], groups[i+1:]...)
						break
					}
				}
			}
		}
		for _, key := range keys {
			if key != "" {
				g.ids[key] = true
			}
		}
		g.msgs = append(g.msgs, msg)
	}

	out := make([]conversation, 0, len(groups))
	for _, g := range groups {
		sort.SliceStable(g.msgs, func(i, j int) bool {
			return g.msgs[i].Date.After(g.msgs[j].Date)
		})
		unread := 0
		for _, m := range g.msgs {
			if m.Unread {
				unread++
			}
		}
		out = append(out, conversation{Key: g.key, Messages: g.msgs, Unread: unread})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].Messages) == 0 || len(out[j].Messages) == 0 {
			return len(out[i].Messages) > len(out[j].Messages)
		}
		return out[i].Messages[0].Date.After(out[j].Messages[0].Date)
	})
	return out
}

// threadKeys returns every header value that can connect a message to its
// conversation, normalized for comparison.
func threadKeys(msg Message) []string {
	keys := make([]string, 0, len(msg.References)+3)
	add := func(s string) {
		s = normalizeThreadID(s)
		if s == "" {
			return
		}
		for _, existing := range keys {
			if existing == s {
				return
			}
		}
		keys = append(keys, s)
	}
	add(msg.ID)
	add(msg.InReplyTo)
	for _, ref := range msg.References {
		add(ref)
	}
	if len(msg.References) == 0 && strings.TrimSpace(msg.InReplyTo) == "" {
		if subject := normalizedSubject(msg.Subject); subject != "" {
			add("subject:" + msg.AccountID + ":" + subject)
		}
	}
	return keys
}

func normalizeThreadID(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "<")
	s = strings.TrimSuffix(s, ">")
	return strings.ToLower(strings.TrimSpace(s))
}

// normalizedSubject strips the reply/forward prefixes used by the common mail
// clients, so a thread without usable headers still groups together.
func normalizedSubject(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	for {
		trimmed := false
		for _, prefix := range []string{"re:", "fwd:", "fw:", "回复:", "答复:", "转发:", "转:"} {
			if strings.HasPrefix(s, prefix) {
				s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
				trimmed = true
			}
		}
		if !trimmed {
			break
		}
	}
	return s
}

// threadMessagesFor returns the conversation containing msg, newest first. It
// is used by the reading pane to offer the earlier messages of a thread.
func (a *app) threadMessagesFor(msg *Message) []Message {
	if msg == nil {
		return nil
	}
	for _, conv := range buildConversations(a.visibleMessages()) {
		for _, candidate := range conv.Messages {
			if candidate.ID == msg.ID {
				return conv.Messages
			}
		}
	}
	return []Message{*msg}
}

func latestThreadTime(msgs []Message) time.Time {
	if len(msgs) == 0 {
		return time.Time{}
	}
	return msgs[0].Date
}

// earlierThreadMessages returns every message in thread other than activeID,
// sorted chronologically (oldest first) for inline thread cards.
func earlierThreadMessages(thread []Message, activeID string) []Message {
	if len(thread) == 0 {
		return nil
	}
	out := make([]Message, 0, len(thread))
	for _, m := range thread {
		if activeID != "" && m.ID == activeID {
			continue
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Date.Before(out[j].Date)
	})
	return out
}

// threadCardPreview returns a single-line summary for a collapsed thread card,
// preferring Message.Preview and falling back to the first non-empty body line.
func threadCardPreview(m Message) string {
	if s := normalizeSingleLine(m.Preview); s != "" {
		return s
	}
	body := strings.ReplaceAll(m.Body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	for _, line := range strings.Split(body, "\n") {
		if s := normalizeSingleLine(line); s != "" {
			return s
		}
	}
	return ""
}

func normalizeSingleLine(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

// visibleThreadCards returns the earlier thread cards to display and the number
// of older messages hidden behind the expand toggle. When there are more than
// 3 earlier messages and expanded is false, only the most recent 2 are shown.
func visibleThreadCards(earlier []Message, expanded bool) ([]Message, int) {
	if len(earlier) <= 3 {
		return earlier, 0
	}
	hidden := len(earlier) - 2
	if expanded {
		return earlier, hidden
	}
	return earlier[len(earlier)-2:], hidden
}
