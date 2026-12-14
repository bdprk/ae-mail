package mail

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

const defaultDialTimeout = 30 * time.Second

func tlsConfigForHost(host string) *tls.Config {
	return &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
	}
}

// Client is an authenticated IMAP client. It serializes commands so folder
// selection is never changed underneath another operation.
type Client struct {
	account Account
	conn    *imapclient.Client
	caps    imap.CapSet

	mu     sync.Mutex
	closed bool
}

// Account returns the account used by this client.
func (c *Client) Account() Account {
	return c.account
}

// Close logs out and closes the connection.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	if c.conn == nil {
		return nil
	}
	_ = c.conn.Logout().Wait()
	return c.conn.Close()
}

// ListFolders lists selectable folders with unread/total counts and special
// use roles. It uses LIST SPECIAL-USE/LIST-STATUS when the server supports
// them, then falls back to per-folder STATUS and name heuristics.
func (c *Client) ListFolders(ctx context.Context) ([]Folder, error) {
	var folders []Folder
	err := c.do(ctx, func() error {
		options, extended := c.listOptions()
		data, listErr := c.conn.List("", "*", options).Collect()
		if listErr != nil && extended {
			// Some servers advertise the extension but reject the extended
			// LIST syntax. Retry with the plain form.
			options = nil
			data, listErr = c.conn.List("", "*", nil).Collect()
		}
		if listErr != nil {
			return fmt.Errorf("mail: list folders: %w", listErr)
		}

		missingStatus := make(map[string]bool)
		for _, entry := range data {
			if entry == nil {
				continue
			}
			if hasMailboxAttr(entry.Attrs, imap.MailboxAttrNoSelect) || hasMailboxAttr(entry.Attrs, imap.MailboxAttrNonExistent) {
				continue
			}
			folder := Folder{
				Name:       entry.Mailbox,
				Delimiter:  delimiterString(entry.Delim),
				SpecialUse: specialUseFromAttrs(entry.Attrs),
			}
			if folder.SpecialUse == "" {
				folder.SpecialUse = specialUseFromName(entry.Mailbox, folder.Delimiter)
			}
			if entry.Status != nil {
				applyStatus(&folder, entry.Status)
			} else {
				missingStatus[entry.Mailbox] = true
			}
			folders = append(folders, folder)
		}

		if len(missingStatus) > 0 {
			for i := range folders {
				if !missingStatus[folders[i].Name] {
					continue
				}
				status, statusErr := c.conn.Status(folders[i].Name, &imap.StatusOptions{
					NumMessages: true,
					NumUnseen:   true,
					UIDNext:     true,
					UIDValidity: true,
				}).Wait()
				if statusErr == nil && status != nil {
					applyStatus(&folders[i], status)
				}
			}
		}

		sortFolders(folders)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return folders, nil
}

func (c *Client) listOptions() (*imap.ListOptions, bool) {
	caps := c.caps
	if caps == nil {
		caps = c.conn.Caps()
	}
	extended := caps.Has(imap.CapListExtended) || caps.Has(imap.CapIMAP4rev2)
	if !extended {
		return nil, false
	}
	options := &imap.ListOptions{}
	if caps.Has(imap.CapSpecialUse) || caps.Has(imap.CapIMAP4rev2) {
		// RETURN (SPECIAL-USE) annotates ordinary folders as well; the
		// SELECT SPECIAL-USE qualifier would hide non-special folders.
		options.ReturnSpecialUse = true
	}
	if caps.Has(imap.CapListStatus) || caps.Has(imap.CapIMAP4rev2) {
		options.ReturnStatus = &imap.StatusOptions{
			NumMessages: true,
			NumUnseen:   true,
			UIDNext:     true,
			UIDValidity: true,
		}
	}
	return options, true
}

// SyncFolder returns the newest messages in a folder, newest first. A preview
// is fetched with a small BODY.PEEK partial request.
func (c *Client) SyncFolder(ctx context.Context, folder string, limit int) ([]MessageSummary, error) {
	if strings.TrimSpace(folder) == "" {
		return nil, fmt.Errorf("%w: folder name is empty", ErrInvalidAccount)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	var summaries []MessageSummary
	err := c.do(ctx, func() error {
		selected, err := c.conn.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
		if err != nil {
			return fmt.Errorf("mail: select folder %q: %w", folder, err)
		}
		if selected.NumMessages == 0 {
			return nil
		}

		start := uint32(1)
		if selected.NumMessages > uint32(limit) {
			start = selected.NumMessages - uint32(limit) + 1
		}
		var sequenceSet imap.SeqSet
		sequenceSet.AddRange(start, selected.NumMessages)

		uidCommand := c.conn.Fetch(sequenceSet, &imap.FetchOptions{UID: true})
		var uids []imap.UID
		for {
			message := uidCommand.Next()
			if message == nil {
				break
			}
			buffer, collectErr := message.Collect()
			if collectErr != nil {
				_ = uidCommand.Close()
				return fmt.Errorf("mail: fetch message UIDs in %q: %w", folder, collectErr)
			}
			if buffer.UID != 0 {
				uids = append(uids, buffer.UID)
			}
		}
		if err := uidCommand.Close(); err != nil {
			return fmt.Errorf("mail: fetch message UIDs in %q: %w", folder, err)
		}
		if len(uids) == 0 {
			return nil
		}
		sort.Slice(uids, func(i, j int) bool { return uids[i] > uids[j] })
		var fetchErr error
		summaries, fetchErr = c.fetchSummaries(folder, uids)
		return fetchErr
	})
	if err != nil {
		return nil, err
	}
	return summaries, nil
}

// SearchCriteria defines server-side IMAP UID SEARCH filters.
type SearchCriteria struct {
	Text        string
	From        string
	To          string
	Subject     string
	UnreadOnly  bool
	ReadOnly    bool
	FlaggedOnly bool
}

// SearchFolder searches a folder on the IMAP server via UID SEARCH, sorts
// matching UIDs newest-first, and fetches only the requested [offset, offset+limit)
// page of message summaries.
func (c *Client) SearchFolder(ctx context.Context, folder string, criteria SearchCriteria, limit, offset int) ([]MessageSummary, bool, error) {
	if strings.TrimSpace(folder) == "" {
		return nil, false, fmt.Errorf("%w: folder name is empty", ErrInvalidAccount)
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	if criteria.UnreadOnly && criteria.ReadOnly {
		return nil, false, nil
	}

	imapCriteria := buildIMAPSearchCriteria(criteria)
	var (
		summaries []MessageSummary
		hasMore   bool
	)
	err := c.do(ctx, func() error {
		selected, err := c.conn.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
		if err != nil {
			return fmt.Errorf("mail: select folder %q: %w", folder, err)
		}
		if selected.NumMessages == 0 {
			return nil
		}

		data, searchErr := c.conn.UIDSearch(&imapCriteria, nil).Wait()
		if searchErr != nil && isCharsetSearchError(searchErr) && !imapCriteriaIsASCII(&imapCriteria) {
			// Some IMAP4rev1 servers reject SEARCH CHARSET UTF-8 with BADCHARSET;
			// degrade to any remaining US-ASCII/flag criteria before failing.
			fallback := asciiFallbackIMAPCriteria(&imapCriteria)
			if hasEffectiveIMAPCriteria(&fallback) {
				data, searchErr = c.conn.UIDSearch(&fallback, nil).Wait()
			}
		}
		if searchErr != nil {
			return fmt.Errorf("mail: search folder %q: %w", folder, searchErr)
		}
		if data == nil {
			return nil
		}

		uids := data.AllUIDs()
		if len(uids) == 0 {
			return nil
		}
		sort.Slice(uids, func(i, j int) bool { return uids[i] > uids[j] })

		if offset >= len(uids) {
			return nil
		}
		end := offset + limit
		if end > len(uids) {
			end = len(uids)
		}
		hasMore = end < len(uids)

		var fetchErr error
		summaries, fetchErr = c.fetchSummaries(folder, uids[offset:end])
		return fetchErr
	})
	if err != nil {
		return nil, false, err
	}
	return summaries, hasMore, nil
}

func buildIMAPSearchCriteria(criteria SearchCriteria) imap.SearchCriteria {
	var out imap.SearchCriteria
	for _, token := range strings.Fields(criteria.Text) {
		out.Text = append(out.Text, token)
	}
	if from := strings.TrimSpace(criteria.From); from != "" {
		out.Header = append(out.Header, imap.SearchCriteriaHeaderField{Key: "From", Value: from})
	}
	if to := strings.TrimSpace(criteria.To); to != "" {
		out.Header = append(out.Header, imap.SearchCriteriaHeaderField{Key: "To", Value: to})
	}
	if subject := strings.TrimSpace(criteria.Subject); subject != "" {
		out.Header = append(out.Header, imap.SearchCriteriaHeaderField{Key: "Subject", Value: subject})
	}
	if criteria.UnreadOnly {
		out.NotFlag = append(out.NotFlag, imap.FlagSeen)
	}
	if criteria.ReadOnly {
		out.Flag = append(out.Flag, imap.FlagSeen)
	}
	if criteria.FlaggedOnly {
		out.Flag = append(out.Flag, imap.FlagFlagged)
	}
	return out
}

func isCharsetSearchError(err error) bool {
	if err == nil {
		return false
	}
	var imapErr *imap.Error
	if errors.As(err, &imapErr) {
		if imapErr.Code == imap.ResponseCodeBadCharset {
			return true
		}
		upperText := strings.ToUpper(imapErr.Text)
		if strings.Contains(upperText, "BADCHARSET") || strings.Contains(upperText, "CHARSET") {
			return true
		}
	}
	upper := strings.ToUpper(err.Error())
	return strings.Contains(upper, "BADCHARSET") || strings.Contains(upper, "CHARSET")
}

func imapCriteriaIsASCII(c *imap.SearchCriteria) bool {
	for _, s := range c.Text {
		if !isASCIIString(s) {
			return false
		}
	}
	for _, kv := range c.Header {
		if !isASCIIString(kv.Key) || !isASCIIString(kv.Value) {
			return false
		}
	}
	return true
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 0x7f {
			return false
		}
	}
	return true
}

func asciiOnlyString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x7f {
			b.WriteByte(s[i])
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func asciiFallbackIMAPCriteria(c *imap.SearchCriteria) imap.SearchCriteria {
	out := imap.SearchCriteria{
		Flag:    append([]imap.Flag(nil), c.Flag...),
		NotFlag: append([]imap.Flag(nil), c.NotFlag...),
	}
	for _, s := range c.Text {
		if ascii := asciiOnlyString(s); ascii != "" {
			out.Text = append(out.Text, strings.Fields(ascii)...)
		}
	}
	for _, kv := range c.Header {
		if ascii := asciiOnlyString(kv.Value); ascii != "" {
			out.Header = append(out.Header, imap.SearchCriteriaHeaderField{
				Key:   kv.Key,
				Value: ascii,
			})
		}
	}
	return out
}

func hasEffectiveIMAPCriteria(c *imap.SearchCriteria) bool {
	return len(c.Text) > 0 || len(c.Header) > 0 || len(c.Flag) > 0 || len(c.NotFlag) > 0
}

// fetchSummaries fetches headers, flags, body structure and text previews for
// uids in the exact order given. The caller must hold c.mu via c.do and have
// selected folder.
func (c *Client) fetchSummaries(folder string, uids []imap.UID) ([]MessageSummary, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	var uidSet imap.UIDSet
	for _, uid := range uids {
		uidSet.AddNum(uid)
	}

	referencesSection := &imap.FetchItemBodySection{
		Specifier:    imap.PartSpecifierHeader,
		HeaderFields: []string{"References"},
		Peek:         true,
	}
	fetchOptions := &imap.FetchOptions{
		UID:           true,
		Envelope:      true,
		Flags:         true,
		InternalDate:  true,
		RFC822Size:    true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
		BodySection:   []*imap.FetchItemBodySection{referencesSection},
	}
	buffers, fetchErr := c.conn.Fetch(uidSet, fetchOptions).Collect()
	if fetchErr != nil {
		return nil, fmt.Errorf("mail: fetch messages in %q: %w", folder, fetchErr)
	}
	byUID := make(map[imap.UID]*imapclient.FetchMessageBuffer, len(buffers))
	for _, buffer := range buffers {
		if buffer != nil {
			byUID[buffer.UID] = buffer
		}
	}

	summaries := make([]MessageSummary, 0, len(uids))
	bodyStructures := make(map[uint32]imap.BodyStructure, len(uids))
	for _, uid := range uids {
		buffer := byUID[uid]
		if buffer == nil {
			continue
		}
		summary := summaryFromFetchBuffer(buffer)
		if references := parseReferencesHeader(buffer.FindBodySection(referencesSection)); len(references) > 0 {
			summary.References = references
		}
		summaries = append(summaries, summary)
		bodyStructures[summary.UID] = buffer.BodyStructure
	}

	// Previews are small BODY.PEEK fetches, but they used to run one command
	// per message. Every command costs a round trip, so a 90-message inbox
	// spent well over a minute on them and blew the sync deadline. Group the
	// messages by the body part that feeds their preview and fetch each group
	// in one command: an inbox usually collapses to a handful of requests.
	type previewTarget struct {
		uid    imap.UID
		isHTML bool
	}
	type previewGroup struct {
		part    *bodyPart
		targets []previewTarget
	}
	groups := make(map[string]*previewGroup)
	groupOrder := make([]string, 0, 4)
	indexByUID := make(map[imap.UID]int, len(summaries))
	for i := range summaries {
		indexByUID[imap.UID(summaries[i].UID)] = i
		part, isHTML := previewPart(bodyStructures[summaries[i].UID])
		if part == nil {
			continue
		}
		key := previewPartKey(part.Path)
		group := groups[key]
		if group == nil {
			group = &previewGroup{part: part}
			groups[key] = group
			groupOrder = append(groupOrder, key)
		}
		group.targets = append(group.targets, previewTarget{uid: imap.UID(summaries[i].UID), isHTML: isHTML})
	}
	for _, key := range groupOrder {
		group := groups[key]
		var set imap.UIDSet
		for _, target := range group.targets {
			set.AddNum(target.uid)
		}
		section := &imap.FetchItemBodySection{
			Part:    group.part.Path,
			Partial: &imap.SectionPartial{Offset: 0, Size: previewFetchBytes},
			Peek:    true,
		}
		if len(group.part.Path) == 0 {
			section.Specifier = imap.PartSpecifierText
		}
		buffers, err := c.conn.Fetch(set, &imap.FetchOptions{
			UID:         true,
			BodySection: []*imap.FetchItemBodySection{section},
		}).Collect()
		if err != nil {
			// Previews are a nicety; the rest of the list is still useful.
			continue
		}
		previews := make(map[imap.UID][]byte, len(buffers))
		for _, buffer := range buffers {
			if buffer == nil {
				continue
			}
			if data := buffer.FindBodySection(section); len(data) > 0 {
				previews[buffer.UID] = data
			}
		}
		for _, target := range group.targets {
			data := previews[target.uid]
			if len(data) == 0 {
				continue
			}
			summaries[indexByUID[target.uid]].Preview = previewText(data, group.part, target.isHTML)
		}
	}
	return summaries, nil
}

// previewPartKey identifies the body part a preview comes from. Messages that
// share a key can share one fetch command.
func previewPartKey(path []int) string {
	if len(path) == 0 {
		return "TEXT"
	}
	var key strings.Builder
	for i, part := range path {
		if i > 0 {
			key.WriteByte('.')
		}
		key.WriteString(strconv.Itoa(part))
	}
	return key.String()
}

// FetchMessage fetches and parses a full message. When markSeen is true the
// server-side \Seen flag is set as a side effect of the BODY fetch.
func (c *Client) FetchMessage(ctx context.Context, folder string, uid uint32, markSeen bool) (*Message, error) {
	if strings.TrimSpace(folder) == "" {
		return nil, fmt.Errorf("%w: folder name is empty", ErrInvalidAccount)
	}
	var message *Message
	err := c.do(ctx, func() error {
		options := &imap.SelectOptions{ReadOnly: !markSeen}
		if _, err := c.conn.Select(folder, options).Wait(); err != nil {
			return fmt.Errorf("mail: select folder %q: %w", folder, err)
		}

		bodySection := &imap.FetchItemBodySection{Peek: !markSeen}
		fetchOptions := &imap.FetchOptions{
			UID:           true,
			Envelope:      true,
			Flags:         true,
			InternalDate:  true,
			RFC822Size:    true,
			BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
			BodySection:   []*imap.FetchItemBodySection{bodySection},
		}
		command := c.conn.Fetch(imap.UIDSetNum(imap.UID(uid)), fetchOptions)
		closed := false
		defer func() {
			if !closed && command != nil {
				_ = command.Close()
			}
		}()

		var (
			raw      []byte
			summary  MessageSummary
			bodyTree imap.BodyStructure
			found    bool
		)
		for {
			fetched := command.Next()
			if fetched == nil {
				break
			}
			found = true
			for {
				item := fetched.Next()
				if item == nil {
					break
				}
				switch data := item.(type) {
				case imapclient.FetchItemDataUID:
					summary.UID = uint32(data.UID)
				case imapclient.FetchItemDataEnvelope:
					applyEnvelope(&summary, data.Envelope)
				case imapclient.FetchItemDataFlags:
					summary.Seen = hasFlag(data.Flags, imap.FlagSeen)
					summary.Flagged = hasFlag(data.Flags, imap.FlagFlagged)
				case imapclient.FetchItemDataInternalDate:
					if summary.Date.IsZero() {
						summary.Date = data.Time
					}
				case imapclient.FetchItemDataRFC822Size:
					summary.Size = sizeToUint32(data.Size)
				case imapclient.FetchItemDataBodyStructure:
					bodyTree = data.BodyStructure
				case imapclient.FetchItemDataBodySection:
					if data.Literal == nil {
						continue
					}
					if data.Literal.Size() > maxRawMessageSize {
						_, _ = io.Copy(io.Discard, data.Literal)
						closed = true
						_ = command.Close()
						return ErrMessageTooLarge
					}
					body, readErr := io.ReadAll(io.LimitReader(data.Literal, maxRawMessageSize+1))
					if readErr != nil {
						closed = true
						_ = command.Close()
						return fmt.Errorf("mail: read message body: %w", readErr)
					}
					if int64(len(body)) > maxRawMessageSize {
						closed = true
						_ = command.Close()
						return ErrMessageTooLarge
					}
					raw = body
				}
			}
		}
		closed = true
		if err := command.Close(); err != nil {
			return fmt.Errorf("mail: fetch message %d: %w", uid, err)
		}
		if !found || len(raw) == 0 {
			return ErrMessageNotFound
		}
		summary.UID = uid
		summary.HasAttachments = bodyStructureHasAttachments(bodyTree)
		if markSeen {
			summary.Seen = true
		}

		parsed, parseErr := parseMessage(raw, summary, bodyTree)
		if parseErr != nil {
			return parseErr
		}
		message = parsed
		return nil
	})
	if err != nil {
		return nil, err
	}
	return message, nil
}

// SetFlag adds or removes an IMAP flag on one message. Common names such as
// "seen" and "flagged" are accepted, as are raw flags such as "\\Seen" or
// "$Forwarded".
func (c *Client) SetFlag(ctx context.Context, folder string, uid uint32, flag string, value bool) error {
	return c.SetFlagBatch(ctx, folder, []uint32{uid}, flag, value)
}

// SetFlagBatch adds or removes an IMAP flag on multiple messages in one UID STORE command.
func (c *Client) SetFlagBatch(ctx context.Context, folder string, uids []uint32, flag string, value bool) error {
	if len(uids) == 0 {
		return nil
	}
	imapFlag, err := normalizeFlag(flag)
	if err != nil {
		return err
	}
	return c.do(ctx, func() error {
		if _, selectErr := c.conn.Select(folder, nil).Wait(); selectErr != nil {
			return fmt.Errorf("mail: select folder %q: %w", folder, selectErr)
		}
		operation := imap.StoreFlagsDel
		if value {
			operation = imap.StoreFlagsAdd
		}
		set := uidSetFromUint32(uids)
		command := c.conn.Store(set, &imap.StoreFlags{
			Op:     operation,
			Silent: true,
			Flags:  []imap.Flag{imapFlag},
		}, nil)
		return command.Close()
	})
}

// Move moves one message to another folder.
func (c *Client) Move(ctx context.Context, folder string, uid uint32, destination string) error {
	return c.MoveBatch(ctx, folder, []uint32{uid}, destination)
}

// MoveBatch moves multiple messages to another folder in one operation.
// Uses RFC 6851 UID MOVE when advertised; otherwise falls back to
// UID COPY + UID STORE (\Deleted) + UID EXPUNGE/EXPUNGE.
func (c *Client) MoveBatch(ctx context.Context, folder string, uids []uint32, destination string) error {
	if strings.TrimSpace(destination) == "" {
		return fmt.Errorf("%w: destination folder is empty", ErrInvalidAccount)
	}
	if len(uids) == 0 {
		return nil
	}
	return c.do(ctx, func() error {
		if _, selectErr := c.conn.Select(folder, nil).Wait(); selectErr != nil {
			return fmt.Errorf("mail: select folder %q: %w", folder, selectErr)
		}
		set := uidSetFromUint32(uids)
		if c.caps.Has(imap.CapMove) || c.caps.Has(imap.CapIMAP4rev2) {
			if _, moveErr := c.conn.Move(set, destination).Wait(); moveErr == nil {
				return nil
			}
		}
		if _, copyErr := c.conn.Copy(set, destination).Wait(); copyErr != nil {
			return fmt.Errorf("mail: move messages from %q to %q (copy): %w", folder, destination, copyErr)
		}
		if storeErr := c.conn.Store(set, &imap.StoreFlags{
			Op:     imap.StoreFlagsAdd,
			Silent: true,
			Flags:  []imap.Flag{imap.FlagDeleted},
		}, nil).Close(); storeErr != nil {
			return fmt.Errorf("mail: move messages from %q to %q (store deleted): %w", folder, destination, storeErr)
		}
		if c.caps.Has(imap.CapUIDPlus) {
			if expungeErr := c.conn.UIDExpunge(set).Close(); expungeErr != nil {
				return fmt.Errorf("mail: move messages from %q to %q (uid expunge): %w", folder, destination, expungeErr)
			}
			return nil
		}
		if expungeErr := c.conn.Expunge().Close(); expungeErr != nil {
			return fmt.Errorf("mail: move messages from %q to %q (expunge): %w", folder, destination, expungeErr)
		}
		return nil
	})
}

func uidSetFromUint32(uids []uint32) imap.UIDSet {
	var set imap.UIDSet
	for _, uid := range uids {
		set.AddNum(imap.UID(uid))
	}
	return set
}

// Delete removes messages for good: it flags them \Deleted and expunges
// them. UID EXPUNGE, where the server has UIDPLUS, leaves every other
// message of the folder alone; without it the folder expunges what it
// flagged.
func (c *Client) Delete(ctx context.Context, folder string, uids []uint32) error {
	if len(uids) == 0 {
		return nil
	}
	return c.do(ctx, func() error {
		if _, selectErr := c.conn.Select(folder, nil).Wait(); selectErr != nil {
			return fmt.Errorf("mail: select folder %q: %w", folder, selectErr)
		}
		set := imap.UIDSet{}
		for _, uid := range uids {
			set.AddNum(imap.UID(uid))
		}
		if storeErr := c.conn.Store(set, &imap.StoreFlags{
			Op:     imap.StoreFlagsAdd,
			Silent: true,
			Flags:  []imap.Flag{imap.FlagDeleted},
		}, nil).Close(); storeErr != nil {
			return fmt.Errorf("mail: delete messages in %q: %w", folder, storeErr)
		}
		if c.caps.Has(imap.CapUIDPlus) {
			if expungeErr := c.conn.UIDExpunge(set).Close(); expungeErr != nil {
				return fmt.Errorf("mail: expunge messages in %q: %w", folder, expungeErr)
			}
			return nil
		}
		if expungeErr := c.conn.Expunge().Close(); expungeErr != nil {
			return fmt.Errorf("mail: expunge %q: %w", folder, expungeErr)
		}
		return nil
	})
}

// EmptyFolder removes every message in folder for good, as an empty trash
// does.
func (c *Client) EmptyFolder(ctx context.Context, folder string) error {
	return c.do(ctx, func() error {
		if _, selectErr := c.conn.Select(folder, nil).Wait(); selectErr != nil {
			return fmt.Errorf("mail: select folder %q: %w", folder, selectErr)
		}
		all := imap.SeqSet{}
		all.AddRange(1, 0) // 1:*
		if storeErr := c.conn.Store(all, &imap.StoreFlags{
			Op:     imap.StoreFlagsAdd,
			Silent: true,
			Flags:  []imap.Flag{imap.FlagDeleted},
		}, nil).Close(); storeErr != nil {
			return fmt.Errorf("mail: empty folder %q: %w", folder, storeErr)
		}
		if expungeErr := c.conn.Expunge().Close(); expungeErr != nil {
			return fmt.Errorf("mail: expunge %q: %w", folder, expungeErr)
		}
		return nil
	})
}

// Append appends a raw RFC 5322 message to a folder.
func (c *Client) Append(ctx context.Context, folder string, rawMessage []byte, flags []string) error {
	if strings.TrimSpace(folder) == "" {
		return fmt.Errorf("%w: folder name is empty", ErrInvalidAccount)
	}
	if len(rawMessage) == 0 {
		return fmt.Errorf("%w: message is empty", ErrInvalidAccount)
	}
	imapFlags := make([]imap.Flag, 0, len(flags))
	for _, flag := range flags {
		normalized, err := normalizeFlag(flag)
		if err != nil {
			return err
		}
		imapFlags = append(imapFlags, normalized)
	}
	return c.do(ctx, func() error {
		command := c.conn.Append(folder, int64(len(rawMessage)), &imap.AppendOptions{
			Flags: imapFlags,
			Time:  time.Now(),
		})
		if _, writeErr := command.Write(rawMessage); writeErr != nil {
			_ = command.Close()
			return fmt.Errorf("mail: append message to %q: %w", folder, writeErr)
		}
		if closeErr := command.Close(); closeErr != nil {
			return fmt.Errorf("mail: append message to %q: %w", folder, closeErr)
		}
		if _, waitErr := command.Wait(); waitErr != nil {
			return fmt.Errorf("mail: append message to %q: %w", folder, waitErr)
		}
		return nil
	})
}

// CreateFolder creates a mailbox folder.
func (c *Client) CreateFolder(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: folder name is empty", ErrInvalidAccount)
	}
	return c.do(ctx, func() error {
		if err := c.conn.Create(name, nil).Wait(); err != nil {
			return fmt.Errorf("mail: create folder %q: %w", name, err)
		}
		return nil
	})
}

// DeleteFolder deletes a mailbox folder.
func (c *Client) DeleteFolder(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: folder name is empty", ErrInvalidAccount)
	}
	return c.do(ctx, func() error {
		if err := c.conn.Delete(name).Wait(); err != nil {
			return fmt.Errorf("mail: delete folder %q: %w", name, err)
		}
		return nil
	})
}

// do runs fn while holding the client lock and aborts the connection if the
// context is cancelled.
func (c *Client) do(ctx context.Context, fn func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.conn == nil {
		return ErrNotConnected
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		done <- fn()
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		_ = c.conn.Close()
		c.closed = true
		<-done
		return ctx.Err()
	}
}

func waitIMAPCommand(ctx context.Context, conn *imapclient.Client, fn func() error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		done <- fn()
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		_ = conn.Close()
		<-done
		return ctx.Err()
	}
}

func dialTimeoutForContext(ctx context.Context) time.Duration {
	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok {
			if remaining := time.Until(deadline); remaining > 0 && remaining < defaultDialTimeout {
				return remaining
			}
		}
	}
	return defaultDialTimeout
}

