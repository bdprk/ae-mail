package main

import (
	"context"
	"time"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo/ui"
)

// undoAction remembers the last move so a slip of the mouse can be undone.
type undoAction struct {
	message   Message
	from      string
	to        string
	expiresAt time.Time
}

// offerUndo puts a short-lived undo bar above the message list.
func (a *app) offerUndo(msg *Message, from, to string) {
	if msg == nil {
		return
	}
	copy := *msg
	copy.Folder = from
	// Server round-trips can take a few seconds; keep the offer long enough to
	// cover a slow IMAP move.
	a.undo = &undoAction{message: copy, from: from, to: to, expiresAt: time.Now().Add(12 * time.Second)}
	a.showUndo = true
}

func (a *app) undoBar(c *ui.Context) {
	if a.undo == nil || !a.showUndo {
		return
	}
	t := c.Theme()
	if time.Now().After(a.undo.expiresAt) {
		a.showUndo = false
		a.undo = nil
		return
	}
	remaining := time.Until(a.undo.expiresAt).Seconds()
	_ = remaining
	bar := ui.Row(c).Padding(12, 14).Gap(10).AlignItems(ui.Center).Background(t.SurfaceHover).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	bar.Children(func() {
		ui.Icon(c, icon("undo-2")).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, "已移走「"+truncate(a.undo.message.Subject, 28)+"」").FontSize(12).TextColor(t.TextMuted).Grow(1).SingleLine()
		if ui.Button(c, "撤销").Clicked() {
			a.undoMove()
		}
	})
	enterPose(c, bar, "undo-bar", 4)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func (a *app) undoMove() {
	u := a.undo
	if u == nil {
		return
	}
	a.undo = nil
	a.showUndo = false
	msg := u.message
	acc := a.accountByID(msg.AccountID)
	secret := ""
	if acc != nil {
		secret = a.secretForAccount(acc)
	}
	if secret == "" {
		a.err = "无法撤销：账户未登录"
		return
	}
	target := a.remoteForFolder(u.from)
	source := a.remoteForFolder(u.to)
	a.err = ""
	a.status = "正在撤销…"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		client, err := mail.Connect(ctx, toMailAccount(*acc), secret)
		if err == nil {
			defer client.Close()
			err = client.Move(ctx, source, msg.UID, target)
		}
		a.update(func() {
			if err != nil {
				a.err = connectionError(err)
				a.status = "撤销失败"
				return
			}
			if a.store != nil {
				go func() {
					cctx, ccancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer ccancel()
					_ = a.store.MoveMessage(cctx, msg.AccountID, u.to, msg.UID, u.from)
				}()
			}
			a.status = "已撤销"
			switch {
			case a.folder == "unified" && (u.from == "inbox" || u.from == "unified"):
				a.loadCachedMessages("unified")
				go a.syncUnified()
			case a.folder == u.from:
				a.insertMessage(msg)
			default:
				go a.loadFolder(a.folder)
			}
		})
	}()
}
