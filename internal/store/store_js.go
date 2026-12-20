//go:build js

package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"ae-mail/internal/mail"
)

// Store is the browser's local cache. Browsers have no SQLite, so the same
// API is served from memory: mail, drafts and the outbox survive for the tab
// session, and nothing is written to disk.
type Store struct {
	mu        sync.Mutex
	dir       string
	folders   map[string][]Folder
	messages  map[msgKey]CachedMessage
	bodies    map[msgKey]bodyRow
	drafts    map[string]Draft
	outbox    map[string]OutboxItem
	snoozed   map[msgKey]SnoozeItem
	mutations map[string]Mutation
}

type msgKey struct {
	account string
	folder  string
	uid     uint32
}

type bodyRow struct {
	text string
	html string
}

func newMemoryStore() *Store {
	return &Store{
		folders:   make(map[string][]Folder),
		messages:  make(map[msgKey]CachedMessage),
		bodies:    make(map[msgKey]bodyRow),
		drafts:    make(map[string]Draft),
		outbox:    make(map[string]OutboxItem),
		snoozed:   make(map[msgKey]SnoozeItem),
		mutations: make(map[string]Mutation),
	}
}

// Open opens the browser cache; dir is only a label.
func Open(ctx context.Context, dir string) (*Store, error) {
	s := newMemoryStore()
	s.dir = dir
	return s, nil
}

// OpenMemory opens a throwaway cache.
func OpenMemory(ctx context.Context) (*Store, error) {
	return newMemoryStore(), nil
}

func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	return nil
}

func (s *Store) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

func (s *Store) FTS() bool { return true }

// ---------------------------------------------------------------------------
// Folders

func (s *Store) SaveFolders(ctx context.Context, accountID string, folders []Folder) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.folders[accountID] = append([]Folder(nil), folders...)
	return nil
}

func (s *Store) Folders(ctx context.Context, accountID string) ([]Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Folder(nil), s.folders[accountID]...), nil
}

// ---------------------------------------------------------------------------
// Messages

func (s *Store) SaveSummaries(ctx context.Context, accountID, folder string, messages []mail.MessageSummary) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, m := range messages {
		key := msgKey{accountID, folder, m.UID}
		cached := CachedMessage{AccountID: accountID, Folder: folder, MessageSummary: m, CachedAt: now}
		if _, ok := s.bodies[key]; ok {
			cached.HasBody = true
		}
		s.messages[key] = cached
	}
	return nil
}

func (s *Store) Messages(ctx context.Context, accountID, folder string, limit int) ([]CachedMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = 200
	}
	out := make([]CachedMessage, 0)
	for key, m := range s.messages {
		if accountID != "" && key.account != accountID {
			continue
		}
		switch folder {
		case "starred":
			if !m.Flagged {
				continue
			}
		case "all":
		case "":
			if key.folder != "inbox" {
				continue
			}
		default:
			if key.folder != folder {
				continue
			}
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		return out[i].UID > out[j].UID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) SaveBody(ctx context.Context, accountID, folder string, uid uint32, text, html string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := msgKey{accountID, folder, uid}
	s.bodies[key] = bodyRow{text: text, html: html}
	if m, ok := s.messages[key]; ok {
		m.Seen = true
		m.HasBody = true
		s.messages[key] = m
	}
	return nil
}

func (s *Store) Body(ctx context.Context, accountID, folder string, uid uint32) (text, html string, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, found := s.bodies[msgKey{accountID, folder, uid}]
	if !found {
		return "", "", false, nil
	}
	return row.text, row.html, true, nil
}

func (s *Store) SetSeen(ctx context.Context, accountID, folder string, uid uint32, seen bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := msgKey{accountID, folder, uid}
	if m, ok := s.messages[key]; ok {
		m.Seen = seen
		s.messages[key] = m
	}
	return nil
}

func (s *Store) SetFlagged(ctx context.Context, accountID, folder string, uid uint32, flagged bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := msgKey{accountID, folder, uid}
	if m, ok := s.messages[key]; ok {
		m.Flagged = flagged
		s.messages[key] = m
	}
	return nil
}

func (s *Store) DeleteMessage(ctx context.Context, accountID, folder string, uid uint32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := msgKey{accountID, folder, uid}
	delete(s.messages, key)
	delete(s.bodies, key)
	return nil
}

func (s *Store) EmptyFolder(ctx context.Context, accountID, folder string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.messages {
		if key.account == accountID && key.folder == folder {
			delete(s.messages, key)
			delete(s.bodies, key)
		}
	}
	return nil
}

func (s *Store) DeleteAccount(ctx context.Context, accountID string) error {
	if s == nil || accountID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.folders, accountID)
	for key := range s.messages {
		if key.account == accountID {
			delete(s.messages, key)
			delete(s.bodies, key)
		}
	}
	for key := range s.snoozed {
		if key.account == accountID {
			delete(s.snoozed, key)
		}
	}
	for id, d := range s.drafts {
		if d.AccountID == accountID {
			delete(s.drafts, id)
		}
	}
	for id, o := range s.outbox {
		if o.AccountID == accountID {
			delete(s.outbox, id)
		}
	}
	return nil
}

