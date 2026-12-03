package main

import "github.com/egoist/mygo/ui"

const (
	brandAccent = "#2f6fed"
)

// aeTheme returns AE Mail's own quiet, warm interpretation of the system
// theme. The geometry stays close to MyGo's defaults so native controls keep
// their familiar behavior, while the palette is tuned for a mail client:
// paper-like surfaces, soft borders and a single calm blue accent.
func aeTheme(dark bool) *ui.Theme {
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
		t.Background = ui.Hex("#161719")
		t.Surface = ui.Hex("#1e1f22")
		t.SurfaceHover = ui.Hex("#292a2e")
		t.SurfacePressed = ui.Hex("#32343a")
		t.Border = ui.Hex("#303238")
		t.Text = ui.Hex("#f2f2f3")
		t.TextMuted = ui.Hex("#9b9ca3")
		t.Accent = ui.Hex("#6d9bff")
		t.AccentHover = ui.Hex("#86adff")
		t.AccentPressed = ui.Hex("#5588f2")
		t.AccentText = ui.Hex("#0e1117")
		t.Danger = ui.Hex("#ff6b6b")
		t.Warning = ui.Hex("#e2a03f")
		t.Success = ui.Hex("#63c78e")
		t.Selection = ui.RGBA(109, 155, 255, 0.28)
		t.Focus = ui.RGBA(109, 155, 255, 0.55)
		t.InactiveAccent = ui.Hex("#4b5566")
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.22)
	} else {
		t = ui.LightTheme()
		t.Background = ui.Hex("#fafaf8")
		t.Surface = ui.Hex("#ffffff")
		t.SurfaceHover = ui.Hex("#f2f2ee")
		t.SurfacePressed = ui.Hex("#e8e8e3")
		t.Border = ui.Hex("#e4e4de")
		t.Text = ui.Hex("#181818")
		t.TextMuted = ui.Hex("#6a6a6a")
		t.Accent = ui.Hex(brandAccent)
		t.AccentHover = ui.Hex("#245ed0")
		t.AccentPressed = ui.Hex("#1c4bb0")
		t.AccentText = ui.Hex("#ffffff")
		t.Danger = ui.Hex("#c83737")
		t.Warning = ui.Hex("#9c6109")
		t.Success = ui.Hex("#257a4c")
		t.Selection = ui.RGBA(47, 111, 237, 0.18)
		t.Focus = ui.RGBA(47, 111, 237, 0.48)
		t.InactiveAccent = ui.Hex("#b7bdd0")
		t.Scrollbar = ui.RGBA(0, 0, 0, 0.20)
	}
	t.Radius = 8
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
		t.Background = ui.Hex("#121315")
	} else {
		t.Background = ui.Hex("#f6f6f2")
	}
	return t
}
