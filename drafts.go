package main

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ae-mail/internal/mail"
	"ae-mail/internal/store"
)

// saveDraft snapshots the compose window into the cache. It is called when the
// window closes, when the user cancels, and after a failed send, so a message
// is never lost by closing the window.
func (a *app) saveDraft(co *composeState) {
	if a.store == nil || co == nil || co.sending || co.finished || co.draftSaved {
		return
	}
	if strings.TrimSpace(co.to) == "" &&
		strings.TrimSpace(co.cc) == "" &&
		strings.TrimSpace(co.bcc) == "" &&
		strings.TrimSpace(co.subject) == "" &&
		strings.TrimSpace(co.body) == "" &&
		len(co.attachments) == 0 {
		return
	}
	if co.draftID == "" {
		co.draftID = fmt.Sprintf("d-%d", time.Now().UnixNano())
	}
	co.draftSaved = true
	accountID := co.draftAccountID
	if accountID == "" && co.account != nil {
		accountID = co.account.ID
	}
	if accountID == "" {
		if acc := a.activeAccountValue(); acc != nil {
			accountID = acc.ID
		}
	}
	attachments := append([]mail.Attachment(nil), co.attachments...)
	sourcePaths := append([]string(nil), co.attachmentPaths...)
	id := co.draftID
	dir := filepath.Join(a.cacheDir, "drafts", id)
	payload := store.Draft{
		ID:        id,
		AccountID: accountID,
		To:        co.to,
		Cc:        co.cc,
		Bcc:       co.bcc,
		Subject:   co.subject,
		Body:      co.body,
		UpdatedAt: time.Now(),
	}
	if co.original != nil && co.original.MessageID() != "" {
		payload.InReplyTo = []string{co.original.MessageID()}
		payload.References = []string{co.original.MessageID()}
	}

	go func() {
		paths := make([]string, 0, len(attachments))
		if len(attachments) > 0 && a.cacheDir != "" {
			if err := os.MkdirAll(dir, 0o700); err == nil {
				for i, att := range attachments {
					name := fmt.Sprintf("%02d-%s", i+1, sanitizeFilename(att.Filename))
					target := filepath.Join(dir, name)
					if err := os.WriteFile(target, att.Data, 0o600); err != nil {
						continue
					}
					paths = append(paths, target)
				}
			}
		}
		if len(paths) == 0 {
			paths = sourcePaths
		}
		payload.AttachmentPaths = paths
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = a.store.SaveDraft(ctx, payload)
		a.update(func() {
			if a.folder == "drafts" {
				a.loadCachedMessages("drafts")
				a.refresh()
			}
		})
	}()
}

func stripAttachmentPrefix(name string) string {
	if i := strings.IndexByte(name, '-'); i > 0 {
		prefix := name[:i]
		digits := true
		for _, r := range prefix {
			if r < '0' || r > '9' {
				digits = false
				break
			}
		}
		if digits {
			return name[i+1:]
		}
	}
	return name
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', 0:
			return '-'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "attachment"
	}
	return name
}

// openDraftMessage loads a cached draft into a new compose window.
func (a *app) openDraftMessage(msg *Message) {
	if msg == nil || a.store == nil {
		return
	}
	id := draftIDFromMessage(*msg)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		d, ok, err := a.store.Draft(ctx, id)
		if err != nil || !ok {
			// A draft without a database row (demo mail, imported data) still
			// opens with what the list knows.
			a.update(func() {
				if strings.TrimSpace(msg.Subject) == "" && strings.TrimSpace(msg.Body) == "" {
					a.err = "草稿已不存在"
					return
				}
				a.compose = &composeState{
					account:        a.accountByID(msg.AccountID),
					mode:           "new",
					draftAccountID: msg.AccountID,
					to:             strings.Join(msg.To, ", "),
					subject:        msg.Subject,
					body:           msg.Body,
				}
				a.showComposeWindow()
			})
			return
		}
		var attachments []mail.Attachment
		var paths []string
		for _, path := range d.AttachmentPaths {
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				continue
			}
			contentType := mime.TypeByExtension(filepath.Ext(path))
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			attachments = append(attachments, mail.Attachment{
				Filename:    stripAttachmentPrefix(filepath.Base(path)),
				ContentType: contentType,
				Size:        len(data),
				Data:        data,
			})
			paths = append(paths, path)
		}
		a.update(func() {
			a.compose = &composeState{
				account:         a.accountByID(d.AccountID),
				mode:            "new",
				draftID:         d.ID,
				draftAccountID:  d.AccountID,
				to:              d.To,
				cc:              d.Cc,
				bcc:             d.Bcc,
				subject:         d.Subject,
				body:            d.Body,
				showCc:          d.Cc != "" || d.Bcc != "",
				attachments:     attachments,
				attachmentPaths: paths,
				draftSaved:      false,
			}
			a.showComposeWindow()
		})
	}()
}

// deleteDraft removes a draft once it has been sent or discarded.
func (a *app) deleteDraft(id string) {
	if a.store == nil || id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = a.store.DeleteDraft(ctx, id)
	cancel()
	go func() {
		if a.cacheDir != "" {
			_ = os.RemoveAll(filepath.Join(a.cacheDir, "drafts", id))
		}
	}()
}

// dropComposeWindow closes the compose window without saving.
func (a *app) dropComposeWindow() {
	if a.composeWin != nil {
		a.composeWin.Close()
	}
	a.composeWin = nil
	a.compose = nil
	if a.folder == "drafts" {
		a.loadCachedMessages("drafts")
		a.refresh()
	}
}

// discardDraft deletes the currently edited draft and closes the window.
func (a *app) discardDraft() {
	co := a.compose
	if co == nil {
		return
	}
	id := co.draftID
	co.finished = true
	a.deleteDraft(id)
	a.dropComposeWindow()
	a.status = "已删除草稿"
}
