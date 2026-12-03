package main

import (
	"fmt"
	"strings"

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
	a.list.Key = func(i int) any {
		if i < 0 || i >= len(msgs) {
			return ""
		}
		return msgs[i].ID
	}
	a.list.Label = func(i int) string {
		if i < 0 || i >= len(msgs) {
			return ""
		}
		return msgs[i].Subject
	}
	a.list.Selected = &a.selected

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		head := ui.Column(c).Padding(18, 20, 10, 20).Gap(9)
		head.Children(func() {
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
				ui.Text(c, title).FontSize(18).Bold().SingleLine()
				if a.searching {
					ui.Text(c, "搜索中…").FontSize(12).TextColor(t.TextMuted)
				} else {
					ui.Text(c, fmt.Sprintf("%d 封", len(msgs))).FontSize(12).TextColor(t.TextMuted)
				}
				ui.Spacer(c)
				if len(msgs) > 0 {
					all := a.selectedIDs.Len() >= len(msgs)
					label := "全选"
					if all {
						label = "取消全选"
					}
					if ui.Button(c, label).FontSize(11).Padding(4, 8).Clicked() {
						if all {
							a.clearSelection()
						} else {
							a.selectAllMessages()
						}
					}
				}
				if a.folder == "trash" && len(msgs) > 0 {
					ui.MenuButton(c, "清空废纸篓", func(m *ui.Menu) {
						if m.Item("清空废纸篓（不可恢复）").Chosen() {
							a.emptyTrash()
						}
					}).FontSize(11)
				}
			})
			a.filterControl(c)
		})
		enterPose(c, head, "list-head-"+a.folder, 4)
		ui.Divider(c)
		a.sendUndoBar(c)
		a.undoBar(c)
		a.bulkBar(c)

		if len(msgs) == 0 {
			iconName, empty, hint := emptyListState(a.folder, a.search, a.filter)
			hasSearch := strings.TrimSpace(a.search) != ""
			emptyCol := ui.Column(c).Fill().Center().Padding(24).Gap(10)
			emptyCol.Children(func() {
				ui.Box(c).Size(56, 56).Radius(16).Background(t.SurfaceHover).Center().Children(func() {
					ui.Icon(c, icon(iconName)).FontSize(24).TextColor(t.TextMuted)
				})
				ui.Text(c, empty).FontSize(14.5).TextColor(t.Text).TextAlign(ui.Center)
				if hint != "" {
					ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted).Wrap().TextAlign(ui.Center)
				}
				if hasSearch {
					if ui.Button(c, "清空搜索").FontSize(12).Clicked() {
						a.clearSearch()
					}
				} else if a.filter > 0 {
					if ui.Button(c, "查看全部").FontSize(12).Clicked() {
						a.filter = 0
						a.selected = 0
						a.selectedIDs.Clear()
					}
				}
			})
			enterPose(c, emptyCol, fmt.Sprintf("empty-%s-%d", a.folder, a.filter), 4)
			return
		}

		list := ui.List(c, &a.list, len(msgs)).Grow(1).Rows(func(row ui.ListRow) {
			a.messageRow(row, msgs)
		})
		enterPose(c, list, fmt.Sprintf("list-%s-%d-%d-%t", a.folder, a.filter, len(msgs), a.isSearching()), 6)
	})
}

// filterControl is the list's view switch: one pill travels under the chosen
// label, instead of each label painting a highlight of its own.
func (a *app) filterControl(c *ui.Context) {
	t := c.Theme()
	labels := []string{"全部", "未读", "星标", "附件"}
	const segW, segH, gap float32 = 56, 28, 2
	seg := ui.SegmentedBase(c, &a.filter, len(labels))
	track := seg.Track
	track.Shrink(0).Padding(2).Gap(gap).Radius(9).Background(t.SurfaceHover).Label("筛选")
	if track.Changed() {
		a.selected = 0
		a.selectedIDs.Clear()
	}
	x := track.AnimateTo("filter-pill", float32(a.filter)*(segW+gap), motionExpandAnim())
	stretch := pillStretch(track.Velocity("filter-pill"), 7)
	pillColor := t.Surface
	if t.Dark {
		pillColor = t.SurfacePressed
	}
	track.Children(func() {
		ui.Box(c).Absolute().Left(2 + x - stretch/2).Top(2).Width(segW + stretch).Height(segH).
			Radius(7).Background(pillColor).ZIndex(0)
		for i, label := range labels {
			s := seg.Segment(i).Width(segW).Height(segH).Center().Radius(7).ZIndex(1)
			fg := t.TextMuted
			if i == a.filter || s.Hovered() {
				fg = t.Text
			}
			s.Children(func() {
				text := ui.Text(c, label).FontSize(13).TextColor(fg)
				if i == a.filter {
					text.Bold()
				}
			})
		}
	})
}

