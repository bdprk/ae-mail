package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo/ui"
)

// bulkBar is the selection toolbar that appears above the message list when
// more than one message is chosen. It keeps every action visible and gives the
// user one place to clear the selection.
func (a *app) bulkBar(c *ui.Context) {
	n := a.selectedIDs.Len()
	if n < 2 {
		return
	}
	t := c.Theme()
	bar := ui.Row(c).FillWidth().Padding(8, 16).Gap(4).AlignItems(ui.Center).
		Background(uiAccentSoft(t))
	bar.Children(func() {
		ui.Text(c, fmt.Sprintf("已选 %d 封", n)).FontSize(12).FontWeight(600).SingleLine().Width(72)
		ui.Spacer(c)
		a.bulkIconButton(c, "check", "标记已读", func() { a.bulkSeen(true) })
		a.bulkIconButton(c, "mail", "标记未读", func() { a.bulkSeen(false) })
		star := ui.ButtonBase(c).Label("星标").Tooltip("星标").Width(28).Height(28).Center()
		starBg := ui.Transparent
		if star.Hovered() {
			starBg = t.SurfaceHover
		}
		star.Background(star.AnimateColor("bulk-star-bg", starBg, motionAnim(motionFast)))
		star.Radius(8).Children(func() {
			ui.Icon(c, icon("star")).FontSize(14).TextColor(t.TextMuted)
		})
		star.Menu(func(m *ui.Menu) {
			if m.Item("加星标").Chosen() {
				a.bulkStar(true)
			}
			if m.Item("取消星标").Chosen() {
				a.bulkStar(false)
			}
		})
		if a.folder != "trash" {
			a.bulkIconButton(c, "archive", "归档", func() { a.bulkMove("archive") })
		}
		deleteLabel := "删除"
		if a.folder == "trash" {
			deleteLabel = "永久删除"
		}
		a.bulkIconButton(c, "trash-2", deleteLabel, func() { a.bulkMove("trash") })
		move := ui.ButtonBase(c).Label("移动").Tooltip("移动到文件夹").Width(28).Height(28).Center()
		moveBg := ui.Transparent
		if move.Hovered() {
			moveBg = t.SurfaceHover
		}
		move.Background(move.AnimateColor("bulk-move-bg", moveBg, motionAnim(motionFast)))
		move.Radius(8).Children(func() {
			ui.Icon(c, icon("folder")).FontSize(14).TextColor(t.TextMuted)
		})
		move.Menu(func(m *ui.Menu) {
			for _, f := range a.folders {
				if f.ID == a.folder || f.ID == "unified" || f.ID == "starred" || f.ID == "drafts" {
					continue
				}
				f := f
				if m.Item(f.Name).Chosen() {
					a.bulkMove(f.ID)
				}
			}
		})
		a.bulkIconButton(c, "x", "取消选择", func() {
			a.selectedIDs.Clear()
			a.refresh()
		})
	})
	enterScaleFade(c, bar, "bulk-bar")
}

func (a *app) bulkIconButton(c *ui.Context, iconName, label string, fn func()) {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Width(28).Height(28).Center()
	bg := ui.Transparent
	if b.Hovered() {
		bg = t.SurfaceHover
	}
	b.Background(b.AnimateColor("bulk-action-bg", bg, motionAnim(motionFast)))
	b.Radius(8).Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(14).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		fn()
	}
}

func (a *app) selectedMessages() []Message {
	ids := map[string]bool{}
	for id := range a.selectedIDs.All() {
		ids[id] = true
	}
	if len(ids) == 0 {
		return nil
	}
	msgs := a.displayedMessages()
	out := make([]Message, 0, len(ids))
	for _, msg := range msgs {
		if ids[msg.ID] {
			out = append(out, msg)
		}
	}
	return out
}

// bulkSeen marks every chosen message read or unread locally, then applies the
// flag on the server in one connection per account/folder group.
func (a *app) bulkSeen(seen bool) {
	msgs := a.selectedMessages()
	if len(msgs) == 0 {
		return
	}
	for _, msg := range msgs {
		wasUnread := msg.Unread
		a.applySeenLocal(msg.ID, seen)
		if seen && wasUnread {
			a.bumpFolderUnread(a.folderFor(&msg), -1)
		} else if !seen && !wasUnread {
			a.bumpFolderUnread(a.folderFor(&msg), 1)
		}
		if a.store != nil && msg.AccountID != "demo" {
			msg := msg
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				_ = a.store.SetSeen(ctx, msg.AccountID, a.folderFor(&msg), msg.UID, seen)
			}()
		}
	}
	a.selectedIDs.Clear()
	a.status = "已更新选中邮件"
	a.refresh()
	a.bulkServerFlag(msgs, "\\Seen", seen)
}

func (a *app) bulkStar(value bool) {
	msgs := a.selectedMessages()
	if len(msgs) == 0 {
		return
	}
	for _, msg := range msgs {
		a.applyStarLocal(msg.ID, value)
		if !value && a.folder == "starred" {
			a.removeMessage(msg.ID)
		}
		if a.store != nil && msg.AccountID != "demo" {
			msg := msg
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				_ = a.store.SetFlagged(ctx, msg.AccountID, a.folderFor(&msg), msg.UID, value)
			}()
		}
	}
	a.selectedIDs.Clear()
	a.status = "已更新星标"
	a.refresh()
	a.bulkServerFlag(msgs, "flagged", value)
}

