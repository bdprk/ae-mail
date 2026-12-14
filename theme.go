package main

import "github.com/egoist/mygo/ui"

const (
	brandAccent = "#9A3412"
)

// aeTheme maps the Editorial design profile's tokens onto MyGo's theme:
// warm paper canvas, crisp ink hierarchy, and restrained terracotta accent.
// Text contrast is verified against WCAG AA/AAA in theme_test.go.
func aeTheme(dark bool) *ui.Theme {
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
		t.Background = ui.Hex("#141210")
		t.Surface = ui.Hex("#1C1917")
		t.SurfaceHover = ui.Hex("#24201D")
		t.SurfacePressed = ui.Hex("#2E2925")
		t.Border = ui.Hex("#322D28")
		t.Text = ui.Hex("#F5F2EB")
		t.TextMuted = ui.Hex("#B5AEA4")
		t.Accent = ui.Hex("#F97316")
		t.AccentHover = ui.Hex("#FB923C")
		t.AccentPressed = ui.Hex("#FDBA74")
		t.AccentText = ui.Hex("#141210")
		t.Danger = ui.Hex("#F87171")
		t.Warning = ui.Hex("#FACC15")
		t.Success = ui.Hex("#4ADE80")
		t.Selection = ui.RGBA(249, 115, 22, 0.22)
		t.Focus = ui.RGBA(249, 115, 22, 0.50)
		t.InactiveAccent = ui.Hex("#44403C")
		t.Scrollbar = ui.RGBA(245, 242, 235, 0.20)
	} else {
		t = ui.LightTheme()
		t.Background = ui.Hex("#FAF8F4")
		t.Surface = ui.Hex("#FFFFFF")
		t.SurfaceHover = ui.Hex("#F3EFE8")
		t.SurfacePressed = ui.Hex("#EAE4DA")
		t.Border = ui.Hex("#E5DFD5")
		t.Text = ui.Hex("#1C1917")
		t.TextMuted = ui.Hex("#57534E")
		t.Accent = ui.Hex(brandAccent)
		t.AccentHover = ui.Hex("#7C2D12")
		t.AccentPressed = ui.Hex("#63220E")
		t.AccentText = ui.Hex("#FFFFFF")
		t.Danger = ui.Hex("#991B1B")
		t.Warning = ui.Hex("#854D0E")
		t.Success = ui.Hex("#1E6B3A")
		t.Selection = ui.RGBA(154, 52, 18, 0.14)
		t.Focus = ui.RGBA(154, 52, 18, 0.45)
		t.InactiveAccent = ui.Hex("#A8A29E")
		t.Scrollbar = ui.RGBA(28, 25, 23, 0.18)
	}
	t.Radius = 6
	t.Spacing = 4
	t.FontSize = 14
	t.ScrollbarWidth = 8
	return t
}

// chromeTheme is the slightly deeper surface used by the account setup
// window and other focused tasks.
func chromeTheme(dark bool) *ui.Theme {
	t := aeTheme(dark)
	if dark {
		t.Background = ui.Hex("#0E0C0B")
	} else {
		t.Background = ui.Hex("#F3EFE8")
	}
	return t
}
