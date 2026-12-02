package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo/ui"
)

func (a *app) readingView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		msg := a.selectedMessage()
		if msg == nil {
			ui.Column(c).Fill().Center().Gap(10).Children(func() {
				ui.Box(c).Size(64, 64).Radius(20).Background(t.SurfaceHover).Center().Children(func() {
					ui.Icon(c, icon("mail")).FontSize(28).TextColor(t.TextMuted)
				})
				ui.Text(c, "选择一封邮件开始阅读").FontSize(15).TextColor(t.TextMuted)
				ui.Text(c, "邮件会缓存到本机，离线也能查看").FontSize(12).TextColor(t.TextMuted)
			})
			return
		}

		if !isDraftMessage(*msg) {
			// Mark read once per selection: marking a message unread again must
			// not be undone by the next frame.
			if a.readCursor != msg.ID {
				a.readCursor = msg.ID
				a.readDone = false
			}
			a.touchRead(msg)
		}
		a.readingHeader(c, msg)
		ui.Divider(c)
		if !isDraftMessage(*msg) && msg.Body == "" && msg.HTML == "" && msg.AccountID != "demo" {
			a.ensureBody(msg)
			key := msg.ID
			if key == "" {
				key = fmt.Sprintf("%s:%d", msg.AccountID, msg.UID)
			}
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).MaxWidth(760).Padding(28, 30).Gap(10).Children(func() {
					if err := a.bodyErr[key]; err != "" {
						ui.Text(c, err).FontSize(12).TextColor(t.Danger).Wrap()
						if ui.Button(c, "重试").Clicked() {
							delete(a.bodyErr, key)
							delete(a.loadingBody, key)
							a.win.Invalidate()
						}
					} else {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							spin := ui.Icon(c, icon("loader-circle")).FontSize(15).TextColor(t.TextMuted)
							spin.Rotate(spin.Loop("spin", time.Second, ui.Linear) * 360)
							ui.Text(c, "正在加载邮件…").FontSize(12.5).TextColor(t.TextMuted)
						})
					}
				})
			})
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).MaxWidth(760).Padding(28, 30).Gap(14).Children(func() {
				for _, para := range strings.Split(strings.ReplaceAll(msg.Body, "\r\n", "\n"), "\n\n") {
					para = strings.TrimSpace(para)
					if para == "" {
						continue
					}
					ui.Text(c, para).FontSize(14).LineHeight(1.55).Selectable().Wrap()
				}
				if msg.HasFiles && !isDraftMessage(*msg) {
					ui.Box(c).Padding(12).Radius(10).Background(t.SurfaceHover).Border(1, t.Border).Children(func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(32, 32).Radius(8).Background(t.Surface).Center().Children(func() {
								ui.Icon(c, icon("paperclip")).FontSize(16).TextColor(t.TextMuted)
							})
							ui.Column(c).Gap(1).Children(func() {
								ui.Text(c, "附件").FontSize(13).Bold()
								ui.Text(c, "原邮件带有附件，可在原客户端下载").FontSize(11.5).TextColor(t.TextMuted)
							})
						})
					})
				}
			})
		})
	})
}

func (a *app) readingHeader(c *ui.Context, msg *Message) {
	t := c.Theme()
	draft := isDraftMessage(*msg)
	ui.Column(c).Padding(20, 24, 16, 28).Gap(14).Children(func() {
		ui.Row(c).AlignItems(ui.Start).Gap(12).Children(func() {
			ui.Text(c, msg.Subject).FontSize(20).Bold().Wrap().Grow(1)
			if draft {
				if ui.PrimaryButton(c, "继续编辑").Clicked() {
					a.openDraftMessage(msg)
				}
				if ui.Button(c, "删除草稿").Clicked() {
					a.deleteDraft(draftIDFromMessage(*msg))
					a.removeMessage(msg.ID)
					a.status = "已删除草稿"
					a.win.Invalidate()
				}
				return
			}
			ui.Toolbar(c, func() {
				a.iconButton(c, "reply", "回复", func() { a.openReply(msg, false) })
				a.iconButton(c, "reply-all", "全部回复", func() { a.openReply(msg, true) })
				a.iconButton(c, "forward", "转发", func() { a.openForward(msg) })
				starColor := t.Text
				if msg.Starred {
					starColor = t.Warning
				}
				ui.Button(c, "").Label("星标").Tooltip("切换星标").Children(func() {
					ui.Icon(c, icon("star")).FontSize(16).TextColor(starColor)
				}).OnClick(func() { a.toggleStarByID(msg.ID) })
				a.iconButton(c, "mail", "标记未读", func() { a.setSeenByID(msg, false) })
				a.iconButton(c, "archive", "归档", func() { a.moveMessage(msg, "archive") })
				a.iconButton(c, "trash-2", "删除", func() { a.moveMessage(msg, "trash") })
				a.moveMenu(c, msg)
			}).Label("邮件操作")
		})
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			avatarName := msg.FromName
			if draft {
				avatarName = "草稿"
			}
			ui.Avatar(c, avatarName, nil).Size(38, 38)
			ui.Column(c).Gap(2).Children(func() {
				if draft {
					ui.Text(c, "草稿").FontSize(13.5).Bold()
					ui.Text(c, "收件人："+strings.Join(msg.To, "、")).FontSize(11.5).TextColor(t.TextMuted)
				} else {
					ui.Text(c, msg.FromName).FontSize(13.5).Bold()
					ui.Text(c, msg.FromEmail).FontSize(11.5).TextColor(t.TextMuted)
					if a.folderFor(msg) == "sent" && len(msg.To) > 0 {
						// On sent mail the recipient is the address worth showing.
						ui.Text(c, "收件人："+strings.Join(msg.To, "、")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					}
				}
			})
			ui.Spacer(c)
			ui.Text(c, formatFullTime(msg.Date)).FontSize(11.5).TextColor(t.TextMuted)
		})
	})
}

