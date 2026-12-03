package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The window is drawn without the system caption (TitleBarHidden plus
// HideWindowButtons). This strip is the only chrome: a thin drag region with
// Windows 11 sized caption buttons at its end. It is deliberately wordless and
// not a branded header.
//
// Geometry is in DIPs, so it holds at every Windows scaling factor. The top
// inset keeps the buttons below the invisible resize border that MyGo puts
// along the top edge of a captionless window: the border is 8 px at 100% and
// 12 px at 150%, while the inset scales with the DPI as well. Without it the
// top of each button would resize the window instead of clicking.
const (
	captionStripHeight = 44
	captionInsetTop    = 12
	captionInsetEnd    = 6
	captionButtonWidth = 46
	captionButtonH     = 30
)

// windowChrome is what the strip's buttons do. It is a value so the strip can
// be built and tested without a live window.
type windowChrome struct {
	maximized      bool
	minimize       func()
	toggleMaximize func()
	close          func()
}

func chromeFor(win *mygo.Window) windowChrome {
	if win == nil {
		return windowChrome{}
	}
	return windowChrome{
		maximized:      win.IsMaximized(),
		minimize:       win.Minimize,
		toggleMaximize: win.ToggleMaximize,
		close:          win.Close,
	}
}

// mainWindowChrome is captured once the main window exists. The first view
// pass can run before the app's window variable is assigned; this keeps the
// caption strip available from the first visible frame.
var mainWindowChrome windowChrome

// windowControls draws the caption strip of win.
func (a *app) windowControls(c *ui.Context, win *mygo.Window) {
	chrome := chromeFor(win)
	if chrome.close == nil {
		chrome = mainWindowChrome
	}
	if chrome.close == nil {
		return
	}
	a.windowControlStrip(c, chrome)
}

// windowControlStrip draws the drag region and the three caption buttons.
func (a *app) windowControlStrip(c *ui.Context, chrome windowChrome) {
	ui.Row(c).Height(captionStripHeight).FillWidth().
		Padding(captionInsetTop, captionInsetEnd, 0, 0).
		DragWindow().AlignItems(ui.Start).Children(func() {
		ui.Spacer(c)
		if chrome.minimize != nil {
			a.captionButton(c, "minus", "最小化", false, false, chrome.minimize)
		}
		if chrome.toggleMaximize != nil {
			if chrome.maximized {
				a.captionButton(c, "copy", "还原", false, true, chrome.toggleMaximize)
			} else {
				a.captionButton(c, "square", "最大化", false, true, chrome.toggleMaximize)
			}
		}
		if chrome.close != nil {
			a.captionButton(c, "x", "关闭", true, false, chrome.close)
		}
	})
}

// captionButton draws one caption button. label is the accessible name and
// the tooltip; snapLayouts marks the maximize button so Windows 11 shows its
// snap layouts over it, as it does over the system's.
func (a *app) captionButton(c *ui.Context, iconName, label string, danger, snapLayouts bool, action func()) {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).
		Width(captionButtonWidth).Height(captionButtonH).Center()
	bg := ui.Transparent
	fg := t.TextMuted
	if b.Hovered() {
		if danger {
			bg = ui.Hex("#c42b1c")
			fg = ui.Hex("#ffffff")
		} else {
			bg = t.SurfaceHover
			fg = t.Text
		}
	}
	if snapLayouts {
		b.MaximizeButton()
	}
	b.Background(b.AnimateColor("caption-bg", bg, motionAnim(motionFast))).Radius(4).Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(12).TextColor(b.AnimateColor("caption-fg", fg, motionAnim(motionFast)))
	})
	if b.Clicked() {
		action()
	}
}
