package jmap

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"ae-mail/internal/mail"
)

// summaryProperties is everything a message list row needs.
var summaryProperties = []string{
	"id", "blobId", "threadId", "mailboxIds", "keywords", "size",
	"receivedAt", "sentAt", "messageId", "inReplyTo", "references",
	"from", "to", "cc", "bcc", "subject", "preview", "hasAttachment",
}

type jmapAddress struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type jmapPart struct {
	PartID      string `json:"partId"`
	BlobID      string `json:"blobId"`
	Size        int    `json:"size"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Charset     string `json:"charset"`
	Disposition string `json:"disposition"`
	CID         string `json:"cid"`
}

type jmapBodyValue struct {
	Value             string `json:"value"`
	IsTruncated       bool   `json:"isTruncated"`
	IsEncodingProblem bool   `json:"isEncodingProblem"`
}

type jmapEmail struct {
	ID            string                   `json:"id"`
	BlobID        string                   `json:"blobId"`
	ThreadID      string                   `json:"threadId"`
	MailboxIDs    map[string]bool          `json:"mailboxIds"`
	Keywords      map[string]bool          `json:"keywords"`
	Size          uint32                   `json:"size"`
	ReceivedAt    string                   `json:"receivedAt"`
	SentAt        string                   `json:"sentAt"`
	MessageID     []string                 `json:"messageId"`
	InReplyTo     []string                 `json:"inReplyTo"`
	References    []string                 `json:"references"`
	From          []jmapAddress            `json:"from"`
	To            []jmapAddress            `json:"to"`
	Cc            []jmapAddress            `json:"cc"`
	Bcc           []jmapAddress            `json:"bcc"`
	Subject       string                   `json:"subject"`
	Preview       string                   `json:"preview"`
	HasAttachment bool                     `json:"hasAttachment"`
	TextBody      []jmapPart               `json:"textBody"`
	HTMLBody      []jmapPart               `json:"htmlBody"`
	Attachments   []jmapPart               `json:"attachments"`
	BodyValues    map[string]jmapBodyValue `json:"bodyValues"`
}

func parseJMAPTime(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t
	}
	return time.Time{}
}

func cleanMessageID(value string) string {
	return strings.Trim(strings.TrimSpace(value), "<>")
}

func convertAddresses(list []jmapAddress) []mail.Address {
	out := make([]mail.Address, 0, len(list))
	for _, a := range list {
		email := strings.TrimSpace(a.Email)
		name := strings.TrimSpace(a.Name)
		if email == "" && name == "" {
			continue
		}
		out = append(out, mail.Address{Name: name, Email: email})
	}
	return out
}

func (e jmapEmail) summary() mail.MessageSummary {
	summary := mail.MessageSummary{
		UID:            uidForID(e.ID),
		Subject:        e.Subject,
		Preview:        e.Preview,
		Size:           e.Size,
		Seen:           e.Keywords["$seen"],
		Flagged:        e.Keywords["$flagged"],
		HasAttachments: e.HasAttachment,
		Date:           parseJMAPTime(e.ReceivedAt),
	}
	if summary.Date.IsZero() {
		summary.Date = parseJMAPTime(e.SentAt)
	}
	if len(e.MessageID) > 0 {
		summary.MessageID = cleanMessageID(e.MessageID[0])
	}
	if len(e.InReplyTo) > 0 {
		summary.InReplyTo = cleanMessageID(e.InReplyTo[0])
	}
	for _, ref := range e.References {
		if cleaned := cleanMessageID(ref); cleaned != "" {
			summary.References = append(summary.References, cleaned)
		}
	}
	if from := convertAddresses(e.From); len(from) > 0 {
		summary.From = from[0]
	}
	summary.To = convertAddresses(e.To)
	summary.Cc = convertAddresses(e.Cc)
	return summary
}

type queryResult struct {
	IDs      []string `json:"ids"`
	Position int      `json:"position"`
	Total    int      `json:"total"`
}

func (c *Client) queryEmailIDs(ctx context.Context, filter any, sort []map[string]any, limit, position int) ([]string, error) {
	args := map[string]any{
		"accountId": c.accountID,
	}
	if filter != nil {
		args["filter"] = filter
	}
	if len(sort) > 0 {
		args["sort"] = sort
	}
	if limit > 0 {
		args["limit"] = limit
	}
	if position > 0 {
		args["position"] = position
	}
	responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{name: "Email/query", args: args})
	if err != nil {
		return nil, fmt.Errorf("mail: query messages: %w", err)
	}
	var result queryResult
	if err := json.Unmarshal(responses[0].args, &result); err != nil {
		return nil, fmt.Errorf("mail: decode message query: %w", err)
	}
	return result.IDs, nil
}

func (c *Client) getEmails(ctx context.Context, ids []string, properties []string, extra map[string]any) ([]jmapEmail, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make([]jmapEmail, 0, len(ids))
	for start := 0; start < len(ids); start += maxIDsPerCall {
		end := start + maxIDsPerCall
		if end > len(ids) {
			end = len(ids)
		}
		args := map[string]any{
			"accountId":  c.accountID,
			"ids":        ids[start:end],
			"properties": properties,
		}
		for key, value := range extra {
			args[key] = value
		}
		responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{name: "Email/get", args: args})
		if err != nil {
			return nil, fmt.Errorf("mail: load messages: %w", err)
		}
		var result struct {
			List []jmapEmail `json:"list"`
		}
		if err := json.Unmarshal(responses[0].args, &result); err != nil {
			return nil, fmt.Errorf("mail: decode messages: %w", err)
		}
		out = append(out, result.List...)
	}
	return out, nil
}

// summaries loads list rows for ids, keeping the order the query returned.
func (c *Client) summaries(ctx context.Context, ids []string) ([]mail.MessageSummary, error) {
	emails, err := c.getEmails(ctx, ids, summaryProperties, nil)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]jmapEmail, len(emails))
	for _, e := range emails {
		byID[e.ID] = e
	}
	out := make([]mail.MessageSummary, 0, len(ids))
	for _, id := range ids {
		if e, ok := byID[id]; ok {
			out = append(out, e.summary())
		}
	}
	return out, nil
}

// SyncFolder returns the newest messages of a folder, newest first.
func (c *Client) SyncFolder(ctx context.Context, folder string, limit int) ([]mail.MessageSummary, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	mb, err := c.mailboxByName(ctx, folder)
	if err != nil {
		return nil, err
	}
	ids, err := c.queryEmailIDs(ctx,
		map[string]any{"inMailbox": mb.ID},
		[]map[string]any{{"property": "receivedAt", "isAscending": false}},
		limit, 0)
	if err != nil {
		return nil, err
	}
	return c.summaries(ctx, ids)
}

// SyncFolderIncremental answers with a full window: JMAP has no UIDVALIDITY,
// and the window is small enough that a fresh page of headers is cheaper than
// tracking deltas.
func (c *Client) SyncFolderIncremental(ctx context.Context, folder string, state mail.FolderSyncState, limit int) (*mail.IncrementalSyncResult, error) {
	summaries, err := c.SyncFolder(ctx, folder, limit)
	if err != nil {
		return nil, err
	}
	result := &mail.IncrementalSyncResult{
		UIDValidity: 1,
		Reset:       true,
		Added:       summaries,
		FlagUpdates: map[uint32]mail.MessageFlags{},
	}
	for _, s := range summaries {
		if s.UID > result.MaxUID {
			result.MaxUID = s.UID
		}
	}
	return result, nil
}

// SearchFolder searches a folder (or the whole account when folder is empty).
func (c *Client) SearchFolder(ctx context.Context, folder string, criteria mail.SearchCriteria, limit, offset int) ([]mail.MessageSummary, bool, error) {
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
	conditions := make([]map[string]any, 0, 6)
	if strings.TrimSpace(folder) != "" {
		mb, err := c.mailboxByName(ctx, folder)
		if err != nil {
			return nil, false, err
		}
		conditions = append(conditions, map[string]any{"inMailbox": mb.ID})
	}
	if v := strings.TrimSpace(criteria.Text); v != "" {
		conditions = append(conditions, map[string]any{"text": v})
	}
	if v := strings.TrimSpace(criteria.From); v != "" {
		conditions = append(conditions, map[string]any{"from": v})
	}
	if v := strings.TrimSpace(criteria.To); v != "" {
		conditions = append(conditions, map[string]any{"to": v})
	}
	if v := strings.TrimSpace(criteria.Subject); v != "" {
		conditions = append(conditions, map[string]any{"subject": v})
	}
	if criteria.UnreadOnly {
		conditions = append(conditions, map[string]any{"notKeyword": "$seen"})
	}
	if criteria.ReadOnly {
		conditions = append(conditions, map[string]any{"hasKeyword": "$seen"})
	}
	if criteria.FlaggedOnly {
		conditions = append(conditions, map[string]any{"hasKeyword": "$flagged"})
	}
	var filter any
	switch len(conditions) {
	case 0:
	case 1:
		filter = conditions[0]
	default:
		filter = map[string]any{"operator": "AND", "conditions": conditions}
	}
	ids, err := c.queryEmailIDs(ctx, filter,
		[]map[string]any{{"property": "receivedAt", "isAscending": false}},
		limit+1, offset)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(ids) > limit
	if hasMore {
		ids = ids[:limit]
	}
	summaries, err := c.summaries(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	return summaries, hasMore, nil
}

// FetchMessage returns one full message: bodies, attachments and list row.
func (c *Client) FetchMessage(ctx context.Context, folder string, uid uint32, markSeen bool) (*mail.Message, error) {
	id, ok := idForUID(uid)
	if !ok {
		return nil, mail.ErrMessageNotFound
	}
	properties := append(append([]string(nil), summaryProperties...), "textBody", "htmlBody", "attachments", "bodyValues")
	emails, err := c.getEmails(ctx, []string{id}, properties, map[string]any{
		"fetchTextBodyValues": true,
		"fetchHTMLBodyValues": true,
		"maxBodyValueBytes":   0,
	})
	if err != nil {
		return nil, err
	}
	if len(emails) == 0 {
		return nil, mail.ErrMessageNotFound
	}
	email := emails[0]
	summary := email.summary()

	var textParts, htmlParts []string
	for _, part := range email.TextBody {
		if value, ok := email.BodyValues[part.PartID]; ok && value.Value != "" {
			textParts = append(textParts, value.Value)
		}
	}
	for _, part := range email.HTMLBody {
		if value, ok := email.BodyValues[part.PartID]; ok && value.Value != "" {
			htmlParts = append(htmlParts, value.Value)
		}
	}
	message := &mail.Message{
		MessageSummary: summary,
		Text:           strings.Join(textParts, "\n"),
		HTML:           strings.Join(htmlParts, ""),
	}
	for _, part := range email.Attachments {
		attachment := mail.Attachment{
			Part:        part.PartID,
			Filename:    strings.TrimSpace(part.Name),
			ContentType: part.Type,
			ContentID:   cleanMessageID(part.CID),
			Inline:      strings.EqualFold(part.Disposition, "inline") || strings.TrimSpace(part.CID) != "",
			Size:        part.Size,
		}
		if part.BlobID != "" {
			data, derr := c.downloadBlob(ctx, part.BlobID, part.Name, part.Type)
			if derr != nil {
				return nil, derr
			}
			attachment.Data = data
			if attachment.Size == 0 {
				attachment.Size = len(data)
			}
		}
		message.Attachments = append(message.Attachments, attachment)
	}
	if markSeen && !summary.Seen {
		if err := c.SetFlag(ctx, folder, uid, "\\Seen", true); err == nil {
			message.Seen = true
		}
	}
	return message, nil
}

// keywordForFlag maps the IMAP-style flag names the app uses to JMAP keywords.
func keywordForFlag(flag string) string {
	switch strings.ToLower(strings.TrimSpace(flag)) {
	case "\\seen", "$seen", "seen":
		return "$seen"
	case "\\flagged", "$flagged", "flagged", "starred":
		return "$flagged"
	case "\\answered", "$answered", "answered":
		return "$answered"
	case "\\draft", "$draft", "draft":
		return "$draft"
	}
	return ""
}

func (c *Client) setEmailPatch(ctx context.Context, ids []string, patchFor func(id string) map[string]any) error {
	if len(ids) == 0 {
		return nil
	}
	for start := 0; start < len(ids); start += maxIDsPerCall {
		end := start + maxIDsPerCall
		if end > len(ids) {
			end = len(ids)
		}
		update := make(map[string]any, end-start)
		for _, id := range ids[start:end] {
			update[id] = patchFor(id)
		}
		responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{
			name: "Email/set",
			args: map[string]any{
				"accountId": c.accountID,
				"update":    update,
			},
		})
		if err != nil {
			return fmt.Errorf("mail: update messages: %w", err)
		}
		var result struct {
			NotUpdated map[string]jmapError `json:"notUpdated"`
		}
		if err := json.Unmarshal(responses[0].args, &result); err != nil {
			return fmt.Errorf("mail: decode message update: %w", err)
		}
		for _, jerr := range result.NotUpdated {
			return fmt.Errorf("mail: update messages: %w", jerr)
		}
	}
	return nil
}

// SetFlag sets or clears one flag on one message.
func (c *Client) SetFlag(ctx context.Context, folder string, uid uint32, flag string, value bool) error {
	return c.SetFlagBatch(ctx, folder, []uint32{uid}, flag, value)
}

// SetFlagBatch sets or clears one flag on several messages.
func (c *Client) SetFlagBatch(ctx context.Context, folder string, uids []uint32, flag string, value bool) error {
	ids := idsForUIDs(uids)
	if len(ids) == 0 {
		return nil
	}
	keyword := keywordForFlag(flag)
	if keyword == "" {
		return fmt.Errorf("mail: unknown flag %q", flag)
	}
	return c.setEmailPatch(ctx, ids, func(id string) map[string]any {
		var v any
		if value {
			v = true
		}
		return map[string]any{"keywords/" + keyword: v}
	})
}

// Move moves one message to another folder.
func (c *Client) Move(ctx context.Context, folder string, uid uint32, destination string) error {
	return c.MoveBatch(ctx, folder, []uint32{uid}, destination)
}

// MoveBatch moves several messages to another folder in one operation.
func (c *Client) MoveBatch(ctx context.Context, folder string, uids []uint32, destination string) error {
	if strings.TrimSpace(destination) == "" {
		return fmt.Errorf("%w: destination folder is empty", mail.ErrInvalidAccount)
	}
	ids := idsForUIDs(uids)
	if len(ids) == 0 {
		return nil
	}
	mb, err := c.mailboxByName(ctx, destination)
	if err != nil {
		return err
	}
	return c.setEmailPatch(ctx, ids, func(id string) map[string]any {
		return map[string]any{"mailboxIds": map[string]bool{mb.ID: true}}
	})
}

func (c *Client) destroy(ctx context.Context, ids []string) error {
	for start := 0; start < len(ids); start += maxIDsPerCall {
		end := start + maxIDsPerCall
		if end > len(ids) {
			end = len(ids)
		}
		responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{
			name: "Email/set",
			args: map[string]any{
				"accountId": c.accountID,
				"destroy":   ids[start:end],
			},
		})
		if err != nil {
			return fmt.Errorf("mail: delete messages: %w", err)
		}
		var result struct {
			NotDestroyed map[string]jmapError `json:"notDestroyed"`
		}
		if err := json.Unmarshal(responses[0].args, &result); err != nil {
			return fmt.Errorf("mail: decode message delete: %w", err)
		}
		for _, jerr := range result.NotDestroyed {
			return fmt.Errorf("mail: delete messages: %w", jerr)
		}
	}
	return nil
}

// Delete removes messages for good.
func (c *Client) Delete(ctx context.Context, folder string, uids []uint32) error {
	ids := idsForUIDs(uids)
	if len(ids) == 0 {
		return nil
	}
	return c.destroy(ctx, ids)
}

// EmptyFolder removes every message in folder for good.
func (c *Client) EmptyFolder(ctx context.Context, folder string) error {
	mb, err := c.mailboxByName(ctx, folder)
	if err != nil {
		return err
	}
	for i := 0; i < 200; i++ {
		ids, err := c.queryEmailIDs(ctx, map[string]any{"inMailbox": mb.ID}, nil, 500, 0)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := c.destroy(ctx, ids); err != nil {
			return err
		}
	}
	return nil
}

// Append adds a raw RFC 5322 message to a folder.
func (c *Client) Append(ctx context.Context, folder string, rawMessage []byte, flags []string) error {
	if strings.TrimSpace(folder) == "" {
		return fmt.Errorf("%w: folder name is empty", mail.ErrInvalidAccount)
	}
	if len(rawMessage) == 0 {
		return fmt.Errorf("%w: message is empty", mail.ErrInvalidAccount)
	}
	mb, err := c.mailboxByName(ctx, folder)
	if err != nil {
		return err
	}
	blobID, err := c.upload(ctx, rawMessage)
	if err != nil {
		return err
	}
	keywords := map[string]bool{}
	for _, flag := range flags {
		if keyword := keywordForFlag(flag); keyword != "" {
			keywords[keyword] = true
		}
	}
	responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{
		name: "Email/import",
		args: map[string]any{
			"accountId": c.accountID,
			"emails": map[string]any{
				"a1": map[string]any{
					"blobId":     blobID,
					"mailboxIds": map[string]bool{mb.ID: true},
					"keywords":   keywords,
				},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("mail: append message to %q: %w", folder, err)
	}
	var result struct {
		NotCreated map[string]jmapError `json:"notCreated"`
	}
	if err := json.Unmarshal(responses[0].args, &result); err != nil {
		return fmt.Errorf("mail: append message to %q: %w", folder, err)
	}
	if jerr, ok := result.NotCreated["a1"]; ok {
		return fmt.Errorf("mail: append message to %q: %w", folder, jerr)
	}
	return nil
}
