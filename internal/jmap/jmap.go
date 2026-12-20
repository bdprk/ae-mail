// Package jmap is the browser build's mailbox transport: a small JMAP
// (RFC 8620 / RFC 8621) client that talks to the mail server the page is
// served from. It offers the same operations as the IMAP/SMTP client in
// internal/mail, so the UI code does not know which transport it runs on.
package jmap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"ae-mail/internal/mail"
)

const (
	capCore       = "urn:ietf:params:jmap:core"
	capMail       = "urn:ietf:params:jmap:mail"
	capSubmission = "urn:ietf:params:jmap:submission"

	// maxIDsPerCall keeps Email/get and Email/set well under the server's
	// maxObjectsInGet / maxObjectsInSet limits.
	maxIDsPerCall = 200
)

// Client is an authenticated JMAP client for one account.
type Client struct {
	account mail.Account
	baseURL string
	email   string
	secret  string
	http    *http.Client

	mu          sync.Mutex
	accountID   string
	apiURL      string
	downloadURL string
	uploadURL   string
	mailboxes   []Mailbox
	mailboxesAt time.Time
	identityID  string
	closed      bool
}

type sessionAccount struct {
	Name       string `json:"name"`
	IsPersonal bool   `json:"isPersonal"`
	IsReadOnly bool   `json:"isReadOnly"`
}

type sessionResponse struct {
	Capabilities    map[string]json.RawMessage `json:"capabilities"`
	Accounts        map[string]sessionAccount  `json:"accounts"`
	PrimaryAccounts map[string]string          `json:"primaryAccounts"`
	Username        string                     `json:"username"`
	APIURL          string                     `json:"apiUrl"`
	DownloadURL     string                     `json:"downloadUrl"`
	UploadURL       string                     `json:"uploadUrl"`
}

// Mailbox is one JMAP mailbox as the server reports it.
type Mailbox struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Role         *string `json:"role"`
	ParentID     *string `json:"parentId"`
	TotalEmails  int     `json:"totalEmails"`
	UnreadEmails int     `json:"unreadEmails"`
	SortOrder    int     `json:"sortOrder"`
}

func (m Mailbox) role() string {
	if m.Role == nil {
		return ""
	}
	return *m.Role
}

// Connect authenticates against the JMAP session endpoint and returns a client
// for the account's primary mail account. Wrong credentials surface as
// mail.ErrAuth so the sign-in page can explain them.
func Connect(ctx context.Context, baseURL, email, secret string) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	email = strings.TrimSpace(email)
	if base == "" {
		return nil, fmt.Errorf("%w: empty mail server URL", mail.ErrInvalidAccount)
	}
	if email == "" {
		return nil, fmt.Errorf("%w: empty mailbox address", mail.ErrInvalidAccount)
	}
	if secret == "" {
		return nil, fmt.Errorf("%w: empty password", mail.ErrAuth)
	}
	c := &Client{
		account: mail.Account{
			ID:       mail.AccountID(email),
			Name:     mail.DisplayName(email),
			Email:    email,
			Username: email,
			Auth:     "password",
			Provider: "custom",
		},
		baseURL: base,
		email:   email,
		secret:  secret,
		http:    &http.Client{},
	}
	session, err := c.session(ctx)
	if err != nil {
		return nil, err
	}
	accountID := session.PrimaryAccounts[capMail]
	if accountID == "" {
		// Pick any mail-capable account deterministically.
		ids := make([]string, 0, len(session.Accounts))
		for id := range session.Accounts {
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			accountID = ids[0]
			for _, id := range ids {
				if id < accountID {
					accountID = id
				}
			}
		}
	}
	if accountID == "" {
		return nil, fmt.Errorf("%w: this account has no JMAP mail account", mail.ErrAuth)
	}
	c.accountID = accountID
	c.apiURL = strings.TrimSpace(session.APIURL)
	if c.apiURL == "" {
		c.apiURL = base + "/jmap/"
	}
	c.downloadURL = strings.TrimSpace(session.DownloadURL)
	c.uploadURL = strings.TrimSpace(session.UploadURL)
	return c, nil
}

// Account returns the mailbox account this client works on.
func (c *Client) Account() mail.Account { return c.account }

