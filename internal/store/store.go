// Package store is AE Mail's local cache: folders, message headers, bodies,
// drafts and the outbox, kept in the SQLite that MyGo's plugin compiles in.
// It is the reason the app opens with mail on screen and searches offline.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo/plugins/sqlite"
)

// Store owns one SQLite database. It is safe to use from several goroutines;
// the plugin serializes statements on the connection.
type Store struct {
	db  *sqlite.DB
	dir string
	fts bool
}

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

// Open opens or creates the cache in dir, creating the directory.
func Open(ctx context.Context, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("store: create data directory: %w", err)
	}
	db, err := sqlite.Open(ctx, filepath.Join(dir, "ae-mail.db"), sqlite.OpenOptions{
		BusyTimeout: 5 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("store: open database: %w", err)
	}
	s := &Store{db: db, dir: dir}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// OpenMemory opens a throwaway cache, for tests.
func OpenMemory(ctx context.Context) (*Store, error) {
	db, err := sqlite.Open(ctx, ":memory:", sqlite.OpenOptions{})
	if err != nil {
		return nil, fmt.Errorf("store: open in-memory database: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Dir is the data directory the cache lives in.
func (s *Store) Dir() string { return s.dir }

// FTS reports whether full-text search is available (FTS5 with the trigram
// tokenizer, which handles Chinese without word spacing).
func (s *Store) FTS() bool { return s != nil && s.fts }

func (s *Store) migrate(ctx context.Context) error {
	// WAL keeps reads from blocking the sync writer. It returns a row, so it
	// goes through Query rather than Execute.
	if _, err := s.db.Query(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		return fmt.Errorf("store: enable WAL: %w", err)
	}
	for _, pragma := range []string{
		"PRAGMA synchronous = NORMAL",
		"PRAGMA temp_store = MEMORY",
	} {
		if _, err := s.db.Execute(ctx, pragma); err != nil {
			return fmt.Errorf("store: %s: %w", pragma, err)
		}
	}

	schema := []string{
		`CREATE TABLE IF NOT EXISTS folders (
			account_id TEXT NOT NULL,
			id TEXT NOT NULL,
			name TEXT NOT NULL,
			icon TEXT NOT NULL DEFAULT '',
			remote TEXT NOT NULL DEFAULT '',
			special TEXT NOT NULL DEFAULT '',
			unread INTEGER NOT NULL DEFAULT 0,
			total INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (account_id, id)
		)`,
		`CREATE TABLE IF NOT EXISTS messages (
			account_id TEXT NOT NULL,
			folder TEXT NOT NULL,
			uid INTEGER NOT NULL,
			message_id TEXT NOT NULL DEFAULT '',
			in_reply_to TEXT NOT NULL DEFAULT '',
			refs TEXT NOT NULL DEFAULT '',
			from_name TEXT NOT NULL DEFAULT '',
			from_email TEXT NOT NULL DEFAULT '',
			to_addrs TEXT NOT NULL DEFAULT '',
			cc_addrs TEXT NOT NULL DEFAULT '',
			subject TEXT NOT NULL DEFAULT '',
			preview TEXT NOT NULL DEFAULT '',
			date INTEGER NOT NULL DEFAULT 0,
			size INTEGER NOT NULL DEFAULT 0,
			seen INTEGER NOT NULL DEFAULT 0,
			flagged INTEGER NOT NULL DEFAULT 0,
			has_attachments INTEGER NOT NULL DEFAULT 0,
			body_text TEXT,
			body_html TEXT,
			cached_at INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (account_id, folder, uid)
		)`,
		`CREATE INDEX IF NOT EXISTS messages_folder_date
			ON messages (account_id, folder, date DESC, uid DESC)`,
		`CREATE INDEX IF NOT EXISTS messages_flagged
			ON messages (account_id, flagged, date DESC)`,
		`CREATE TABLE IF NOT EXISTS drafts (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL DEFAULT '',
			to_addrs TEXT NOT NULL DEFAULT '',
			cc_addrs TEXT NOT NULL DEFAULT '',
			bcc_addrs TEXT NOT NULL DEFAULT '',
			subject TEXT NOT NULL DEFAULT '',
			body TEXT NOT NULL DEFAULT '',
			in_reply_to TEXT NOT NULL DEFAULT '',
			refs TEXT NOT NULL DEFAULT '',
			attachments TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS drafts_account
			ON drafts (account_id, updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS outbox (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL DEFAULT '',
			payload TEXT NOT NULL DEFAULT '',
			attachments TEXT NOT NULL DEFAULT '',
			attempts INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			next_attempt INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS outbox_due
			ON outbox (next_attempt)`,
		`CREATE TABLE IF NOT EXISTS snoozed (
			account_id TEXT NOT NULL,
			folder TEXT NOT NULL,
			uid INTEGER NOT NULL,
			message_id TEXT NOT NULL,
			wake_at INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (account_id, folder, uid)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_snoozed_wake ON snoozed(wake_at)`,
	}
	for _, statement := range schema {
		if _, err := s.db.Execute(ctx, statement); err != nil {
			return fmt.Errorf("store: create schema: %w", err)
		}
	}

	// Full-text search. A failure here (an FTS5 build without trigram) is not
	// fatal: Search falls back to LIKE.
	ftsStatements := []string{
		`CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
			subject, sender, preview, body, tokenize = 'trigram'
		)`,
		`CREATE TRIGGER IF NOT EXISTS messages_fts_insert AFTER INSERT ON messages BEGIN
			INSERT INTO messages_fts (rowid, subject, sender, preview, body)
			VALUES (new.rowid, new.subject, new.from_name || ' ' || new.from_email,
				new.preview, coalesce(new.body_text, ''));
		END`,
		`CREATE TRIGGER IF NOT EXISTS messages_fts_update AFTER UPDATE ON messages BEGIN
			DELETE FROM messages_fts WHERE rowid = old.rowid;
			INSERT INTO messages_fts (rowid, subject, sender, preview, body)
			VALUES (new.rowid, new.subject, new.from_name || ' ' || new.from_email,
				new.preview, coalesce(new.body_text, ''));
		END`,
		`CREATE TRIGGER IF NOT EXISTS messages_fts_delete AFTER DELETE ON messages BEGIN
			DELETE FROM messages_fts WHERE rowid = old.rowid;
		END`,
	}
	s.fts = true
	for _, statement := range ftsStatements {
		if _, err := s.db.Execute(ctx, statement); err != nil {
			s.fts = false
			break
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Folders

// SaveFolders replaces the cached folder list of an account.
func (s *Store) SaveFolders(ctx context.Context, accountID string, folders []Folder) error {
	statements := make([]sqlite.Statement, 0, len(folders)+1)
	statements = append(statements, sqlite.Statement{
		SQL:  `DELETE FROM folders WHERE account_id = ?`,
		Args: []any{accountID},
	})
	for _, f := range folders {
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO folders (account_id, id, name, icon, remote, special, unread, total)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: []any{accountID, f.ID, f.Name, f.Icon, f.Remote, f.Special, f.Unread, f.Total},
		})
	}
	_, err := s.db.Transaction(ctx, statements)
	if err != nil {
		return fmt.Errorf("store: save folders: %w", err)
	}
	return nil
}

// Folders returns the cached folders of an account, in the order they were
// saved.
func (s *Store) Folders(ctx context.Context, accountID string) ([]Folder, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name, icon, remote, special, unread, total
		FROM folders WHERE account_id = ? ORDER BY rowid`, accountID)
	if err != nil {
		return nil, fmt.Errorf("store: load folders: %w", err)
	}
	out := make([]Folder, 0, len(rows.Values))
	for _, row := range rows.Values {
		if len(row) < 7 {
			continue
		}
		out = append(out, Folder{
			ID:      asText(row[0]),
			Name:    asText(row[1]),
			Icon:    asText(row[2]),
			Remote:  asText(row[3]),
			Special: asText(row[4]),
			Unread:  int(number(row[5])),
			Total:   int(number(row[6])),
		})
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Messages

// SaveSummaries stores headers, keeping any body already cached. The FTS
// triggers update the search index.
func (s *Store) SaveSummaries(ctx context.Context, accountID, folder string, messages []mail.MessageSummary) error {
	if len(messages) == 0 {
		return nil
	}
	now := time.Now().Unix()
	statements := make([]sqlite.Statement, 0, len(messages))
	for _, m := range messages {
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO messages (
					account_id, folder, uid, message_id, in_reply_to, refs,
					from_name, from_email, to_addrs, cc_addrs, subject, preview,
					date, size, seen, flagged, has_attachments, cached_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (account_id, folder, uid) DO UPDATE SET
					message_id = excluded.message_id,
					in_reply_to = excluded.in_reply_to,
					refs = excluded.refs,
					from_name = excluded.from_name,
					from_email = excluded.from_email,
					to_addrs = excluded.to_addrs,
					cc_addrs = excluded.cc_addrs,
					subject = excluded.subject,
					preview = excluded.preview,
					date = excluded.date,
					size = excluded.size,
					seen = excluded.seen,
					flagged = excluded.flagged,
					has_attachments = excluded.has_attachments,
					cached_at = excluded.cached_at`,
			Args: []any{
				accountID, folder, int64(m.UID), m.MessageID, m.InReplyTo,
				strings.Join(m.References, " "),
				m.From.Name, m.From.Email,
				encodeAddresses(m.To), encodeAddresses(m.Cc),
				m.Subject, m.Preview, m.Date.Unix(), int64(m.Size),
				boolInt(m.Seen), boolInt(m.Flagged), boolInt(m.HasAttachments), now,
			},
		})
	}
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return fmt.Errorf("store: save messages: %w", err)
	}
	return nil
}

// Messages returns the newest headers in a folder. An empty accountID means
// every account (the unified inbox). folder "starred" returns flagged mail
// from all folders, and "all" returns everything.
func (s *Store) Messages(ctx context.Context, accountID, folder string, limit int) ([]CachedMessage, error) {
	if limit <= 0 {
		limit = 200
	}
	query := `SELECT account_id, folder, uid, message_id, in_reply_to, refs,
			from_name, from_email, to_addrs, cc_addrs, subject, preview,
			date, size, seen, flagged, has_attachments,
			(body_text IS NOT NULL OR body_html IS NOT NULL), cached_at
		FROM messages
		WHERE (? = '' OR account_id = ?)`
	args := []any{accountID, accountID}
	switch folder {
	case "starred":
		query += ` AND flagged = 1`
	case "all":
		// no folder filter
	case "":
		query += ` AND folder = 'inbox'`
	default:
		query += ` AND folder = ?`
		args = append(args, folder)
	}
	query += ` ORDER BY date DESC, uid DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: load messages: %w", err)
	}
	return scanMessages(rows), nil
}

// SaveBody stores a fetched body and marks the message as read.
func (s *Store) SaveBody(ctx context.Context, accountID, folder string, uid uint32, text, html string) error {
	_, err := s.db.Execute(ctx, `UPDATE messages
		SET body_text = ?, body_html = ?, seen = 1, cached_at = ?
		WHERE account_id = ? AND folder = ? AND uid = ?`,
		text, html, time.Now().Unix(), accountID, folder, int64(uid))
	if err != nil {
		return fmt.Errorf("store: save body: %w", err)
	}
	return nil
}

// Body returns a cached body. ok is false when the body was never fetched.
func (s *Store) Body(ctx context.Context, accountID, folder string, uid uint32) (text, html string, ok bool, err error) {
	rows, err := s.db.Query(ctx, `SELECT body_text, body_html FROM messages
		WHERE account_id = ? AND folder = ? AND uid = ?`, accountID, folder, int64(uid))
	if err != nil {
		return "", "", false, fmt.Errorf("store: load body: %w", err)
	}
	if len(rows.Values) == 0 {
		return "", "", false, nil
	}
	row := rows.Values[0]
	if len(row) < 2 {
		return "", "", false, nil
	}
	if row[0] == nil && row[1] == nil {
		return "", "", false, nil
	}
	return asText(row[0]), asText(row[1]), true, nil
}

// SetSeen updates the read state.
func (s *Store) SetSeen(ctx context.Context, accountID, folder string, uid uint32, seen bool) error {
	_, err := s.db.Execute(ctx, `UPDATE messages SET seen = ?
		WHERE account_id = ? AND folder = ? AND uid = ?`,
		boolInt(seen), accountID, folder, int64(uid))
	if err != nil {
		return fmt.Errorf("store: set seen: %w", err)
	}
	return nil
}

// SetFlagged updates the star.
func (s *Store) SetFlagged(ctx context.Context, accountID, folder string, uid uint32, flagged bool) error {
	_, err := s.db.Execute(ctx, `UPDATE messages SET flagged = ?
		WHERE account_id = ? AND folder = ? AND uid = ?`,
		boolInt(flagged), accountID, folder, int64(uid))
	if err != nil {
		return fmt.Errorf("store: set flagged: %w", err)
	}
	return nil
}

// DeleteMessage removes a message from the cache.
func (s *Store) DeleteMessage(ctx context.Context, accountID, folder string, uid uint32) error {
	_, err := s.db.Execute(ctx, `DELETE FROM messages
		WHERE account_id = ? AND folder = ? AND uid = ?`, accountID, folder, int64(uid))
	if err != nil {
		return fmt.Errorf("store: delete message: %w", err)
	}
	return nil
}

// EmptyFolder removes every cached message of a folder, as emptying the
// trash does on the server.
func (s *Store) EmptyFolder(ctx context.Context, accountID, folder string) error {
	if s == nil {
		return nil
	}
	_, err := s.db.Execute(ctx, `DELETE FROM messages
		WHERE account_id = ? AND folder = ?`, accountID, folder)
	if err != nil {
		return fmt.Errorf("store: empty folder: %w", err)
	}
	return nil
}

// DeleteAccount forgets everything the cache knows about one account. Draft
// files under the cache directory are removed by the caller.
func (s *Store) DeleteAccount(ctx context.Context, accountID string) error {
	if s == nil || accountID == "" {
		return nil
	}
	for _, statement := range []string{
		`DELETE FROM messages WHERE account_id = ?`,
		`DELETE FROM folders WHERE account_id = ?`,
		`DELETE FROM drafts WHERE account_id = ?`,
		`DELETE FROM outbox WHERE account_id = ?`,
		`DELETE FROM snoozed WHERE account_id = ?`,
	} {
		if _, err := s.db.Execute(ctx, statement, accountID); err != nil {
			return fmt.Errorf("store: delete account: %w", err)
		}
	}
	return nil
}

// MoveMessage moves a message to another folder in the cache.
func (s *Store) MoveMessage(ctx context.Context, accountID, from string, uid uint32, to string) error {
	_, err := s.db.Execute(ctx, `UPDATE OR REPLACE messages SET folder = ?
		WHERE account_id = ? AND folder = ? AND uid = ?`, to, accountID, from, int64(uid))
	if err != nil {
		return fmt.Errorf("store: move message: %w", err)
	}
	return nil
}

// Search finds messages containing query in the subject, sender, preview or
// body. With FTS5 it matches substrings, so Chinese works without spaces.
func (s *Store) Search(ctx context.Context, accountID, query string, limit int) ([]CachedMessage, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 100
	}
	columns := `m.account_id, m.folder, m.uid, m.message_id, m.in_reply_to, m.refs,
		m.from_name, m.from_email, m.to_addrs, m.cc_addrs, m.subject, m.preview,
		m.date, m.size, m.seen, m.flagged, m.has_attachments,
		(m.body_text IS NOT NULL OR m.body_html IS NOT NULL), m.cached_at`

	if s.fts && utf8.RuneCountInString(query) >= 3 {
		phrase := `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
		rows, err := s.db.Query(ctx, `SELECT `+columns+`
			FROM messages_fts
			JOIN messages AS m ON m.rowid = messages_fts.rowid
			WHERE messages_fts MATCH ? AND (? = '' OR m.account_id = ?)
			ORDER BY rank LIMIT ?`, phrase, accountID, accountID, limit)
		if err == nil {
			return scanMessages(rows), nil
		}
		// A query the trigram tokenizer rejects falls back to LIKE.
	}

	like := "%" + query + "%"
	rows, err := s.db.Query(ctx, `SELECT `+columns+`
		FROM messages AS m
		WHERE (? = '' OR m.account_id = ?)
			AND (m.subject LIKE ? OR m.from_name LIKE ? OR m.from_email LIKE ?
				OR m.preview LIKE ? OR m.body_text LIKE ?)
		ORDER BY m.date DESC LIMIT ?`,
		accountID, accountID, like, like, like, like, like, limit)
	if err != nil {
		return nil, fmt.Errorf("store: search: %w", err)
	}
	return scanMessages(rows), nil
}

