package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ae-mail/internal/mail"
	"ae-mail/internal/store"

	"github.com/egoist/mygo/ui"
)

// queuedMessage is the JSON stored in the outbox. Attachment data lives in
// files next to the queue row, so the database stays small.
type queuedMessage struct {
	AccountID  string         `json:"account_id"`
	From       mail.Address   `json:"from"`
	To         []mail.Address `json:"to"`
	Cc         []mail.Address `json:"cc"`
	Bcc        []mail.Address `json:"bcc"`
	Subject    string         `json:"subject"`
	Text       string         `json:"text"`
	HTML       string         `json:"html"`
	InReplyTo  []string       `json:"in_reply_to"`
	References []string       `json:"references"`
}

// isTransientSendError keeps permanent failures (a wrong password, a rejected
// recipient) out of the outbox; only network trouble deserves a retry.
func isTransientSendError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, needle := range []string{
		"timeout", "deadline exceeded", "connection refused", "connection reset",
		"broken pipe", "no such host", "network is unreachable", "i/o timeout",
		"temporary failure", "eof", "connection closed",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

// sendUndo is a message waiting out the short undo-send window.
type sendUndo struct {
	outboxID  string
	subject   string
	compose   *composeState
	expiresAt time.Time
}

// enqueueOutbox stores a message for a later attempt, copying attachments into
// the queue directory first.
func (a *app) enqueueOutbox(acc *Account, out mail.Outgoing) error {
	_, err := a.enqueueOutboxAfter(acc, out, 0)
	return err
}

// enqueueOutboxAfter is enqueueOutbox with a delay before the first attempt.
func (a *app) enqueueOutboxAfter(acc *Account, out mail.Outgoing, delay time.Duration) (string, error) {
	if a.store == nil || acc == nil {
		return "", fmt.Errorf("没有本地缓存")
	}
	id := fmt.Sprintf("q-%d", time.Now().UnixNano())
	dir, err := a.store.OutboxDir(id)
	if err != nil {
		return "", err
	}
	paths := make([]string, 0, len(out.Attachments))
	for i, att := range out.Attachments {
		name := fmt.Sprintf("%02d-%s", i+1, sanitizeFilename(att.Filename))
		target := filepath.Join(dir, name)
		if werr := os.WriteFile(target, att.Data, 0o600); werr != nil {
			return "", werr
		}
		paths = append(paths, target)
	}
	payload, err := json.Marshal(queuedMessage{
		AccountID:  acc.ID,
		From:       out.From,
		To:         out.To,
		Cc:         out.Cc,
		Bcc:        out.Bcc,
		Subject:    out.Subject,
		Text:       out.Text,
		HTML:       out.HTML,
		InReplyTo:  out.InReplyTo,
		References: out.References,
	})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	next := time.Now().Add(delay)
	if err := a.store.Enqueue(ctx, store.OutboxItem{
		ID:              id,
		AccountID:       acc.ID,
		Payload:         string(payload),
		AttachmentPaths: paths,
		CreatedAt:       time.Now(),
		NextAttempt:     next,
	}); err != nil {
		return "", err
	}
	return id, nil
}

// undoPendingSend takes a queued message back before the undo window ends and
// reopens the compose window with the original content.
func (a *app) undoPendingSend() {
	u := a.sendUndo
	if u == nil {
		return
	}
	a.sendUndo = nil
	a.showSendUndo = false
	if a.store != nil && u.outboxID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = a.store.RemoveOutbox(ctx, u.outboxID)
		cancel()
		if dir, err := a.store.OutboxDir(u.outboxID); err == nil {
			_ = os.RemoveAll(dir)
		}
	}
	if u.compose != nil {
		u.compose.finished = false
		u.compose.sending = false
		a.compose = u.compose
		a.showComposeWindow()
	}
	a.status = "已撤销发送"
	a.refreshOutboxCount()
	a.refresh()
}