func (s *Store) MoveMessage(ctx context.Context, accountID, from string, uid uint32, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	oldKey := msgKey{accountID, from, uid}
	m, ok := s.messages[oldKey]
	if !ok {
		return nil
	}
	delete(s.messages, oldKey)
	newKey := msgKey{accountID, to, uid}
	m.Folder = to
	s.messages[newKey] = m
	if body, found := s.bodies[oldKey]; found {
		delete(s.bodies, oldKey)
		s.bodies[newKey] = body
	}
	return nil
}

func (s *Store) Search(ctx context.Context, accountID, query string, limit int) ([]CachedMessage, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 100
	}
	needle := strings.ToLower(query)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CachedMessage, 0)
	for key, m := range s.messages {
		if accountID != "" && key.account != accountID {
			continue
		}
		body := s.bodies[key]
		haystack := strings.ToLower(strings.Join([]string{
			m.Subject, m.From.Name, m.From.Email, m.Preview, body.text,
		}, "\n"))
		if strings.Contains(haystack, needle) {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) CountUnread(ctx context.Context, accountID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for key, m := range s.messages {
		if key.folder != "inbox" || m.Seen {
			continue
		}
		if accountID == "" || key.account == accountID {
			n++
		}
	}
	return n, nil
}

// ---------------------------------------------------------------------------
// Drafts

func (s *Store) SaveDraft(ctx context.Context, d Draft) error {
	if strings.TrimSpace(d.ID) == "" {
		return errors.New("store: draft has no ID")
	}
	if d.UpdatedAt.IsZero() {
		d.UpdatedAt = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drafts[d.ID] = d
	return nil
}

func (s *Store) Draft(ctx context.Context, id string) (Draft, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[id]
	return d, ok, nil
}

func (s *Store) Drafts(ctx context.Context, accountID string) ([]Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Draft, 0)
	for _, d := range s.drafts {
		if accountID == "" || d.AccountID == accountID {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (s *Store) DeleteDraft(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.drafts, id)
	return nil
}

// ---------------------------------------------------------------------------
// Outbox

func (s *Store) Enqueue(ctx context.Context, item OutboxItem) error {
	if strings.TrimSpace(item.ID) == "" {
		return errors.New("store: outbox item has no ID")
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	if item.NextAttempt.IsZero() {
		item.NextAttempt = item.CreatedAt
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outbox[item.ID] = item
	return nil
}

func (s *Store) Outbox(ctx context.Context) ([]OutboxItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]OutboxItem, 0, len(s.outbox))
	for _, item := range s.outbox {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].NextAttempt.Equal(out[j].NextAttempt) {
			return out[i].NextAttempt.Before(out[j].NextAttempt)
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (s *Store) MarkOutboxAttempt(ctx context.Context, id string, attempts int, lastError string, next time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if item, ok := s.outbox[id]; ok {
		item.Attempts = attempts
		item.LastError = lastError
		item.NextAttempt = next
		s.outbox[id] = item
	}
	return nil
}

func (s *Store) RemoveOutbox(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.outbox, id)
	return nil
}

// OutboxDir is unavailable in browsers: the outbox keeps no attachment files.
func (s *Store) OutboxDir(id string) (string, error) {
	return "", fmt.Errorf("store: the browser build keeps no outbox files")
}

// ---------------------------------------------------------------------------
// Snoozed

func (s *Store) SnoozeMessage(ctx context.Context, item SnoozeItem) error {
	if strings.TrimSpace(item.AccountID) == "" {
		return errors.New("store: snooze item has no account ID")
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	if item.WakeAt.IsZero() {
		item.WakeAt = item.CreatedAt
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snoozed[msgKey{item.AccountID, item.Folder, item.UID}] = item
	return nil
}

func (s *Store) UnsnoozeMessage(ctx context.Context, accountID, folder string, uid uint32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.snoozed, msgKey{accountID, folder, uid})
	return nil
}

func (s *Store) ListSnoozed(ctx context.Context, accountID string) ([]SnoozeItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SnoozeItem, 0)
	for _, item := range s.snoozed {
		if accountID == "" || item.AccountID == accountID {
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].WakeAt.Equal(out[j].WakeAt) {
			return out[i].WakeAt.Before(out[j].WakeAt)
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (s *Store) DueSnoozed(ctx context.Context, now time.Time) ([]SnoozeItem, error) {
	if now.IsZero() {
		now = time.Now()
	}
	all, _ := s.ListSnoozed(ctx, "")
	out := make([]SnoozeItem, 0)
	for _, item := range all {
		if !item.WakeAt.After(now) {
			out = append(out, item)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Mutations

func (s *Store) EnqueueMutation(ctx context.Context, m Mutation) error {
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mutations[m.ID] = m
	return nil
}

func (s *Store) PendingMutations(ctx context.Context, now time.Time) ([]Mutation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Mutation, 0)
	for _, m := range s.mutations {
		if !m.NextAttempt.After(now) {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *Store) MarkMutationFailed(ctx context.Context, id string, attempts int, lastErr string, next time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.mutations[id]; ok {
		m.Attempts = attempts
		m.LastError = lastErr
		m.NextAttempt = next
		s.mutations[id] = m
	}
	return nil
}

func (s *Store) RemoveMutation(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.mutations, id)
	return nil
}