func (a *app) bulkMove(targetID string) {
	msgs := a.selectedMessages()
	if len(msgs) == 0 {
		return
	}
	var target *Folder
	for i := range a.folders {
		if a.folders[i].ID == targetID {
			target = &a.folders[i]
			break
		}
	}
	if target == nil {
		a.err = "找不到目标文件夹"
		return
	}
	if target.ID == a.folder {
		// Deleting in the trash is the final one.
		if target.ID == "trash" {
			a.bulkDeleteForever()
			return
		}
		a.selectedIDs.Clear()
		a.status = "已位于" + target.Name
		a.refresh()
		return
	}
	targetRemote := a.remoteForFolder(target.ID)
	for _, msg := range msgs {
		a.removeMessage(msg.ID)
	}
	a.selectedIDs.Clear()
	a.status = "已移动到" + target.Name
	a.refresh()

	// Demo messages have no server to update.
	if msgs[0].AccountID == "demo" {
		return
	}
	type groupKey struct{ account, folder string }
	groups := map[groupKey][]Message{}
	for _, msg := range msgs {
		if msg.AccountID == "demo" {
			continue
		}
		key := groupKey{msg.AccountID, a.folderFor(&msg)}
		groups[key] = append(groups[key], msg)
	}
	for key, group := range groups {
		key, group := key, group
		go func() {
			acc := a.accountByID(key.account)
			if acc == nil {
				return
			}
			secret := a.secretForAccount(acc)
			if secret == "" {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			remote := a.remoteForFolder(key.folder)
			uids := make([]uint32, 0, len(group))
			for _, msg := range group {
				uids = append(uids, msg.UID)
			}
			err := a.withIMAP(ctx, *acc, secret, func(client *mail.Client) error {
				moveErr := client.MoveBatch(ctx, remote, uids, targetRemote)
				if moveErr != nil && isStandardFolder(target.ID) {
					if cerr := client.CreateFolder(ctx, targetRemote); cerr == nil {
						moveErr = client.MoveBatch(ctx, remote, uids, targetRemote)
					}
				}
				return moveErr
			})
			if err != nil {
				a.update(func() {
					for _, msg := range group {
						a.insertMessage(msg)
					}
					a.err = connectionError(err)
					a.status = "移动失败"
					a.refresh()
				})
				return
			}
			if a.store != nil {
				for _, msg := range group {
					uid := msg.UID
					sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
					_ = a.store.MoveMessage(sctx, key.account, key.folder, uid, target.ID)
					scancel()
				}
			}
		}()
	}
}

// bulkDeleteForever removes the chosen messages for good, as Delete does in
// the trash: the server expunges them, so there is no undo.
func (a *app) bulkDeleteForever() {
	msgs := a.selectedMessages()
	if len(msgs) == 0 {
		return
	}
	for _, msg := range msgs {
		a.removeMessage(msg.ID)
	}
	a.selectedIDs.Clear()
	a.status = "已永久删除"
	a.refresh()

	type groupKey struct{ account, folder, remote string }
	groups := map[groupKey][]Message{}
	for _, msg := range msgs {
		if msg.AccountID == "demo" {
			continue
		}
		folder := a.folderFor(&msg)
		key := groupKey{msg.AccountID, folder, a.remoteForFolder(folder)}
		groups[key] = append(groups[key], msg)
	}
	for key, group := range groups {
		key, group := key, group
		go func() {
			acc := a.accountByID(key.account)
			if acc == nil {
				return
			}
			secret := a.secretForAccount(acc)
			if secret == "" {
				return
			}
			uids := make([]uint32, 0, len(group))
			for _, msg := range group {
				uids = append(uids, msg.UID)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			err := a.withIMAP(ctx, *acc, secret, func(client *mail.Client) error {
				return client.Delete(ctx, key.remote, uids)
			})
			a.update(func() {
				if err != nil {
					for _, msg := range group {
						a.insertMessage(msg)
					}
					a.err = connectionError(err)
					a.status = "删除失败"
					a.refresh()
					return
				}
				if a.store != nil {
					for _, msg := range group {
						uid := msg.UID
						go func() {
							sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
							defer scancel()
							_ = a.store.DeleteMessage(sctx, key.account, key.folder, uid)
						}()
					}
				}
			})
		}()
	}
}

// bulkServerFlag updates a flag on the server once per account/folder group.
func (a *app) bulkServerFlag(msgs []Message, flag string, value bool) {
	type groupKey struct{ account, folder string }
	groups := map[groupKey][]Message{}
	for _, msg := range msgs {
		if msg.AccountID == "demo" {
			continue
		}
		key := groupKey{msg.AccountID, a.folderFor(&msg)}
		groups[key] = append(groups[key], msg)
	}
	for key, group := range groups {
		key, group := key, group
		go func() {
			acc := a.accountByID(key.account)
			if acc == nil {
				return
			}
			secret := a.secretForAccount(acc)
			if secret == "" {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			remote := a.remoteForFolder(key.folder)
			uids := make([]uint32, 0, len(group))
			for _, msg := range group {
				uids = append(uids, msg.UID)
			}
			if err := a.withIMAP(ctx, *acc, secret, func(client *mail.Client) error {
				return client.SetFlagBatch(ctx, remote, uids, flag, value)
			}); err != nil {
				a.update(func() { a.err = connectionError(err) })
				return
			}
		}()
	}
}

func (a *app) applySeenLocal(id string, seen bool) {
	for i := range a.messages {
		if a.messages[i].ID == id {
			a.messages[i].Unread = !seen
		}
	}
	for i := range a.searchHits {
		if a.searchHits[i].ID == id {
			a.searchHits[i].Unread = !seen
		}
	}
}

func (a *app) applyStarLocal(id string, value bool) {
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
}

func bulkSummary(msgs []Message) string {
	if len(msgs) == 0 {
		return ""
	}
	if len(msgs) == 1 {
		return strings.TrimSpace(msgs[0].Subject)
	}
	return fmt.Sprintf("%d 封邮件", len(msgs))
}
