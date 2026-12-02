package main

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestWindowControlsAtScale checks the self-drawn caption strip at the three
// Windows scaling factors the product targets. Layout is in DIPs, so the
// geometry must be identical at every device scale, every button must be large
// enough to hit, and the buttons must stay clear of the top resize border and
// of each other.
func TestWindowControlsAtScale(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5} {
		scale := scale
		t.Run(scaleName(scale), func(t *testing.T) {
			var fired []string
			chrome := windowChrome{
				minimize:       func() { fired = append(fired, "minimize") },
				toggleMaximize: func() { fired = append(fired, "maximize") },
				close:          func() { fired = append(fired, "close") },
			}
			view := func(c *ui.Context) {
				ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
					(&app{}).windowControlStrip(c, chrome)
				})
			}
			tt := ui.NewTester(view, 1180, 780)
			tt.SetScale(scale)

			order := []string{"最小化", "最大化", "关闭"}
			bounds := make(map[string]ui.Rect, len(order))
			for _, name := range order {
				info, ok := tt.AccessByRole(ui.RoleButton, name)
				if !ok {
					t.Fatalf("%s: no %q button", scaleName(scale), name)
				}
				r := info.Bounds
				bounds[name] = r
				if r.W < captionButtonWidth-0.5 || r.H < captionButtonH-0.5 {
					t.Errorf("%s: %q hit area is %.1f×%.1f, want at least %d×%d",
						scaleName(scale), name, r.W, r.H, captionButtonWidth, captionButtonH)
				}
				if r.Y < captionInsetTop-0.5 {
					t.Errorf("%s: %q starts at y=%.1f, inside the top resize border (%d)",
						scaleName(scale), name, r.Y, captionInsetTop)
				}
				if r.X+r.W > 1180 || r.Y+r.H > 780 {
					t.Errorf("%s: %q at %.1f,%.1f %.1f×%.1f leaves the window",
						scaleName(scale), name, r.X, r.Y, r.W, r.H)
				}
			}
			if !(bounds["最小化"].X < bounds["最大化"].X && bounds["最大化"].X < bounds["关闭"].X) {
				t.Errorf("%s: caption buttons are out of order: %+v", scaleName(scale), bounds)
			}
			if gaps := bounds["最大化"].X - (bounds["最小化"].X + bounds["最小化"].W); gaps < -0.5 {
				t.Errorf("%s: minimize and maximize overlap by %.1f", scaleName(scale), -gaps)
			}
			if right := bounds["关闭"].X + bounds["关闭"].W; right > 1180-captionInsetEnd+0.5 {
				t.Errorf("%s: close ends at %.1f, past the %d inset", scaleName(scale), right, captionInsetEnd)
			}

			// The hover paint must land on the button at every scale, which
			// catches device-pixel mistakes that DIP geometry alone cannot.
			closeRect := bounds["关闭"]
			cx, cy := closeRect.X+closeRect.W/2, closeRect.Y+closeRect.H/2
			tt.Move(cx, cy)
			tt.Advance(250 * time.Millisecond)
			img := tt.Image()
			// Sample left of the glyph, inside the hover fill.
			sx, sy := closeRect.X+8, cy
			px := img.RGBAAt(int(sx*scale), int(sy*scale))
			if !nearColor(px, color.RGBA{0xc4, 0x2b, 0x1c, 0xff}) {
				t.Errorf("%s: close hover painted %v at %.1f,%.1f, want the red hover",
					scaleName(scale), px, sx*scale, sy*scale)
			}

			tt.ClickAt(cx, cy)
			if len(fired) != 1 || fired[0] != "close" {
				t.Fatalf("%s: clicking close fired %v", scaleName(scale), fired)
			}
		})
	}
}

func TestRestoreButtonWhenMaximized(t *testing.T) {
	chrome := windowChrome{
		maximized:      true,
		minimize:       func() {},
		toggleMaximize: func() {},
		close:          func() {},
	}
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			(&app{}).windowControlStrip(c, chrome)
		})
	}
	tt := ui.NewTester(view, 900, 600)
	if _, ok := tt.AccessByRole(ui.RoleButton, "还原"); !ok {
		t.Fatal("a maximized window shows no restore button")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "最大化"); ok {
		t.Fatal("a maximized window still shows the maximize button")
	}
}

func scaleName(s float32) string {
	switch s {
	case 1:
		return "100%"
	case 1.25:
		return "125%"
	case 1.5:
		return "150%"
	}
	return "unknown"
}

func nearColor(got, want color.RGBA) bool {
	const tolerance = 12
	diff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return diff(got.R, want.R) <= tolerance && diff(got.G, want.G) <= tolerance && diff(got.B, want.B) <= tolerance
}