// oauthSASLClient selects XOAUTH2 or OAUTHBEARER based on server capabilities.
func oauthSASLClient(conn *imapclient.Client, account Account, token string) interface {
	Start() (string, []byte, error)
	Next([]byte) ([]byte, error)
} {
	caps := conn.Caps()
	if caps.Has(imap.AuthCap("XOAUTH2")) || !caps.Has(imap.AuthCap("OAUTHBEARER")) {
		return &xoauth2SASLClient{username: account.Username, token: token}
	}
	return &oauthBearerSASLClient{
		username: account.Username,
		token:    token,
		host:     account.IMAP.Host,
		port:     account.IMAP.Port,
	}
}

type xoauth2SASLClient struct {
	username string
	token    string
}

func (c *xoauth2SASLClient) Start() (string, []byte, error) {
	response := "user=" + c.username + "\x01auth=Bearer " + c.token + "\x01\x01"
	return "XOAUTH2", []byte(response), nil
}

func (c *xoauth2SASLClient) Next(challenge []byte) ([]byte, error) {
	return nil, fmt.Errorf("mail: XOAUTH2 authentication failed: %s", strings.TrimSpace(string(challenge)))
}

type oauthBearerSASLClient struct {
	username string
	token    string
	host     string
	port     int
}

func (c *oauthBearerSASLClient) Start() (string, []byte, error) {
	authzid := ""
	if c.username != "" {
		authzid = "a=" + c.username
	}
	response := "n," + authzid + ",\x01host=" + c.host + "\x01port=" + strconv.Itoa(c.port) +
		"\x01auth=Bearer " + c.token + "\x01\x01"
	return "OAUTHBEARER", []byte(response), nil
}