// sendUndoBar is the short-lived "sending in a moment" strip above the list.
func (a *app) sendUndoBar(c *ui.Context) {
	if a.sendUndo == nil || !a.showSendUndo {
		return
	}
	if time.Now().After(a.sendUndo.expiresAt) {
		a.showSendUndo = false
		a.sendUndo = nil
		return
	}
	t := c.Theme()
	remaining := int(time.Until(a.sendUndo.expiresAt).Seconds() + 0.999)
	if remaining < 1 {
		remaining = 1
	}
	bar := ui.Row(c).FillWidth().Padding(7, 16).Gap(8).AlignItems(ui.Center).
		Background(ui.RGBA(47, 111, 237, 0.10))
	bar.Children(func() {
		ui.Icon(c, icon("send")).FontSize(13).TextColor(t.Accent)
		ui.Text(c, fmt.Sprintf("%d 秒后发送「%s」", remaining, truncate(a.sendUndo.subject, 22))).
			FontSize(11.5).TextColor(t.Text).Grow(1).SingleLine()
		if ui.Button(c, "撤销").FontSize(11).Padding(3, 8).Clicked() {
			a.undoPendingSend()
		}
	})
	enterPose(c, bar, "send-undo-bar", 4)
}

// retryOutbox sends what the queue holds and can send now.
func (a *app) retryOutbox() {
	if a.store == nil || a.retryingOutbox {
		return
	}
	a.retryingOutbox = true
	go func() {
		defer func() {
			a.retryingOutbox = false
			a.refreshOutboxCount()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		items, err := a.store.Outbox(ctx)
		cancel()
		if err != nil {
			return
		}
		for _, item := range items {
			if time.Now().Before(item.NextAttempt) {
				continue
			}
			acc := a.accountByID(item.AccountID)
			if acc == nil || acc.ID == "demo" {
				continue
			}
			secret := a.secretForAccount(acc)
			if secret == "" {
				continue
			}
			var q queuedMessage
			if json.Unmarshal([]byte(item.Payload), &q) != nil {
				continue
			}
			out := mail.Outgoing{
				From:       q.From,
				To:         q.To,
				Cc:         q.Cc,
				Bcc:        q.Bcc,
				Subject:    q.Subject,
				Text:       q.Text,
				HTML:       q.HTML,
				InReplyTo:  q.InReplyTo,
				References: q.References,
			}
			for _, path := range item.AttachmentPaths {
				data, rerr := os.ReadFile(path)
				if rerr != nil {
					continue
				}
				out.Attachments = append(out.Attachments, mail.Attachment{
					Filename: stripAttachmentPrefix(filepath.Base(path)),
					Size:     len(data),
					Data:     data,
				})
			}
			sendCtx, sendCancel := context.WithTimeout(context.Background(), 60*time.Second)
			serr := mail.Send(sendCtx, toMailAccount(*acc), secret, out)
			sendCancel()
			if serr == nil {
				removeCtx, removeCancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = a.store.RemoveOutbox(removeCtx, item.ID)
				removeCancel()
				if dir, derr := a.store.OutboxDir(item.ID); derr == nil {
					_ = os.RemoveAll(dir)
				}
				a.update(func() {
					if a.status == "未连接" || a.status == "刚刚同步" {
						a.status = "发件箱已清空"
					}
					a.refresh()
				})
				continue
			}
			attempts := item.Attempts + 1
			next := time.Now().Add(outboxBackoff(attempts))
			markCtx, markCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = a.store.MarkOutboxAttempt(markCtx, item.ID, attempts, serr.Error(), next)
			markCancel()
			a.update(func() {
				a.err = "发件箱发送失败：" + connectionError(serr)
			})
		}
	}()
}

func outboxBackoff(attempts int) time.Duration {
	switch {
	case attempts <= 1:
		return time.Minute
	case attempts == 2:
		return 5 * time.Minute
	case attempts == 3:
		return 15 * time.Minute
	case attempts == 4:
		return time.Hour
	case attempts < 8:
		return 6 * time.Hour
	}
	return 24 * time.Hour
}

// refreshOutboxCount updates the queue badge in the sidebar.
func (a *app) refreshOutboxCount() {
	if a.store == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		items, err := a.store.Outbox(ctx)
		if err != nil {
			return
		}
		count := len(items)
		a.update(func() {
			if a.outboxCount != count {
				a.outboxCount = count
				a.refresh()
			}
		})
	}()
}
