package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ae-mail/internal/store"

	"github.com/egoist/mygo/ui"
)

type schedulePreset struct {
	Label string
	At    time.Time
}

func formatScheduleTime(t time.Time) string {
	return formatScheduleTimeAt(t, time.Now())
}

func formatScheduleTimeAt(t, now time.Time) string {
	loc := now.Location()
	if loc == nil {
		loc = time.Local
	}
	lt := t.In(loc)
	ln := now.In(loc)
	if lt.Year() == ln.Year() && lt.Month() == ln.Month() && lt.Day() == ln.Day() {
		return "今天 " + lt.Format("15:04")
	}
	tomorrow := ln.AddDate(0, 0, 1)
	if lt.Year() == tomorrow.Year() && lt.Month() == tomorrow.Month() && lt.Day() == tomorrow.Day() {
		return "明天 " + lt.Format("15:04")
	}
	if lt.Year() == ln.Year() {
		return lt.Format("1月2日 15:04")
	}
	return lt.Format("2006/1/2 15:04")
}

func buildSchedulePresets(now time.Time, quickHours int, quickLabel string) []schedulePreset {
	loc := now.Location()
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	presets := []schedulePreset{
		{Label: quickLabel, At: now.Add(time.Duration(quickHours) * time.Hour)},
	}

	cutoff := time.Date(now.Year(), now.Month(), now.Day(), 17, 30, 0, 0, loc)
	if now.Before(cutoff) {
		presets = append(presets, schedulePreset{
			Label: "今天 18:00",
			At:    time.Date(now.Year(), now.Month(), now.Day(), 18, 0, 0, 0, loc),
		})
	}

	tomorrow := now.AddDate(0, 0, 1)
	presets = append(presets, schedulePreset{
		Label: "明天 09:00",
		At:    time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 9, 0, 0, 0, loc),
	})

	daysToMonday := (int(time.Monday) - int(now.Weekday()) + 7) % 7
	if daysToMonday == 0 {
		daysToMonday = 7
	}
	nextMon := now.AddDate(0, 0, daysToMonday)
	presets = append(presets, schedulePreset{
		Label: "下周一 09:00",
		At:    time.Date(nextMon.Year(), nextMon.Month(), nextMon.Day(), 9, 0, 0, 0, loc),
	})
	return presets
}

// snoozePresets returns local snooze time choices relative to now.
func snoozePresets(now time.Time) []schedulePreset {
	return buildSchedulePresets(now, 2, "2 小时后")
}

func snoozeMessageKey(accountID string, uid uint32, messageID string) string {
	if strings.TrimSpace(messageID) != "" {
		return messageID
	}
	return fmt.Sprintf("%s#%d", accountID, uid)
}

// loadSnoozed loads non-expired snooze reminders from SQLite into memory.
func (a *app) loadSnoozed() {
	if a.snoozedIDs == nil {
		a.snoozedIDs = map[string]time.Time{}
	}
	if a.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	items, err := a.store.ListSnoozed(ctx, "")
	if err != nil {
		return
	}
	now := time.Now()
	next := make(map[string]time.Time, len(items))
	for _, item := range items {
		if !item.WakeAt.After(now) {
			continue
		}
		key := snoozeMessageKey(item.AccountID, item.UID, item.MessageID)
		if key != "" {
			next[key] = item.WakeAt
		}
	}
	a.snoozedIDs = next
	if len(next) == 0 {
		a.showSnoozed = false
	}
}

// isSnoozed reports whether msgID is currently hidden by a snooze reminder.
func (a *app) isSnoozed(msgID string) bool {
	if msgID == "" || len(a.snoozedIDs) == 0 {
		return false
	}
	wakeAt, ok := a.snoozedIDs[msgID]
	return ok && wakeAt.After(time.Now())
}

func (a *app) activeSnoozedCount() int {
	if len(a.snoozedIDs) == 0 {
		return 0
	}
	now := time.Now()
	n := 0
	for _, wakeAt := range a.snoozedIDs {
		if wakeAt.After(now) {
			n++
		}
	}
	return n
}

