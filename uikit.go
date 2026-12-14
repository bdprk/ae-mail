package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func uiAccentSoft(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#16283D")
	}
	return ui.Hex("#EAF3FF")
}

func uiMutedSurface(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#232327")
	}
	return ui.Hex("#F4F4F4")
}

func uiSidebarSurface(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#141416")
	}
	return ui.Hex("#F9F9F9")
}

func uiListSurface(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#0E0E10")
	}
	return ui.Hex("#FFFFFF")
}

// uiControlLine is the boundary color of a field: at least 3:1 against the
// surface either way, as a control edge must be.
func uiControlLine(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#6B6B72")
	}
	return ui.Hex("#949494")
}

func uiAccentOnSoft(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.AccentHover
	}
	return t.AccentPressed
}

func uiInitials(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	first := []rune(fields[0])
	if len(first) == 0 {
		return ""
	}
	if len(fields) == 1 {
		return strings.ToUpper(string(first[0]))
	}
	last := []rune(fields[len(fields)-1])
	if len(last) == 0 {
		return strings.ToUpper(string(first[0]))
	}
	return strings.ToUpper(string(first[0]) + string(last[0]))
}

// uiAvatar draws a neutral initials avatar. The accent variant marks unread
// senders, so a scan of the list finds them without a second hue.
func uiAvatar(c *ui.Context, name string, size float32, emphasized bool) ui.Element {
	t := c.Theme()
	bg, fg := uiMutedSurface(t), t.TextMuted
	if emphasized {
		bg, fg = uiAccentSoft(t), uiAccentOnSoft(t)
	}
	return ui.Box(c).Size(size, size).Radius(size / 2).Background(bg).Center().Shrink(0).
		Role(ui.RoleImage).Label(name).Children(func() {
		ui.Text(c, uiInitials(name)).FontSize(size * 0.36).FontWeight(600).TextColor(fg).SingleLine()
	})
}

func uiCountBadge(c *ui.Context, text string, emphasized bool) ui.Element {
	t := c.Theme()
	bg, fg := uiMutedSurface(t), t.TextMuted
	if emphasized {
		bg, fg = uiAccentSoft(t), uiAccentOnSoft(t)
	}
	return ui.Box(c).Shrink(0).Padding(2, 7).Radius(999).Background(bg).Center().Children(func() {
		ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func uiChip(c *ui.Context, text string, emphasized bool) ui.Element {
	return uiCountBadge(c, text, emphasized).Radius(8)
}

func uiFieldLabel(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(c.Theme().TextMuted)
}

func uiField(c *ui.Context, value *string) ui.Element {
	return ui.TextInput(c, value).FontSize(14).MinHeight(36).Padding(8, 12).
		Border(1, uiControlLine(c.Theme()))
}

func uiTextArea(c *ui.Context, value *string) ui.Element {
	return ui.TextArea(c, value).FontSize(14).LineHeight(1.6).Padding(12).
		Border(1, uiControlLine(c.Theme()))
}

func uiQuietButton(c *ui.Context, label string, fn func()) ui.Element {
	return uiQuietButtonDisabled(c, label, false, fn)
}

func uiQuietButtonTone(c *ui.Context, label string, tone ui.Color, fn func()) ui.Element {
	b := ui.ButtonBase(c).Label(label).Padding(4, 12).Radius(8)
	bg := ui.Transparent
	if b.Hovered() {
		bg = c.Theme().SurfaceHover
	}
	b.Background(b.AnimateColor("quiet-bg", bg, motionAnim(motionFast)))
	b.Children(func() {
		ui.Text(c, label).FontSize(14).FontWeight(500).TextColor(tone).SingleLine()
	})
	if b.Clicked() {
		fn()
	}
	return b
}

func uiQuietButtonDisabled(c *ui.Context, label string, disabled bool, fn func()) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Padding(4, 12).Radius(8).Disabled(disabled)
	bg := ui.Transparent
	if b.Hovered() {
		bg = t.SurfaceHover
	}
	b.Background(b.AnimateColor("quiet-bg", bg, motionAnim(motionFast)))
	fg := t.TextMuted
	if b.Hovered() {
		fg = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(14).FontWeight(500).TextColor(fg).SingleLine()
	})
	if b.Clicked() {
		fn()
	}
	return b
}

func uiIconButton(c *ui.Context, iconName, label string, fn func()) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Width(28).Height(28).Center().Radius(8)
	bg := ui.Transparent
	if b.Hovered() {
		bg = t.SurfaceHover
	}
	b.Background(b.AnimateColor("icon-bg", bg, motionAnim(motionFast)))
	fg := t.TextMuted
	if b.Hovered() {
		fg = t.Text
	}
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(15).TextColor(fg)
	})
	if b.Clicked() {
		fn()
	}
	return b
}

func uiPanel(c *ui.Context, padding float32) ui.Element {
	return ui.Box(c).FillWidth().Radius(12).Background(c.Theme().Surface).
		Border(1, c.Theme().Border).Padding(padding)
}
