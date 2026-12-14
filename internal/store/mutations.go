package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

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

func (s *Store) ensureMutationsTable(ctx context.Context) error {
	_, err := s.db.Execute(ctx, `
		CREATE TABLE IF NOT EXISTS mutations (
			id            TEXT PRIMARY KEY,
			account_id    TEXT NOT NULL,
			op            TEXT NOT NULL,
			folder        TEXT NOT NULL,
			target_folder TEXT NOT NULL DEFAULT '',
			uids_json     TEXT NOT NULL,
			flag          TEXT NOT NULL DEFAULT '',
			flag_value    INTEGER NOT NULL DEFAULT 0,
			attempts      INTEGER NOT NULL DEFAULT 0,
			last_error    TEXT NOT NULL DEFAULT '',
			next_attempt  INTEGER NOT NULL DEFAULT 0,
			created_at    INTEGER NOT NULL
		)
	`)
	return err
}

// EnqueueMutation persists a mailbox mutation so it survives restarts and offline periods.
func (s *Store) EnqueueMutation(ctx context.Context, m Mutation) error {
	if err := s.ensureMutationsTable(ctx); err != nil {
		return err
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	uidsJSON, err := json.Marshal(m.UIDs)
	if err != nil {
		return fmt.Errorf("store: marshal mutation uids: %w", err)
	}
	flagVal := int64(0)
	if m.FlagValue {
		flagVal = 1
	}
	_, err = s.db.Execute(ctx, `
		INSERT OR REPLACE INTO mutations
			(id, account_id, op, folder, target_folder, uids_json, flag, flag_value, attempts, last_error, next_attempt, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, m.ID, m.AccountID, m.Op, m.Folder, m.TargetFolder, string(uidsJSON), m.Flag, flagVal, int64(m.Attempts), m.LastError, m.NextAttempt.Unix(), m.CreatedAt.Unix())
	return err
}

// PendingMutations returns all queued mutations due at or before now.
func (s *Store) PendingMutations(ctx context.Context, now time.Time) ([]Mutation, error) {
	if err := s.ensureMutationsTable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, account_id, op, folder, target_folder, uids_json, flag, flag_value, attempts, last_error, next_attempt, created_at
		FROM mutations
		WHERE next_attempt <= ?
		ORDER BY created_at ASC
	`, now.Unix())
	if err != nil {
		return nil, err
	}
	out := make([]Mutation, 0, len(rows.Values))
	for _, r := range rows.Values {
		var uids []uint32
		_ = json.Unmarshal([]byte(asText(at(r, 5))), &uids)
		out = append(out, Mutation{
			ID:           asText(at(r, 0)),
			AccountID:    asText(at(r, 1)),
			Op:           asText(at(r, 2)),
			Folder:       asText(at(r, 3)),
			TargetFolder: asText(at(r, 4)),
			UIDs:         uids,
			Flag:         asText(at(r, 6)),
			FlagValue:    number(at(r, 7)) != 0,
			Attempts:     int(number(at(r, 8))),
			LastError:    asText(at(r, 9)),
			NextAttempt:  unixTime(number(at(r, 10))),
			CreatedAt:    unixTime(number(at(r, 11))),
		})
	}
	return out, nil
}

// MarkMutationFailed records a failed attempt and schedules the next retry.
func (s *Store) MarkMutationFailed(ctx context.Context, id string, attempts int, lastErr string, next time.Time) error {
	if err := s.ensureMutationsTable(ctx); err != nil {
		return err
	}
	_, err := s.db.Execute(ctx, `
		UPDATE mutations SET attempts = ?, last_error = ?, next_attempt = ? WHERE id = ?
	`, int64(attempts), lastErr, next.Unix(), id)
	return err
}

// RemoveMutation deletes a completed mutation from the queue.
func (s *Store) RemoveMutation(ctx context.Context, id string) error {
	if err := s.ensureMutationsTable(ctx); err != nil {
		return err
	}
	_, err := s.db.Execute(ctx, `DELETE FROM mutations WHERE id = ?`, id)
	return err
}