func (a *app) snoozeAccountAndFolder(msg *Message) (string, string) {
	accountID := msg.AccountID
	if accountID == "" {
		accountID = a.activeAccount
	}
	if accountID == "" {
		accountID = "demo"
	}
	folder := a.folderFor(msg)
	if folder == "" {
		folder = "inbox"
	}
	return accountID, folder
}

// snoozeMessage hides msg until wakeAt and persists the reminder to SQLite.
func (a *app) snoozeMessage(msg *Message, wakeAt time.Time) {
	if msg == nil || msg.ID == "" {
		return
	}
	if a.snoozedIDs == nil {
		a.snoozedIDs = map[string]time.Time{}
	}
	a.snoozedIDs[msg.ID] = wakeAt
	if a.store != nil {
		accountID, folder := a.snoozeAccountAndFolder(msg)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = a.store.SnoozeMessage(ctx, store.SnoozeItem{
			AccountID: accountID,
			Folder:    folder,
			UID:       msg.UID,
			MessageID: msg.ID,
			WakeAt:    wakeAt,
			CreatedAt: time.Now(),
		})
		cancel()
	}
	a.status = "已稍后提醒（" + formatScheduleTime(wakeAt) + "）"
	a.refresh()
}

// unsnoozeMessage immediately cancels a snooze reminder and removes it from SQLite.
func (a *app) unsnoozeMessage(msg *Message) {
	if msg == nil || msg.ID == "" {
		return
	}
	delete(a.snoozedIDs, msg.ID)
	if a.activeSnoozedCount() == 0 {
		a.showSnoozed = false
	}
	if a.store != nil {
		accountID, folder := a.snoozeAccountAndFolder(msg)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = a.store.UnsnoozeMessage(ctx, accountID, folder, msg.UID)
		cancel()
	}
	a.status = "已取消稍后提醒"
	a.refresh()
}

func (a *app) unsnoozeAll() {
	if a.store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		items, err := a.store.ListSnoozed(ctx, "")
		if err == nil {
			for _, item := range items {
				_ = a.store.UnsnoozeMessage(ctx, item.AccountID, item.Folder, item.UID)
			}
		}
		cancel()
	}
	a.snoozedIDs = map[string]time.Time{}
	a.showSnoozed = false
	a.status = "已恢复全部稍后提醒"
	a.refresh()
}

// wakeDueSnoozed wakes any snoozed reminders whose wake time has arrived,
// removes them from memory and SQLite, marks cached messages unread, and
// returns the number of woken messages.
func (a *app) wakeDueSnoozed(now time.Time) int {
	if now.IsZero() {
		now = time.Now()
	}
	woken := 0
	wokenKeys := map[string]bool{}

	if a.store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		due, err := a.store.DueSnoozed(ctx, now)
		if err == nil {
			for _, item := range due {
				_ = a.store.UnsnoozeMessage(ctx, item.AccountID, item.Folder, item.UID)
				_ = a.store.SetSeen(ctx, item.AccountID, item.Folder, item.UID, false)
				key := snoozeMessageKey(item.AccountID, item.UID, item.MessageID)
				if key != "" {
					delete(a.snoozedIDs, key)
					wokenKeys[key] = true
				}
				if item.MessageID != "" {
					delete(a.snoozedIDs, item.MessageID)
					wokenKeys[item.MessageID] = true
				}
				a.markWokenUnread(item.AccountID, item.UID, key)
				woken++
			}
		}
		cancel()
	}

	for id, wakeAt := range a.snoozedIDs {
		if wakeAt.After(now) {
			continue
		}
		delete(a.snoozedIDs, id)
		if !wokenKeys[id] {
			a.markWokenUnread("", 0, id)
			woken++
		}
	}

	if a.activeSnoozedCount() == 0 {
		a.showSnoozed = false
	}
	if woken > 0 {
		a.status = fmt.Sprintf("已唤醒 %d 封稍后提醒邮件", woken)
		a.refresh()
	}
	return woken
}