// CountUnread returns the number of unread inbox messages of an account, or of
// all accounts when accountID is empty.
func (s *Store) CountUnread(ctx context.Context, accountID string) (int, error) {
	rows, err := s.db.Query(ctx, `SELECT count(*) FROM messages
		WHERE folder = 'inbox' AND seen = 0 AND (? = '' OR account_id = ?)`,
		accountID, accountID)
	if err != nil {
		return 0, fmt.Errorf("store: count unread: %w", err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return int(number(rows.Values[0][0])), nil
}

// ---------------------------------------------------------------------------
// Drafts

// SaveDraft inserts or replaces a draft.
func (s *Store) SaveDraft(ctx context.Context, d Draft) error {
	if strings.TrimSpace(d.ID) == "" {
		return errors.New("store: draft has no ID")
	}
	updated := d.UpdatedAt
	if updated.IsZero() {
		updated = time.Now()
	}
	_, err := s.db.Execute(ctx, `INSERT INTO drafts (
			id, account_id, to_addrs, cc_addrs, bcc_addrs, subject, body,
			in_reply_to, refs, attachments, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			account_id = excluded.account_id,
			to_addrs = excluded.to_addrs,
			cc_addrs = excluded.cc_addrs,
			bcc_addrs = excluded.bcc_addrs,
			subject = excluded.subject,
			body = excluded.body,
			in_reply_to = excluded.in_reply_to,
			refs = excluded.refs,
			attachments = excluded.attachments,
			updated_at = excluded.updated_at`,
		d.ID, d.AccountID, d.To, d.Cc, d.Bcc, d.Subject, d.Body,
		strings.Join(d.InReplyTo, " "), strings.Join(d.References, " "),
		strings.Join(d.AttachmentPaths, "\n"), updated.Unix())
	if err != nil {
		return fmt.Errorf("store: save draft: %w", err)
	}
	return nil
}

// Draft returns one draft.
func (s *Store) Draft(ctx context.Context, id string) (Draft, bool, error) {
	rows, err := s.db.Query(ctx, `SELECT id, account_id, to_addrs, cc_addrs, bcc_addrs,
			subject, body, in_reply_to, refs, attachments, updated_at
		FROM drafts WHERE id = ?`, id)
	if err != nil {
		return Draft{}, false, fmt.Errorf("store: load draft: %w", err)
	}
	if len(rows.Values) == 0 {
		return Draft{}, false, nil
	}
	return scanDraft(rows.Values[0]), true, nil
}

// Drafts lists an account's drafts, newest first.
func (s *Store) Drafts(ctx context.Context, accountID string) ([]Draft, error) {
	rows, err := s.db.Query(ctx, `SELECT id, account_id, to_addrs, cc_addrs, bcc_addrs,
			subject, body, in_reply_to, refs, attachments, updated_at
		FROM drafts WHERE (? = '' OR account_id = ?)
		ORDER BY updated_at DESC`, accountID, accountID)
	if err != nil {
		return nil, fmt.Errorf("store: load drafts: %w", err)
	}
	out := make([]Draft, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, scanDraft(row))
	}
	return out, nil
}

// DeleteDraft removes a draft.
func (s *Store) DeleteDraft(ctx context.Context, id string) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM drafts WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete draft: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Outbox

// Enqueue stores a message for a later send.
func (s *Store) Enqueue(ctx context.Context, item OutboxItem) error {
	if strings.TrimSpace(item.ID) == "" {
		return errors.New("store: outbox item has no ID")
	}
	created := item.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	next := item.NextAttempt
	if next.IsZero() {
		next = created
	}
	_, err := s.db.Execute(ctx, `INSERT INTO outbox (
			id, account_id, payload, attachments, attempts, last_error,
			next_attempt, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			account_id = excluded.account_id,
			payload = excluded.payload,
			attachments = excluded.attachments,
			attempts = excluded.attempts,
			last_error = excluded.last_error,
			next_attempt = excluded.next_attempt`,
		item.ID, item.AccountID, item.Payload, strings.Join(item.AttachmentPaths, "\n"),
		item.Attempts, item.LastError, next.Unix(), created.Unix())
	if err != nil {
		return fmt.Errorf("store: enqueue: %w", err)
	}
	return nil
}

// Outbox returns queued messages, the earliest due first.
func (s *Store) Outbox(ctx context.Context) ([]OutboxItem, error) {
	rows, err := s.db.Query(ctx, `SELECT id, account_id, payload, attachments,
			attempts, last_error, next_attempt, created_at
		FROM outbox ORDER BY next_attempt, created_at`)
	if err != nil {
		return nil, fmt.Errorf("store: load outbox: %w", err)
	}
	out := make([]OutboxItem, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, OutboxItem{
			ID:              asText(at(row, 0)),
			AccountID:       asText(at(row, 1)),
			Payload:         asText(at(row, 2)),
			AttachmentPaths: splitLines(asText(at(row, 3))),
			Attempts:        int(number(at(row, 4))),
			LastError:       asText(at(row, 5)),
			NextAttempt:     unixTime(number(at(row, 6))),
			CreatedAt:       unixTime(number(at(row, 7))),
		})
	}
	return out, nil
}