func (c *oauthBearerSASLClient) Next(challenge []byte) ([]byte, error) {
	// The server sends a JSON error challenge on failure. Returning an error
	// aborts the exchange; the exact JSON is not needed by callers.
	return nil, fmt.Errorf("mail: OAUTHBEARER authentication failed: %s", strings.TrimSpace(string(challenge)))
}

func shouldSendIMAPID(account Account) bool {
	provider := strings.ToLower(strings.TrimSpace(account.Provider))
	if provider == "" || provider == "custom" {
		provider = providerForDomain(domainOfEmail(account.Email))
	}
	switch provider {
	case "163", "126", "yeah", "188", "163vip", "126vip", "qq":
		return true
	default:
		return false
	}
}

// ---------------------------------------------------------------------------
// Summary helpers

func summaryFromFetchBuffer(buffer *imapclient.FetchMessageBuffer) MessageSummary {
	summary := MessageSummary{
		UID: uint32(buffer.UID),
	}
	applyEnvelope(&summary, buffer.Envelope)
	if summary.Date.IsZero() {
		summary.Date = buffer.InternalDate
	}
	summary.Size = sizeToUint32(buffer.RFC822Size)
	summary.Seen = hasFlag(buffer.Flags, imap.FlagSeen)
	summary.Flagged = hasFlag(buffer.Flags, imap.FlagFlagged)
	summary.HasAttachments = bodyStructureHasAttachments(buffer.BodyStructure)
	return summary
}

