package mail

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/emersion/go-imap/v2"
)

// FolderSyncState describes what the local cache already holds for a folder.
type FolderSyncState struct {
	UIDValidity uint32
	MaxUID      uint32
	KnownUIDs   []uint32
}

// MessageFlags holds mutable IMAP flags synced incrementally.
type MessageFlags struct {
	Seen     bool
	Flagged  bool
	Answered bool
}

// IncrementalSyncResult contains only the delta between the server and local cache.
type IncrementalSyncResult struct {
	UIDValidity uint32
	MaxUID      uint32
	Reset       bool
	Added       []MessageSummary
	FlagUpdates map[uint32]MessageFlags
	RemovedUIDs []uint32
}

// SyncFolderIncremental fetches only newly arrived message summaries and lightweight
// flag deltas for already-cached UIDs. If UIDVALIDITY changed or no prior state exists,
// it performs a full window sync and sets Reset=true.
func (c *Client) SyncFolderIncremental(ctx context.Context, folder string, state FolderSyncState, limit int) (*IncrementalSyncResult, error) {
	if strings.TrimSpace(folder) == "" {
		return nil, fmt.Errorf("%w: folder name is empty", ErrInvalidAccount)
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}

	result := &IncrementalSyncResult{
		FlagUpdates: make(map[uint32]MessageFlags),
	}

	err := c.do(ctx, func() error {
		selected, err := c.conn.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
		if err != nil {
			return fmt.Errorf("mail: select folder %q: %w", folder, err)
		}
		result.UIDValidity = selected.UIDValidity
		if state.UIDValidity == 0 || selected.UIDValidity != state.UIDValidity {
			result.Reset = true
		}

		if selected.NumMessages == 0 {
			if !result.Reset && len(state.KnownUIDs) > 0 {
				result.RemovedUIDs = append(result.RemovedUIDs, state.KnownUIDs...)
			}
			return nil
		}

		start := uint32(1)
		if selected.NumMessages > uint32(limit) {
			start = selected.NumMessages - uint32(limit) + 1
		}
		var seqSet imap.SeqSet
		seqSet.AddRange(start, selected.NumMessages)

		fetchCmd := c.conn.Fetch(seqSet, &imap.FetchOptions{
			UID:   true,
			Flags: true,
		})
		knownSet := make(map[uint32]bool, len(state.KnownUIDs))
		if !result.Reset {
			for _, uid := range state.KnownUIDs {
				knownSet[uid] = true
			}
		}

		present := make(map[uint32]bool, limit)
		var newUIDs []imap.UID
		var maxUID uint32

		for {
			msg := fetchCmd.Next()
			if msg == nil {
				break
			}
			buf, collectErr := msg.Collect()
			if collectErr != nil {
				_ = fetchCmd.Close()
				return fmt.Errorf("mail: incremental fetch UID/FLAGS in %q: %w", folder, collectErr)
			}
			if buf.UID == 0 {
				continue
			}
			uid := uint32(buf.UID)
			present[uid] = true
			if uid > maxUID {
				maxUID = uid
			}
			if result.Reset || !knownSet[uid] {
				newUIDs = append(newUIDs, buf.UID)
			} else {
				result.FlagUpdates[uid] = MessageFlags{
					Seen:     hasFlag(buf.Flags, imap.FlagSeen),
					Flagged:  hasFlag(buf.Flags, imap.FlagFlagged),
					Answered: hasFlag(buf.Flags, imap.FlagAnswered),
				}
			}
		}
		if err := fetchCmd.Close(); err != nil {
			return fmt.Errorf("mail: incremental fetch UID/FLAGS in %q: %w", folder, err)
		}

		result.MaxUID = maxUID
		if !result.Reset {
			for uid := range knownSet {
				if !present[uid] {
					result.RemovedUIDs = append(result.RemovedUIDs, uid)
				}
			}
		}

		if len(newUIDs) > 0 {
			sort.Slice(newUIDs, func(i, j int) bool { return newUIDs[i] > newUIDs[j] })
			added, fetchErr := c.fetchSummaries(folder, newUIDs)
			if fetchErr != nil {
				return fetchErr
			}
			result.Added = added
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