// MarkOutboxAttempt records a failed attempt and when to try again.
func (s *Store) MarkOutboxAttempt(ctx context.Context, id string, attempts int, lastError string, next time.Time) error {
	_, err := s.db.Execute(ctx, `UPDATE outbox SET attempts = ?, last_error = ?, next_attempt = ?
		WHERE id = ?`, attempts, lastError, next.Unix(), id)
	if err != nil {
		return fmt.Errorf("store: update outbox: %w", err)
	}
	return nil
}

// RemoveOutbox drops a sent or abandoned item.
func (s *Store) RemoveOutbox(ctx context.Context, id string) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM outbox WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: remove outbox item: %w", err)
	}
	return nil
}

// OutboxDir returns a directory for an item's attachment copies, creating it.
func (s *Store) OutboxDir(id string) (string, error) {
	if !safeName(id) {
		return "", errors.New("store: outbox ID has unsafe characters")
	}
	dir := filepath.Join(s.dir, "outbox", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("store: create outbox directory: %w", err)
	}
	return dir, nil
}

// ---------------------------------------------------------------------------
// Snoozed

// SnoozeMessage records or updates a snooze reminder for a message.
func (s *Store) SnoozeMessage(ctx context.Context, item SnoozeItem) error {
	if strings.TrimSpace(item.AccountID) == "" {
		return errors.New("store: snooze item has no account ID")
	}
	created := item.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	wake := item.WakeAt
	if wake.IsZero() {
		wake = created
	}
	_, err := s.db.Execute(ctx, `INSERT INTO snoozed (
			account_id, folder, uid, message_id, wake_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (account_id, folder, uid) DO UPDATE SET
			message_id = excluded.message_id,
			wake_at = excluded.wake_at,
			created_at = excluded.created_at`,
		item.AccountID, item.Folder, int64(item.UID), item.MessageID,
		wake.Unix(), created.Unix())
	if err != nil {
		return fmt.Errorf("store: snooze message: %w", err)
	}
	return nil
}