func applyEnvelope(summary *MessageSummary, envelope *imap.Envelope) {
	if envelope == nil {
		return
	}
	summary.MessageID = envelope.MessageID
	if len(envelope.InReplyTo) > 0 {
		summary.InReplyTo = envelope.InReplyTo[0]
	}
	summary.Subject = envelope.Subject
	if len(envelope.From) > 0 {
		summary.From = convertIMAPAddress(envelope.From[0])
	}
	summary.To = convertIMAPAddresses(envelope.To)
	summary.Cc = convertIMAPAddresses(envelope.Cc)
	if !envelope.Date.IsZero() {
		summary.Date = envelope.Date
	}
}

func convertIMAPAddress(address imap.Address) Address {
	if address.IsGroupStart() || address.IsGroupEnd() {
		return Address{}
	}
	return Address{Name: address.Name, Email: address.Addr()}
}

func convertIMAPAddresses(addresses []imap.Address) []Address {
	result := make([]Address, 0, len(addresses))
	for i := range addresses {
		converted := convertIMAPAddress(addresses[i])
		if converted.Email == "" && converted.Name == "" {
			continue
		}
		result = append(result, converted)
	}
	return result
}

func hasFlag(flags []imap.Flag, want imap.Flag) bool {
	for _, flag := range flags {
		if strings.EqualFold(string(flag), string(want)) {
			return true
		}
	}
	return false
}

