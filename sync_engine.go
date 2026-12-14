package main

import (
	"context"
	"sort"
	"sync"
	"time"

	"ae-mail/internal/mail"
)

type folderSyncKey struct {
	accountID string
	folderID  string
}

type folderSyncCursor struct {
	uidValidity uint32
	maxUID      uint32
}

type syncTracker struct {
	mu      sync.Mutex
	cursors map[folderSyncKey]folderSyncCursor
}

func newSyncTracker() *syncTracker {
	return &syncTracker{
		cursors: make(map[folderSyncKey]folderSyncCursor),
	}
}

func (s *syncTracker) get(accountID, folderID string) folderSyncCursor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursors[folderSyncKey{accountID, folderID}]
}

func (s *syncTracker) set(accountID, folderID string, c folderSyncCursor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cursors[folderSyncKey{accountID, folderID}] = c
}

// syncFolderDelta performs an incremental IMAP sync using the connection pool
// and merges the delta with locally cached messages.
func (a *app) syncFolderDelta(ctx context.Context, acc Account, secret, folderID, remote string, limit int) ([]Message, int, error) {
	if a.syncTrack == nil {
		a.syncTrack = newSyncTracker()
	}
	cursor := a.syncTrack.get(acc.ID, folderID)

	var cached []Message
	if a.store != nil && cursor.uidValidity != 0 {
		sctx, scancel := context.WithTimeout(ctx, 4*time.Second)
		rows, err := a.store.Messages(sctx, acc.ID, folderID, limit)
		scancel()
		if err == nil {
			cached = make([]Message, 0, len(rows))
			for _, r := range rows {
				m := fromMailSummary(acc.ID, r.MessageSummary)
				m.Folder = folderID
				cached = append(cached, m)
			}
		}
	}

	knownUIDs := make([]uint32, 0, len(cached))
	for _, m := range cached {
		if m.UID != 0 {
			knownUIDs = append(knownUIDs, m.UID)
		}
	}

	var delta *mail.IncrementalSyncResult
	err := a.withIMAP(ctx, acc, secret, func(client *mail.Client) error {
		var syncErr error
		delta, syncErr = client.SyncFolderIncremental(ctx, remote, mail.FolderSyncState{
			UIDValidity: cursor.uidValidity,
			MaxUID:      cursor.maxUID,
			KnownUIDs:   knownUIDs,
		}, limit)
		return syncErr
	})
	if err != nil {
		return nil, 0, err
	}

	a.syncTrack.set(acc.ID, folderID, folderSyncCursor{
		uidValidity: delta.UIDValidity,
		maxUID:      delta.MaxUID,
	})

	if delta.Reset {
		out := make([]Message, 0, len(delta.Added))
		for _, s := range delta.Added {
			m := fromMailSummary(acc.ID, s)
			m.Folder = folderID
			out = append(out, m)
		}
		a.cacheSummaries(acc.ID, folderID, delta.Added)
		return out, len(delta.Added), nil
	}

	removed := make(map[uint32]bool, len(delta.RemovedUIDs))
	for _, uid := range delta.RemovedUIDs {
		removed[uid] = true
		if a.store != nil {
			sctx, scancel := context.WithTimeout(ctx, 3*time.Second)
			_ = a.store.DeleteMessage(sctx, acc.ID, folderID, uid)
			scancel()
		}
	}

	byUID := make(map[uint32]Message, len(cached)+len(delta.Added))
	for _, m := range cached {
		if removed[m.UID] {
			continue
		}
		if fl, ok := delta.FlagUpdates[m.UID]; ok {
			if m.Unread == fl.Seen && a.store != nil {
				sctx, scancel := context.WithTimeout(ctx, 3*time.Second)
				_ = a.store.SetSeen(sctx, acc.ID, folderID, m.UID, fl.Seen)
				scancel()
			}
			if m.Starred != fl.Flagged && a.store != nil {
				sctx, scancel := context.WithTimeout(ctx, 3*time.Second)
				_ = a.store.SetFlagged(sctx, acc.ID, folderID, m.UID, fl.Flagged)
				scancel()
			}
			m.Unread = !fl.Seen
			m.Starred = fl.Flagged
		}
		byUID[m.UID] = m
	}

	if len(delta.Added) > 0 {
		a.cacheSummaries(acc.ID, folderID, delta.Added)
		for _, s := range delta.Added {
			m := fromMailSummary(acc.ID, s)
			m.Folder = folderID
			byUID[m.UID] = m
		}
	}

	out := make([]Message, 0, len(byUID))
	for _, m := range byUID {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		return out[i].UID > out[j].UID
	})
	return out, len(delta.Added), nil
}