func (a *app) markWokenUnread(accountID string, uid uint32, msgID string) {
	bumped := false
	markList := func(list []Message) {
		for i := range list {
			matched := (msgID != "" && list[i].ID == msgID) ||
				(accountID != "" && uid != 0 && list[i].AccountID == accountID && list[i].UID == uid)
			if !matched {
				continue
			}
			if !list[i].Unread {
				list[i].Unread = true
				if !bumped {
					a.bumpFolderUnread(a.folderFor(&list[i]), 1)
					bumped = true
				}
			}
		}
	}
	markList(a.messages)
	markList(a.searchHits)
	if msgID != "" && a.readCursor == msgID {
		a.readCursor = ""
		a.readDone = false
	}
}

// startSnoozeScheduler periodically checks for due snooze reminders every minute.
func (a *app) startSnoozeScheduler() {
	if a.snoozeTickerOn {
		return
	}
	a.snoozeTickerOn = true
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if a.closed {
				return
			}
			a.update(func() {
				a.wakeDueSnoozed(time.Now())
			})
		}
	}()
}

// readingSnoozeAction renders a 30x30 clock icon button with a snooze menu,
// matching readingMoveAction's visual style.
func (a *app) readingSnoozeAction(c *ui.Context, msg *Message) {
	if msg == nil {
		return
	}
	snoozed := a.isSnoozed(msg.ID)
	tooltip := "稍后提醒"
	iconColor := c.Theme().Text
	if snoozed {
		tooltip = "已稍后提醒"
		iconColor = c.Theme().Accent
	}
	b := ui.ButtonBase(c).Label("稍后提醒").Tooltip(tooltip).Width(30).Height(30).Center().Radius(7)
	if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icon("clock")).FontSize(15).TextColor(iconColor)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		a.snoozeMenuItems(m, msg)
	})
}

func (a *app) snoozeMenuItems(m *ui.Menu, msg *Message) {
	if msg == nil {
		return
	}
	if a.isSnoozed(msg.ID) {
		if m.Item("取消稍后提醒").Chosen() {
			a.unsnoozeMessage(msg)
		}
		m.Separator()
	}
	for _, preset := range snoozePresets(time.Now()) {
		preset := preset
		if m.Item(preset.Label).Trailing(formatScheduleTime(preset.At)).Chosen() {
			a.snoozeMessage(msg, preset.At)
		}
	}
}

// snoozedBar renders a calm strip at the top of the message list whenever
// snoozed messages exist, allowing the user to view or restore them.
func (a *app) snoozedBar(c *ui.Context) {
	count := a.activeSnoozedCount()
	if count == 0 && !a.showSnoozed {
		return
	}
	t := c.Theme()
	label := fmt.Sprintf("%d 封邮件已稍后提醒", count)
	if a.showSnoozed {
		label = fmt.Sprintf("正在查看稍后提醒（%d 封）", count)
	}
	ui.Row(c).FillWidth().Padding(7, 16).Gap(8).AlignItems(ui.Center).
		Background(ui.RGBA(47, 111, 237, 0.08)).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Icon(c, icon("clock")).FontSize(13).TextColor(t.Accent)
		ui.Text(c, label).FontSize(11.5).TextColor(t.Text).Grow(1).SingleLine()
		toggleLabel := "查看"
		if a.showSnoozed {
			toggleLabel = "返回"
		}
		if ui.Button(c, toggleLabel).FontSize(11).Padding(3, 8).Clicked() {
			a.showSnoozed = !a.showSnoozed
			a.selected = 0
			a.selectedIDs.Clear()
			a.refresh()
		}
		if count > 0 {
			if ui.Button(c, "全部恢复").FontSize(11).Padding(3, 8).Clicked() {
				a.unsnoozeAll()
			}
		}
	})
}
