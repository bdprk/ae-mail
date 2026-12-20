package jmap

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"ae-mail/internal/mail"
)

// upload posts a raw RFC 5322 message as a blob and returns its blob id.
func (c *Client) upload(ctx context.Context, raw []byte) (string, error) {
	endpoint := ""
	if c.uploadURL != "" {
		endpoint = strings.ReplaceAll(c.uploadURL, "{accountId}", url.PathEscape(c.accountID))
	} else {
		endpoint = c.baseURL + "/jmap/upload/" + url.PathEscape(c.accountID) + "/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("mail: build upload request: %w", err)
	}
	req.SetBasicAuth(c.email, c.secret)
	req.Header.Set("Content-Type", "message/rfc822")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("mail: upload message: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("mail: read upload response: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("mail: upload message failed: %s: %s", resp.Status, snippet(body))
	}
	var result struct {
		BlobID string `json:"blobId"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("mail: decode upload response: %w", err)
	}
	if result.BlobID == "" {
		return "", fmt.Errorf("mail: upload returned no blob id")
	}
	return result.BlobID, nil
}

// identity returns the submission identity to send from: the account's own
// identity when it has one, otherwise the first.
func (c *Client) identity(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.identityID != "" {
		id := c.identityID
		c.mu.Unlock()
		return id, nil
	}
	c.mu.Unlock()

	responses, err := c.call(ctx, []string{capCore, capMail, capSubmission}, apiCall{
		name: "Identity/get",
		args: map[string]any{"accountId": c.accountID},
	})
	if err != nil {
		return "", fmt.Errorf("mail: load sender identity: %w", err)
	}
	var result struct {
		List []struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"list"`
	}
	if err := json.Unmarshal(responses[0].args, &result); err != nil {
		return "", fmt.Errorf("mail: decode sender identity: %w", err)
	}
	if len(result.List) == 0 {
		return "", fmt.Errorf("mail: this account has no sender identity")
	}
	id := result.List[0].ID
	for _, identity := range result.List {
		if strings.EqualFold(strings.TrimSpace(identity.Email), strings.TrimSpace(c.account.Email)) {
			id = identity.ID
			break
		}
	}
	c.mu.Lock()
	c.identityID = id
	c.mu.Unlock()
	return id, nil
}

// sentCopyMailbox picks where the sent copy lives: Sent when the server has
// one, otherwise Drafts (temporary, removed after submission).
func (c *Client) sentCopyMailbox(ctx context.Context) (Mailbox, bool, error) {
	mailboxes, err := c.listMailboxes(ctx, true)
	if err != nil {
		return Mailbox{}, false, err
	}
	for _, mb := range mailboxes {
		if strings.EqualFold(mb.role(), "sent") {
			return mb, false, nil
		}
	}
	for _, mb := range mailboxes {
		if strings.EqualFold(mb.role(), "drafts") {
			return mb, true, nil
		}
	}
	if len(mailboxes) > 0 {
		return mailboxes[0], true, nil
	}
	return Mailbox{}, false, fmt.Errorf("mail: no mailbox to keep the sent copy")
}

// Send submits out over JMAP: upload the RFC 5322 message, keep a copy in Sent
// and hand it to the server's submission endpoint.
func (c *Client) Send(ctx context.Context, out mail.Outgoing) error {
	if strings.TrimSpace(out.From.Email) == "" {
		out.From.Email = c.account.Email
		if strings.TrimSpace(out.From.Name) == "" {
			out.From.Name = c.account.Name
		}
	}
	if len(out.To)+len(out.Cc)+len(out.Bcc) == 0 {
		return fmt.Errorf("%w: no recipients", mail.ErrInvalidAccount)
	}
	raw, err := mail.BuildRawMessage(out)
	if err != nil {
		return err
	}
	blobID, err := c.upload(ctx, raw)
	if err != nil {
		return err
	}
	copyMailbox, temporaryCopy, err := c.sentCopyMailbox(ctx)
	if err != nil {
		return err
	}
	responses, err := c.call(ctx, []string{capCore, capMail}, apiCall{
		name: "Email/import",
		args: map[string]any{
			"accountId": c.accountID,
			"emails": map[string]any{
				"sent1": map[string]any{
					"blobId":     blobID,
					"mailboxIds": map[string]bool{copyMailbox.ID: true},
					"keywords":   map[string]bool{"$seen": true},
				},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("mail: save sent copy: %w", err)
	}
	var importResult struct {
		Created    map[string]struct{ ID string `json:"id"` } `json:"created"`
		NotCreated map[string]jmapError                       `json:"notCreated"`
	}
	if err := json.Unmarshal(responses[0].args, &importResult); err != nil {
		return fmt.Errorf("mail: decode sent copy: %w", err)
	}
	if jerr, ok := importResult.NotCreated["sent1"]; ok {
		return fmt.Errorf("mail: save sent copy: %w", jerr)
	}
	emailID := importResult.Created["sent1"].ID
	if emailID == "" {
		return fmt.Errorf("mail: save sent copy: server created no message")
	}

	identityID, err := c.identity(ctx)
	if err != nil {
		_ = c.destroy(ctx, []string{emailID})
		return err
	}
	recipients := make([]map[string]any, 0, len(out.To)+len(out.Cc)+len(out.Bcc))
	seen := map[string]bool{}
	for _, list := range [][]mail.Address{out.To, out.Cc, out.Bcc} {
		for _, address := range list {
			email := strings.TrimSpace(address.Email)
			if email == "" || seen[strings.ToLower(email)] {
				continue
			}
			seen[strings.ToLower(email)] = true
			recipients = append(recipients, map[string]any{"email": email})
		}
	}
	if len(recipients) == 0 {
		_ = c.destroy(ctx, []string{emailID})
		return fmt.Errorf("%w: no recipients", mail.ErrInvalidAccount)
	}

	responses, err = c.call(ctx, []string{capCore, capMail, capSubmission}, apiCall{
		name: "EmailSubmission/set",
		args: map[string]any{
			"accountId": c.accountID,
			"create": map[string]any{
				"sub1": map[string]any{
					"emailId":    emailID,
					"identityId": identityID,
					"envelope": map[string]any{
						"mailFrom": map[string]any{"email": strings.TrimSpace(out.From.Email)},
						"rcptTo":   recipients,
					},
				},
			},
		},
	})
	if err != nil {
		_ = c.destroy(ctx, []string{emailID})
		return fmt.Errorf("mail: send message: %w", err)
	}
	var submitResult struct {
		NotCreated map[string]jmapError `json:"notCreated"`
	}
	if err := json.Unmarshal(responses[0].args, &submitResult); err != nil {
		_ = c.destroy(ctx, []string{emailID})
		return fmt.Errorf("mail: decode send result: %w", err)
	}
	if jerr, ok := submitResult.NotCreated["sub1"]; ok {
		_ = c.destroy(ctx, []string{emailID})
		return fmt.Errorf("mail: send message: %w", jerr)
	}
	if temporaryCopy {
		_ = c.destroy(ctx, []string{emailID})
	}
	return nil
}