func sizeToUint32(size int64) uint32 {
	if size <= 0 {
		return 0
	}
	if size > int64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(size)
}

func normalizeFlag(flag string) (imap.Flag, error) {
	value := strings.TrimSpace(flag)
	if value == "" {
		return "", fmt.Errorf("%w: flag is empty", ErrInvalidAccount)
	}
	lower := strings.ToLower(strings.TrimPrefix(value, "\\"))
	switch lower {
	case "seen":
		return imap.FlagSeen, nil
	case "answered":
		return imap.FlagAnswered, nil
	case "flagged", "starred", "star":
		return imap.FlagFlagged, nil
	case "deleted":
		return imap.FlagDeleted, nil
	case "draft":
		return imap.FlagDraft, nil
	case "forwarded":
		return imap.FlagForwarded, nil
	case "junk":
		return imap.FlagJunk, nil
	case "notjunk", "not-junk":
		return imap.FlagNotJunk, nil
	case "important":
		return imap.FlagImportant, nil
	}
	return imap.Flag(value), nil
}

// ---------------------------------------------------------------------------
// Folder helpers

func delimiterString(delimiter rune) string {
	if delimiter == 0 {
		return ""
	}
	return string(delimiter)
}

func hasMailboxAttr(attrs []imap.MailboxAttr, want imap.MailboxAttr) bool {
	for _, attr := range attrs {
		if strings.EqualFold(string(attr), string(want)) {
			return true
		}
	}
	return false
}