// Close marks the client closed. HTTP requests hold no connection of their own.
func (c *Client) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *Client) session(ctx context.Context) (*sessionResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/jmap/session", nil)
	if err != nil {
		return nil, fmt.Errorf("mail: build JMAP session request: %w", err)
	}
	req.SetBasicAuth(c.email, c.secret)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mail: connect to %s: %w", c.baseURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("mail: read JMAP session: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("%w: %s rejected the password", mail.ErrAuth, c.email)
	default:
		return nil, fmt.Errorf("mail: JMAP session failed: %s: %s", resp.Status, snippet(body))
	}
	var session sessionResponse
	if err := json.Unmarshal(body, &session); err != nil {
		return nil, fmt.Errorf("mail: decode JMAP session: %w", err)
	}
	return &session, nil
}

// apiCall is one JMAP method call: [methodName, arguments, callID].
type apiCall struct {
	name string
	args any
}

type methodResponse struct {
	name string
	args json.RawMessage
}

type jmapError struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

func (e jmapError) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("jmap: %s: %s", e.Type, e.Description)
	}
	return fmt.Sprintf("jmap: %s", e.Type)
}

// call posts method calls to the JMAP API and returns the responses in order.
// A JMAP "error" response becomes a Go error carrying the server's type and
// description, which keeps diagnostics readable.
func (c *Client) call(ctx context.Context, using []string, calls ...apiCall) ([]methodResponse, error) {
	methodCalls := make([][]any, 0, len(calls))
	for i, call := range calls {
		methodCalls = append(methodCalls, []any{call.name, call.args, fmt.Sprintf("c%d", i)})
	}
	payload := map[string]any{
		"using":       using,
		"methodCalls": methodCalls,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("mail: encode JMAP request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("mail: build JMAP request: %w", err)
	}
	req.SetBasicAuth(c.email, c.secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mail: JMAP request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("mail: read JMAP response: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%w: %s rejected the password", mail.ErrAuth, c.email)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mail: JMAP request failed: %s: %s", resp.Status, snippet(body))
	}
	var envelope struct {
		MethodResponses []json.RawMessage `json:"methodResponses"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("mail: decode JMAP response: %w", err)
	}
	out := make([]methodResponse, 0, len(envelope.MethodResponses))
	for _, raw := range envelope.MethodResponses {
		var parts []json.RawMessage
		if err := json.Unmarshal(raw, &parts); err != nil || len(parts) < 2 {
			return nil, fmt.Errorf("mail: malformed JMAP method response")
		}
		var name string
		if err := json.Unmarshal(parts[0], &name); err != nil {
			return nil, fmt.Errorf("mail: malformed JMAP method name")
		}
		if name == "error" {
			var jerr jmapError
			_ = json.Unmarshal(parts[1], &jerr)
			return nil, jerr
		}
		out = append(out, methodResponse{name: name, args: parts[1]})
	}
	return out, nil
}

func snippet(body []byte) string {
	text := strings.TrimSpace(string(body))
	if len(text) > 200 {
		text = text[:200] + "…"
	}
	return text
}

// ---------------------------------------------------------------------------
// Mailboxes

func (c *Client) listMailboxes(ctx context.Context, fresh bool) ([]Mailbox, error) {
	c.mu.Lock()
	if !fresh && len(c.mailboxes) > 0 && time.Since(c.mailboxesAt) < 15*time.Second {
		list := append([]Mailbox(nil), c.mailboxes...)
		c.mu.Unlock()
		return list, nil
	}
	accountID := c.accountID
	c.mu.Unlock()

	responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{
		name: "Mailbox/get",
		args: map[string]any{
			"accountId": accountID,
			"ids":       nil,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("mail: list folders: %w", err)
	}
	var result struct {
		List []Mailbox `json:"list"`
	}
	if err := json.Unmarshal(responses[0].args, &result); err != nil {
		return nil, fmt.Errorf("mail: decode folders: %w", err)
	}
	c.mu.Lock()
	c.mailboxes = append([]Mailbox(nil), result.List...)
	c.mailboxesAt = time.Now()
	c.mu.Unlock()
	return result.List, nil
}

func roleFromSpecialUse(special string) string {
	switch special {
	case mail.SpecialUseInbox:
		return "inbox"
	case mail.SpecialUseSent:
		return "sent"
	case mail.SpecialUseDrafts:
		return "drafts"
	case mail.SpecialUseTrash:
		return "trash"
	case mail.SpecialUseJunk:
		return "junk"
	case mail.SpecialUseArchive:
		return "archive"
	case mail.SpecialUseFlagged:
		return "flagged"
	case mail.SpecialUseAll:
		return "all"
	case mail.SpecialUseImportant:
		return "important"
	}
	return ""
}

func specialUseFromRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "inbox":
		return mail.SpecialUseInbox
	case "sent":
		return mail.SpecialUseSent
	case "drafts":
		return mail.SpecialUseDrafts
	case "trash":
		return mail.SpecialUseTrash
	case "junk":
		return mail.SpecialUseJunk
	case "archive":
		return mail.SpecialUseArchive
	case "flagged":
		return mail.SpecialUseFlagged
	case "all":
		return mail.SpecialUseAll
	case "important":
		return mail.SpecialUseImportant
	}
	return ""
}

// roleAlias maps the remote folder names the app uses for the standard
// folders (INBOX, Sent, Trash, ...) to JMAP mailbox roles.
func roleAlias(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "inbox", "收件箱":
		return "inbox"
	case "sent", "sent items", "sent mail", "sent messages", "已发送":
		return "sent"
	case "drafts", "draft", "草稿", "草稿箱":
		return "drafts"
	case "trash", "deleted", "deleted items", "deleted messages", "废纸篓", "已删除":
		return "trash"
	case "junk", "junk mail", "junk e-mail", "spam", "垃圾邮件":
		return "junk"
	case "archive", "archives", "all mail", "归档":
		return "archive"
	}
	return ""
}

// mailboxByName resolves the app's folder name (a server name such as INBOX or
// Sent, or a custom mailbox name) to the JMAP mailbox.
func (c *Client) mailboxByName(ctx context.Context, name string) (Mailbox, error) {
	mailboxes, err := c.listMailboxes(ctx, false)
	if err != nil {
		return Mailbox{}, err
	}
	role := roleAlias(name)
	if role != "" {
		for _, mb := range mailboxes {
			if strings.EqualFold(mb.role(), role) {
				return mb, nil
			}
		}
	}
	for _, mb := range mailboxes {
		if strings.EqualFold(strings.TrimSpace(mb.Name), strings.TrimSpace(name)) {
			return mb, nil
		}
	}
	return Mailbox{}, fmt.Errorf("mail: folder %q not found", name)
}

// ListFolders lists every selectable mailbox with unread/total counts and the
// special-use role the sidebar maps to its logical folders.
func (c *Client) ListFolders(ctx context.Context) ([]mail.Folder, error) {
	mailboxes, err := c.listMailboxes(ctx, true)
	if err != nil {
		return nil, err
	}
	folders := make([]mail.Folder, 0, len(mailboxes))
	for _, mb := range mailboxes {
		folder := mail.Folder{
			Name:        mb.Name,
			Delimiter:   "/",
			SpecialUse:  specialUseFromRole(mb.role()),
			Unread:      mb.UnreadEmails,
			Total:       mb.TotalEmails,
			UIDValidity: 1,
		}
		folders = append(folders, folder)
	}
	sortFolders(folders)
	return folders, nil
}

func folderRank(role string) int {
	switch role {
	case mail.SpecialUseInbox:
		return 0
	case mail.SpecialUseDrafts:
		return 1
	case mail.SpecialUseSent:
		return 2
	case mail.SpecialUseArchive:
		return 3
	case mail.SpecialUseJunk:
		return 4
	case mail.SpecialUseTrash:
		return 5
	case mail.SpecialUseFlagged:
		return 6
	}
	return 10
}

func sortFolders(folders []mail.Folder) {
	// Stable insertion sort keeps the server's order inside each rank and
	// avoids pulling sort.Slice into the wasm bundle for a small list.
	for i := 1; i < len(folders); i++ {
		for j := i; j > 0 && folderRank(folders[j].SpecialUse) < folderRank(folders[j-1].SpecialUse); j-- {
			folders[j], folders[j-1] = folders[j-1], folders[j]
		}
	}
}

// CreateFolder creates a mailbox; the app uses it when Archive or Trash is
// missing on the server.
func (c *Client) CreateFolder(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("%w: folder name is empty", mail.ErrInvalidAccount)
	}
	responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{
		name: "Mailbox/set",
		args: map[string]any{
			"accountId": c.accountID,
			"create": map[string]any{
				"new1": map[string]any{"name": name, "parentId": nil},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("mail: create folder %q: %w", name, err)
	}
	var result struct {
		NotCreated map[string]jmapError `json:"notCreated"`
	}
	if err := json.Unmarshal(responses[0].args, &result); err != nil {
		return fmt.Errorf("mail: create folder %q: %w", name, err)
	}
	if jerr, ok := result.NotCreated["new1"]; ok {
		return fmt.Errorf("mail: create folder %q: %w", name, jerr)
	}
	_, _ = c.listMailboxes(ctx, true)
	return nil
}

// DeleteFolder removes a mailbox.
func (c *Client) DeleteFolder(ctx context.Context, name string) error {
	mb, err := c.mailboxByName(ctx, name)
	if err != nil {
		return err
	}
	responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{
		name: "Mailbox/set",
		args: map[string]any{
			"accountId": c.accountID,
			"destroy":   []string{mb.ID},
		},
	})
	if err != nil {
		return fmt.Errorf("mail: delete folder %q: %w", name, err)
	}
	var result struct {
		NotDestroyed map[string]jmapError `json:"notDestroyed"`
	}
	if err := json.Unmarshal(responses[0].args, &result); err != nil {
		return fmt.Errorf("mail: delete folder %q: %w", name, err)
	}
	if jerr, ok := result.NotDestroyed[mb.ID]; ok {
		return fmt.Errorf("mail: delete folder %q: %w", name, jerr)
	}
	_, _ = c.listMailboxes(ctx, true)
	return nil
}

// ---------------------------------------------------------------------------
// Stable UIDs for JMAP email ids

// The UI addresses messages by a uint32 UID, as IMAP does, and keeps that UID
// across calls. JMAP ids are short strings, so every id gets a stable hash
// UID for the life of the page; a collision just moves to the next free slot.
var (
	uidMu   sync.Mutex
	uidToID = map[uint32]string{}
	idToUID = map[string]uint32{}
)

func uidForID(id string) uint32 {
	uidMu.Lock()
	defer uidMu.Unlock()
	if uid, ok := idToUID[id]; ok {
		return uid
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	uid := h.Sum32()
	if uid == 0 {
		uid = 1
	}
	for {
		if existing, taken := uidToID[uid]; !taken || existing == id {
			break
		}
		uid++
		if uid == 0 {
			uid = 1
		}
	}
	uidToID[uid] = id
	idToUID[id] = uid
	return uid
}

func idForUID(uid uint32) (string, bool) {
	uidMu.Lock()
	defer uidMu.Unlock()
	id, ok := uidToID[uid]
	return id, ok
}

func idsForUIDs(uids []uint32) []string {
	out := make([]string, 0, len(uids))
	seen := map[string]bool{}
	for _, uid := range uids {
		if id, ok := idForUID(uid); ok && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// downloadBlob fetches a blob (an attachment or inline image) by id.
func (c *Client) downloadBlob(ctx context.Context, blobID, name, mediaType string) ([]byte, error) {
	if strings.TrimSpace(blobID) == "" {
		return nil, errors.New("mail: blob id is empty")
	}
	endpoint := ""
	if c.downloadURL != "" {
		endpoint = strings.NewReplacer(
			"{accountId}", url.PathEscape(c.accountID),
			"{blobId}", url.PathEscape(blobID),
			"{name}", url.PathEscape(defaultString(name, "attachment")),
			"{type}", url.QueryEscape(defaultString(mediaType, "application/octet-stream")),
		).Replace(c.downloadURL)
	} else {
		endpoint = c.baseURL + "/jmap/download/" + url.PathEscape(c.accountID) + "/" + url.PathEscape(blobID) + "/" + url.PathEscape(defaultString(name, "attachment"))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("mail: build download request: %w", err)
	}
	req.SetBasicAuth(c.email, c.secret)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mail: download attachment: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("mail: download attachment failed: %s: %s", resp.Status, snippet(body))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("mail: read attachment: %w", err)
	}
	return data, nil
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
