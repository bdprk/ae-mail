package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *app) messageListView(c *ui.Context) {
	t := c.Theme()
	a.ensureSearch()
	msgs := a.displayedMessages()
	if a.search != a.lastSearch || a.filter != a.lastFilter {
		a.lastSearch, a.lastFilter = a.search, a.filter
		a.selectedIDs.Clear()
	}
	if a.selected >= len(msgs) {
		a.selected = len(msgs) - 1
	}
	if a.selected < 0 && len(msgs) > 0 {
		a.selected = 0
	}
	a.list.Key = func(i int) any { return msgs[i].ID }
	a.list.Label = func(i int) string { return msgs[i].Subject }
	a.list.Selected = &a.selected

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		ui.Column(c).Padding(18, 20, 10, 20).Gap(9).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				title := "收件箱"
				if strings.TrimSpace(a.search) != "" {
					title = "搜索结果"
				} else {
					for _, f := range a.folders {
						if f.ID == a.folder {
							title = f.Name
						}
					}
				}
				ui.Text(c, title).FontSize(20).Bold().SingleLine()
				if a.searching {
					ui.Text(c, "搜索中…").FontSize(12).TextColor(t.TextMuted)
				} else {
					ui.Text(c, fmt.Sprintf("%d 封", len(msgs))).FontSize(12).TextColor(t.TextMuted)
				}
				ui.Spacer(c)
			})
			ui.Row(c).Children(func() {
				if ui.Segmented(c, &a.filter, "全部", "未读", "星标", "附件").Changed() {
					a.selected = 0
					a.selectedIDs.Clear()
				}
			})
		})
		ui.Divider(c)
		a.sendUndoBar(c)
		a.undoBar(c)
		a.bulkBar(c)

		if len(msgs) == 0 {
			empty := "这里还没有邮件"
			hint := ""
			if strings.TrimSpace(a.search) != "" {
				empty = "没有匹配的邮件"
				hint = "换个关键词，或清空搜索再试"
			} else if a.filter > 0 {
				empty = "这个筛选下没有邮件"
				hint = "切回「全部」看看"
			}
			ui.Column(c).Fill().Center().Gap(8).Children(func() {
				ui.Icon(c, icon("inbox")).FontSize(34).TextColor(t.TextMuted)
				ui.Text(c, empty).FontSize(14).TextColor(t.TextMuted)
				if hint != "" {
					ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted)
				}
			})
			return
		}

		list := ui.List(c, &a.list, len(msgs)).Grow(1).Rows(func(row ui.ListRow) {
			a.messageRow(row, msgs)
		})
		list.Opacity(list.AnimateTo(fmt.Sprintf("list-%s-%d", a.folder, a.filter), 1, ui.Animation{Duration: 180 * time.Millisecond, NonMotion: true}))
	})
}

func (a *app) rowAction(c *ui.Context, iconName, label string, fn func()) {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Width(24).Height(24).Center()
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Radius(5).Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(12).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		fn()
	}
}

func msgAvatarName(m Message) string {
	if isDraftMessage(m) {
		return "草稿"
	}
	return m.FromName
}

func (a *app) messageRow(row ui.ListRow, msgs []Message) {
	rc := row.Context
	t := rc.Theme()
	m := msgs[row.Index]
	if row.Index < 0 || row.Index >= len(msgs) {
		return
	}

	selected := row.Selected() || a.selectedIDs.Has(m.ID)
	bg := ui.Transparent
	switch {
	case selected:
		bg = ui.Hex("#e7efff")
		if t.Dark {
			bg = ui.Hex("#23324d")
		}
	case row.Hovered():
		bg = t.SurfaceHover
	}
	textMain := t.Text
	textSub := t.TextMuted

	rowEl := ui.Row(rc).FillWidth().Padding(12, 14, 12, 14).Gap(10).AlignItems(ui.Start)
	rowEl.Background(rowEl.AnimateColor("row-bg", bg, ui.Animation{Duration: 150 * time.Millisecond})).Children(func() {
		// Unread dot
		if m.Unread {
			ui.Box(rc).Size(7, 7).Radius(4).Background(t.Accent).Margin(7, 0, 0, 0)
		} else {
			ui.Box(rc).Width(7).Height(7).Margin(7, 0, 0, 0)
		}

		ui.Avatar(rc, msgAvatarName(m), nil).Size(34, 34)

		ui.Column(rc).Grow(1).Gap(2).Children(func() {
			ui.Row(rc).AlignItems(ui.Center).Gap(6).Children(func() {
				name := ui.Text(rc, m.FromName).FontSize(13.5).SingleLine().Grow(1).TextColor(textMain)
				if m.Unread {
					name.Bold()
				}
				if a.isSearching() {
					ui.Text(rc, a.folderLabel(m.Folder)).FontSize(10.5).TextColor(textSub)
				} else if a.folder == "unified" {
					if label := a.accountLabel(m.AccountID); label != "" {
						ui.Text(rc, label).FontSize(10.5).TextColor(textSub).SingleLine()
					}
				}
				if m.ThreadCount > 1 {
					ui.Text(rc, fmt.Sprintf("%d 封", m.ThreadCount)).FontSize(10.5).TextColor(textSub)
				}
				ui.Text(rc, formatListTime(m.Date)).FontSize(11.5).TextColor(textSub)
			})
			ui.Row(rc).Gap(4).AlignItems(ui.Center).Children(func() {
				subj := ui.Text(rc, m.Subject).FontSize(13).SingleLine().Grow(1).TextColor(textMain)
				if m.Unread {
					subj.Bold()
				}
				if m.HasFiles {
					ui.Icon(rc, icon("paperclip")).FontSize(12).TextColor(textSub)
				}
			})
			ui.Text(rc, m.Preview).FontSize(12).TextColor(textSub).SingleLine()
		})

		if !isDraftMessage(m) {
			star := ui.ButtonBase(rc).Label("星标").Tooltip("切换星标").Width(26).Height(26).Center()
			if m.Starred {
				star.Children(func() {
					ui.Icon(rc, icon("star")).FontSize(14).TextColor(t.Warning)
				})
			} else if row.Hovered() || row.Selected() {
				star.Children(func() {
					ui.Icon(rc, icon("star")).FontSize(14).TextColor(t.TextMuted)
				})
			} else {
				ui.Box(rc).Width(26).Height(26)
			}
			if star.Clicked() {
				a.toggleStarByID(m.ID)
			}
			if row.Hovered() || selected {
				a.rowAction(rc, "archive", "归档", func() { a.moveMessage(&m, "archive") })
				a.rowAction(rc, "trash-2", "删除", func() { a.moveMessage(&m, "trash") })
			}
		}
	})
	// Keep the subject out of the layout when the attachment row already
	// shows it; the branch above is intentionally simple and the duplicate is
	// hidden by drawing the row content in a single column.
	_ = strings.TrimSpace(m.Subject)
}