// UnsnoozeMessage removes a snooze reminder for a message.
func (s *Store) UnsnoozeMessage(ctx context.Context, accountID, folder string, uid uint32) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM snoozed
		WHERE account_id = ? AND folder = ? AND uid = ?`,
		accountID, folder, int64(uid)); err != nil {
		return fmt.Errorf("store: unsnooze message: %w", err)
	}
	return nil
}

// ListSnoozed returns snoozed messages for accountID, or all accounts when
// accountID is empty, ordered earliest wake time first.
func (s *Store) ListSnoozed(ctx context.Context, accountID string) ([]SnoozeItem, error) {
	rows, err := s.db.Query(ctx, `SELECT account_id, folder, uid, message_id, wake_at, created_at
		FROM snoozed
		WHERE (? = '' OR account_id = ?)
		ORDER BY wake_at ASC, created_at ASC`, accountID, accountID)
	if err != nil {
		return nil, fmt.Errorf("store: list snoozed: %w", err)
	}
	return scanSnoozeItems(rows), nil
}

// DueSnoozed returns snoozed messages whose wake_at is at or before now.
func (s *Store) DueSnoozed(ctx context.Context, now time.Time) ([]SnoozeItem, error) {
	if now.IsZero() {
		now = time.Now()
	}
	rows, err := s.db.Query(ctx, `SELECT account_id, folder, uid, message_id, wake_at, created_at
		FROM snoozed
		WHERE wake_at <= ?
		ORDER BY wake_at ASC, created_at ASC`, now.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: due snoozed: %w", err)
	}
	return scanSnoozeItems(rows), nil
}

func scanSnoozeItems(rows sqlite.Rows) []SnoozeItem {
	out := make([]SnoozeItem, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, SnoozeItem{
			AccountID: asText(at(row, 0)),
			Folder:    asText(at(row, 1)),
			UID:       uint32(number(at(row, 2))),
			MessageID: asText(at(row, 3)),
			WakeAt:    unixTime(number(at(row, 4))),
			CreatedAt: unixTime(number(at(row, 5))),
		})
	}
	return out
}

// ---------------------------------------------------------------------------
// Scan helpers

func scanMessages(rows sqlite.Rows) []CachedMessage {
	out := make([]CachedMessage, 0, len(rows.Values))
	for _, row := range rows.Values {
		if len(row) < 19 {
			continue
		}
		m := CachedMessage{
			AccountID: asText(row[0]),
			Folder:    asText(row[1]),
			MessageSummary: mail.MessageSummary{
				UID:       uint32(number(row[2])),
				MessageID: asText(row[3]),
				InReplyTo: asText(row[4]),
				From: mail.Address{
					Name:  asText(row[6]),
					Email: asText(row[7]),
				},
				To:             decodeAddresses(asText(row[8])),
				Cc:             decodeAddresses(asText(row[9])),
				Subject:        asText(row[10]),
				Preview:        asText(row[11]),
				Date:           unixTime(number(row[12])),
				Size:           uint32(number(row[13])),
				Seen:           number(row[14]) != 0,
				Flagged:        number(row[15]) != 0,
				HasAttachments: number(row[16]) != 0,
			},
			HasBody:  number(row[17]) != 0,
			CachedAt: unixTime(number(row[18])),
		}
		m.References = splitFields(asText(row[5]))
		out = append(out, m)
	}
	return out
}

func scanDraft(row []any) Draft {
	return Draft{
		ID:              asText(at(row, 0)),
		AccountID:       asText(at(row, 1)),
		To:              asText(at(row, 2)),
		Cc:              asText(at(row, 3)),
		Bcc:             asText(at(row, 4)),
		Subject:         asText(at(row, 5)),
		Body:            asText(at(row, 6)),
		InReplyTo:       splitFields(asText(at(row, 7))),
		References:      splitFields(asText(at(row, 8))),
		AttachmentPaths: splitLines(asText(at(row, 9))),
		UpdatedAt:       unixTime(number(at(row, 10))),
	}
}

func encodeAddresses(addresses []mail.Address) string {
	if len(addresses) == 0 {
		return ""
	}
	type plain struct {
		Name  string `json:"n,omitempty"`
		Email string `json:"e"`
	}
	list := make([]plain, 0, len(addresses))
	for _, a := range addresses {
		list = append(list, plain{Name: a.Name, Email: a.Email})
	}
	data, err := json.Marshal(list)
	if err != nil {
		return ""
	}
	return string(data)
}

func decodeAddresses(s string) []mail.Address {
	if s == "" {
		return nil
	}
	var list []struct {
		Name  string `json:"n"`
		Email string `json:"e"`
	}
	if err := json.Unmarshal([]byte(s), &list); err != nil {
		return nil
	}
	out := make([]mail.Address, 0, len(list))
	for _, item := range list {
		out = append(out, mail.Address{Name: item.Name, Email: item.Email})
	}
	return out
}

func at(row []any, i int) any {
	if i < len(row) {
		return row[i]
	}
	return nil
}

func asText(v any) string {
	switch value := v.(type) {
	case string:
		return value
	case []byte:
		return string(value)
	case nil:
		return ""
	default:
		return fmt.Sprint(value)
	}
}

func number(v any) int64 {
	switch value := v.(type) {
	case int64:
		return value
	case float64:
		return int64(value)
	case []byte:
		var n int64
		_, _ = fmt.Sscan(string(value), &n)
		return n
	case string:
		var n int64
		_, _ = fmt.Sscan(value, &n)
		return n
	}
	return 0
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func unixTime(seconds int64) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}

func splitFields(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.Fields(s)
}

func splitLines(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// safeName reports whether id can be used as one path element.
func safeName(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	return !strings.ContainsAny(id, `/\:*?"<>|`+"\x00")
}
