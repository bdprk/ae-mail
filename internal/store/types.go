// Package store is AE Mail's local cache: folders, message headers, bodies,
// drafts and the outbox. On the desktop it is a SQLite database; in browsers,
// where no native SQLite exists, the same API is served from memory.
package store

import (
	"time"

	"ae-mail/internal/mail"
)

// Folder is a folder as the cache keeps it. Names are the app's logical folder
// IDs (inbox, sent, ...), and Remote is the server's name.
type Folder struct {
	ID      string
	Name    string
	Icon    string
	Remote  string
	Special string
	Unread  int
	Total   int
}

// CachedMessage is a header in the cache, with the folder it came from.
type CachedMessage struct {
	AccountID string
	Folder    string
	mail.MessageSummary
	HasBody  bool
	CachedAt time.Time
}

// Draft is a compose window saved before sending. Address headers stay as the
// user typed them.
type Draft struct {
	ID              string
	AccountID       string
	To              string
	Cc              string
	Bcc             string
	Subject         string
	Body            string
	InReplyTo       []string
	References      []string
	AttachmentPaths []string
	UpdatedAt       time.Time
}

// OutboxItem is a message queued for a later send attempt. Payload is the
// JSON the caller stores; the store does not interpret it.
type OutboxItem struct {
	ID              string
	AccountID       string
	Payload         string
	AttachmentPaths []string
	Attempts        int
	LastError       string
	NextAttempt     time.Time
	CreatedAt       time.Time
}

// SnoozeItem records a message hidden from the inbox until WakeAt.
type SnoozeItem struct {
	AccountID string
	Folder    string
	UID       uint32
	MessageID string
	WakeAt    time.Time
	CreatedAt time.Time
}

// Mutation represents a persisted offline mailbox mutation waiting to be synced.
type Mutation struct {
	ID           string
	AccountID    string
	Op           string // "move", "delete", "flag"
	Folder       string
	TargetFolder string
	UIDs         []uint32
	Flag         string
	FlagValue    bool
	Attempts     int
	LastError    string
	NextAttempt  time.Time
	CreatedAt    time.Time
}