// moveMenu lists every server folder the message can move to.
func (a *app) moveMenu(c *ui.Context, msg *Message) {
	ui.MenuButton(c, "移动", func(m *ui.Menu) {
		current := a.folderFor(msg)
		for _, f := range a.folders {
			if f.ID == current || f.ID == "unified" || f.ID == "starred" || f.ID == "drafts" {
				continue
			}
			f := f
			if m.Item(f.Name).Chosen() {
				a.moveMessage(msg, f.ID)
			}
		}
		if len(a.folders) == 0 {
			m.Item("没有可用文件夹").Disabled(true)
		}
	})
}

func (a *app) iconButton(c *ui.Context, iconName, label string, fn func()) {
	ui.Button(c, "").Label(label).Tooltip(label).Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(16)
	}).OnClick(fn)
}

func (a *app) toggleStarByID(id string) {
	msg := a.messageByID(id)
	if msg == nil {
		return
	}
	value := !msg.Starred
	msg.Starred = value
	a.applyStar(id, msg.AccountID, msg.UID, value)
	if value {
		a.status = "已加星标"
	} else {
		a.status = "已取消星标"
	}
	accountID := msg.AccountID
	if a.store != nil && accountID != "demo" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_ = a.store.SetFlagged(ctx, accountID, a.folderFor(msg), msg.UID, value)
		}()
	}
	if accountID == "demo" {
		return
	}
	acc := a.accountByID(accountID)
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		return
	}
	folder := a.remoteForFolder(a.folderFor(msg))
	uid := msg.UID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		client, err := mail.Connect(ctx, toMailAccount(*acc), secret)
		if err == nil {
			defer client.Close()
			err = client.SetFlag(ctx, folder, uid, "flagged", value)
		}
		a.win.Update(func() {
			if err != nil {
				a.err = connectionError(err)
				a.applyStar(id, accountID, uid, !value)
				a.win.Invalidate()
			}
		})
	}()
}

func (a *app) messageByID(id string) *Message {
	for i := range a.messages {
		if a.messages[i].ID == id {
			return &a.messages[i]
		}
	}
	for i := range a.searchHits {
		if a.searchHits[i].ID == id {
			return &a.searchHits[i]
		}
	}
	return nil
}

func (a *app) applyStar(id, accountID string, uid uint32, value bool) {
	for i := range a.messages {
		if a.messages[i].ID == id {
			a.messages[i].Starred = value
		}
	}
	for i := range a.searchHits {
		if a.searchHits[i].ID == id {
			a.searchHits[i].Starred = value
		}
	}
	if a.folder == "starred" && !value {
		a.removeMessage(id)
	}
	a.win.Invalidate()
}

// setSeenByID marks a message read or unread here and on the server.
func (a *app) setSeenByID(msg *Message, seen bool) {
	if msg == nil {
		return
	}
	id, accountID, uid := msg.ID, msg.AccountID, msg.UID
	folder := a.folderFor(msg)
	wasUnread := msg.Unread
	setLocal := func(value bool) {
		for i := range a.messages {
			if a.messages[i].ID == id {
				a.messages[i].Unread = !value
			}
		}
		for i := range a.searchHits {
			if a.searchHits[i].ID == id {
				a.searchHits[i].Unread = !value
			}
		}
		if !seen {
			a.status = "已标记为未读"
		}
		a.win.Invalidate()
	}
	setLocal(seen)
	if !seen {
		// Keep the reading pane from marking it read again right away.
		a.readDone = true
	}
	if seen && wasUnread {
		a.bumpFolderUnread(folder, -1)
	} else if !seen && !wasUnread {
		a.bumpFolderUnread(folder, 1)
	}
	if accountID == "demo" {
		return
	}
	if a.store != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_ = a.store.SetSeen(ctx, accountID, folder, uid, seen)
		}()
	}
	acc := a.accountByID(accountID)
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		return
	}
	remote := a.remoteForFolder(folder)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		client, err := mail.Connect(ctx, toMailAccount(*acc), secret)
		if err == nil {
			defer client.Close()
			err = client.SetFlag(ctx, remote, uid, "\\Seen", seen)
		}
		if err != nil {
			a.win.Update(func() {
				a.err = connectionError(err)
			})
		}
	}()
}