func specialUseFromAttrs(attrs []imap.MailboxAttr) string {
	for _, attr := range attrs {
		switch strings.ToLower(string(attr)) {
		case strings.ToLower(string(imap.MailboxAttrAll)):
			return SpecialUseAll
		case strings.ToLower(string(imap.MailboxAttrArchive)):
			return SpecialUseArchive
		case strings.ToLower(string(imap.MailboxAttrDrafts)):
			return SpecialUseDrafts
		case strings.ToLower(string(imap.MailboxAttrFlagged)):
			return SpecialUseFlagged
		case strings.ToLower(string(imap.MailboxAttrJunk)):
			return SpecialUseJunk
		case strings.ToLower(string(imap.MailboxAttrSent)):
			return SpecialUseSent
		case strings.ToLower(string(imap.MailboxAttrTrash)):
			return SpecialUseTrash
		case strings.ToLower(string(imap.MailboxAttrImportant)):
			return SpecialUseImportant
		}
	}
	return ""
}

func specialUseFromName(name, delimiter string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "inbox" || strings.HasSuffix(lower, string('/')+"inbox") {
		return SpecialUseInbox
	}
	base := lower
	if delimiter != "" {
		parts := strings.Split(lower, delimiter)
		base = parts[len(parts)-1]
	} else {
		if index := strings.LastIndexAny(base, "/\\"); index >= 0 {
			base = base[index+1:]
		}
	}
	base = strings.TrimSpace(base)
	switch {
	case containsAny(base, "sent", "已发送", "寄件"):
		return SpecialUseSent
	case containsAny(base, "draft", "草稿"):
		return SpecialUseDrafts
	case containsAny(base, "trash", "deleted", "bin", "废纸篓", "垃圾桶"):
		return SpecialUseTrash
	case containsAny(base, "junk", "spam", "bulk", "垃圾"):
		return SpecialUseJunk
	case containsAny(base, "archive", "归档"):
		return SpecialUseArchive
	case containsAny(base, "flagged", "starred", "star", "星标"):
		return SpecialUseFlagged
	case containsAny(base, "all mail", "所有邮件"):
		return SpecialUseAll
	}
	return ""
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

func applyStatus(folder *Folder, status *imap.StatusData) {
	if status == nil {
		return
	}
	if status.NumMessages != nil {
		folder.Total = int(*status.NumMessages)
	}
	if status.NumUnseen != nil {
		folder.Unread = int(*status.NumUnseen)
	}
	folder.UIDValidity = status.UIDValidity
	if status.UIDNext > 0 {
		folder.LastUID = uint32(status.UIDNext) - 1
	}
}

func sortFolders(folders []Folder) {
	sort.SliceStable(folders, func(i, j int) bool {
		left := folderRank(folders[i].SpecialUse)
		right := folderRank(folders[j].SpecialUse)
		if left != right {
			return left < right
		}
		return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name)
	})
}