// emptyListState maps the current folder, search query and filter to a
// semantic icon, heading and recovery hint when the message list is empty.
func emptyListState(folder, search string, filter int) (iconName, title, hint string) {
	if strings.TrimSpace(search) != "" {
		return "search", "没有匹配的邮件", "可尝试 from:发件人 或 is:unread，或清空搜索再试"
	}
	if filter > 0 {
		return "inbox", "这个筛选下没有邮件", "切回「全部」查看当前文件夹的邮件"
	}
	switch strings.ToLower(strings.TrimSpace(folder)) {
	case "inbox", "unified", "":
		return "inbox", "收件箱已清空", ""
	case "starred":
		return "star", "还没有星标邮件", ""
	case "drafts":
		return "file-text", "没有未发送的草稿", ""
	case "sent":
		return "send", "还没有已发送邮件", ""
	case "archive":
		return "archive", "还没有归档邮件", ""
	case "junk":
		return "circle-alert", "没有垃圾邮件", ""
	case "trash":
		return "trash-2", "废纸篓是空的", ""
	default:
		return "inbox", "这里还没有邮件", ""
	}
}

// listChip renders a quiet, compact rounded pill for metadata such as thread
// counts, account names or folder tags inside a message list row.
func listChip(c *ui.Context, text string, accent bool) {
	if strings.TrimSpace(text) == "" {
		return
	}
	t := c.Theme()
	bg := t.SurfaceHover
	fg := t.TextMuted
	if accent {
		bg = t.Selection
		fg = t.AccentPressed
		if t.Dark {
			fg = t.AccentHover
		}
	}
	ui.Box(c).Shrink(0).Padding(2, 6).Radius(5).Background(bg).Children(func() {
		ui.Text(c, text).FontSize(10.5).TextColor(fg).SingleLine()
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
	if row.Index < 0 || row.Index >= len(msgs) {
		return
	}
	rc := row.Context
	t := rc.Theme()
	m := msgs[row.Index]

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
	senderColor := t.Text
	subjectColor := t.Text
	if !m.Unread {
		senderColor = t.Text.Mix(t.TextMuted, 0.32)
		subjectColor = t.Text.Mix(t.TextMuted, 0.45)
	}
	textSub := t.TextMuted

	rowEl := ui.Row(rc).FillWidth().Padding(12, 14, 12, 14).Gap(10).AlignItems(ui.Start)
	rowEl.Background(rowEl.AnimateColor("row-bg", bg, motionAnim(motionFast)))
	hoverPose(rowEl, row.Hovered() && !selected)
	inTrash := a.folderFor(&m) == "trash"
	rowEl.ContextMenu(func(mn *ui.Menu) {
		if a.selectedIDs.Has(m.ID) {
			if mn.Item("取消选择").Chosen() {
				a.selectedIDs.Remove(m.ID)
				a.refresh()
			}
		} else if mn.Item("选择").Chosen() {
			a.selectedIDs.Add(m.ID)
			a.refresh()
		}
		if mn.Item("全选").Chosen() {
			a.selectAllMessages()
		}
		mn.Separator()
		if inTrash {
			if mn.Item("永久删除").Chosen() {
				a.deleteMessageForGood(&m)
			}
		} else if mn.Item("删除").Chosen() {
			a.moveMessage(&m, "trash")
		}
	})
	rowEl.Children(func() {
		// Unread dot
		if m.Unread {
			ui.Box(rc).Size(7, 7).Radius(4).Background(t.Accent).Margin(7, 0, 0, 0)
		} else {
			ui.Box(rc).Width(7).Height(7).Margin(7, 0, 0, 0)
		}

		ui.Avatar(rc, msgAvatarName(m), nil).Size(34, 34)

		ui.Column(rc).Grow(1).Gap(2).Children(func() {
			ui.Row(rc).AlignItems(ui.Center).Gap(6).Children(func() {
				name := ui.Text(rc, m.FromName).FontSize(13.5).SingleLine().Grow(1).TextColor(senderColor)
				if m.Unread {
					name.Bold()
				}
				if a.isSearching() {
					listChip(rc, a.folderLabel(m.Folder), false)
				} else if a.folder == "unified" {
					if label := a.accountLabel(m.AccountID); label != "" {
						listChip(rc, label, false)
					}
				}
				if m.ThreadCount > 1 {
					listChip(rc, fmt.Sprintf("%d 封", m.ThreadCount), m.ThreadUnread > 0 || m.Unread)
				}
				ui.Text(rc, formatListTime(m.Date)).FontSize(11.5).TextColor(textSub).Shrink(0)
			})
			ui.Row(rc).Gap(4).AlignItems(ui.Center).Children(func() {
				subj := ui.Text(rc, m.Subject).FontSize(13).SingleLine().Grow(1).TextColor(subjectColor)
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
				if !inTrash {
					a.rowAction(rc, "archive", "归档", func() { a.moveMessage(&m, "archive") })
				}
				label := "删除"
				if inTrash {
					label = "永久删除"
				}
				a.rowAction(rc, "trash-2", label, func() {
					if inTrash {
						a.deleteMessageForGood(&m)
						return
					}
					a.moveMessage(&m, "trash")
				})
			}
		}
	})
}