func folderRank(role string) int {
	switch role {
	case SpecialUseInbox:
		return 0
	case SpecialUseFlagged:
		return 1
	case SpecialUseDrafts:
		return 2
	case SpecialUseSent:
		return 3
	case SpecialUseArchive:
		return 4
	case SpecialUseJunk:
		return 5
	case SpecialUseTrash:
		return 6
	case SpecialUseAll:
		return 7
	default:
		return 8
	}
}

// ---------------------------------------------------------------------------
// Header parsing helpers

func parseReferencesHeader(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	reader := textproto.NewReader(bufio.NewReader(bytes.NewReader(raw)))
	header, err := reader.ReadMIMEHeader()
	if err != nil && len(header) == 0 {
		return nil
	}
	return parseMessageIDs(header.Get("References"))
}

func parseMessageIDs(value string) []string {
	var ids []string
	seen := make(map[string]bool)
	remaining := value
	for {
		start := strings.Index(remaining, "<")
		if start < 0 {
			break
		}
		end := strings.Index(remaining[start+1:], ">")
		if end < 0 {
			break
		}
		id := strings.TrimSpace(remaining[start+1 : start+1+end])
		if id != "" && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
		remaining = remaining[start+1+end+1:]
	}
	if len(ids) == 0 {
		for _, field := range strings.Fields(value) {
			id := strings.Trim(field, "<>,;")
			if id != "" && !seen[id] {
				ids = append(ids, id)
				seen[id] = true
			}
		}
	}
	return ids
}
