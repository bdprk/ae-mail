package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func wcagLinearChannel(v uint8) float64 {
	s := float64(v) / 255.0
	if s <= 0.04045 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}

func wcagRelativeLuminance(c ui.Color) float64 {
	return 0.2126*wcagLinearChannel(c.R) +
		0.7152*wcagLinearChannel(c.G) +
		0.0722*wcagLinearChannel(c.B)
}

func wcagContrastRatio(a, b ui.Color) float64 {
	la := wcagRelativeLuminance(a)
	lb := wcagRelativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestAEThemeWCAGContrast(t *testing.T) {
	themes := []struct {
		name  string
		theme *ui.Theme
	}{
		{name: "ae-light", theme: aeTheme(false)},
		{name: "ae-dark", theme: aeTheme(true)},
		{name: "chrome-light", theme: chromeTheme(false)},
		{name: "chrome-dark", theme: chromeTheme(true)},
	}

	for _, tc := range themes {
		t.Run(tc.name, func(t *testing.T) {
			th := tc.theme
			checks := []struct {
				label string
				fg    ui.Color
				bg    ui.Color
				min   float64
			}{
				{"Text on Background", th.Text, th.Background, 7.0},
				{"Text on Surface", th.Text, th.Surface, 7.0},
				{"TextMuted on Background", th.TextMuted, th.Background, 4.5},
				{"TextMuted on Surface", th.TextMuted, th.Surface, 4.5},
				{"TextMuted on SurfaceHover", th.TextMuted, th.SurfaceHover, 4.5},
				{"AccentText on Accent", th.AccentText, th.Accent, 4.5},
				{"AccentText on AccentHover", th.AccentText, th.AccentHover, 4.5},
				{"AccentText on AccentPressed", th.AccentText, th.AccentPressed, 4.5},
				{"Danger on Background", th.Danger, th.Background, 4.5},
				{"Danger on Surface", th.Danger, th.Surface, 4.5},
				{"Warning on Background", th.Warning, th.Background, 4.5},
				{"Warning on Surface", th.Warning, th.Surface, 4.5},
				{"Success on Background", th.Success, th.Background, 4.5},
				{"Success on Surface", th.Success, th.Surface, 4.5},
			}
			for _, c := range checks {
				ratio := wcagContrastRatio(c.fg, c.bg)
				if ratio < c.min {
					t.Errorf("%s contrast = %.2f, want >= %.1f (fg=%+v bg=%+v)", c.label, ratio, c.min, c.fg, c.bg)
				}
			}

			chipFG := th.AccentPressed
			if th.Dark {
				chipFG = th.AccentHover
			}
			chipBG := th.Selection.Over(th.Background)
			if ratio := wcagContrastRatio(chipFG, chipBG); ratio < 4.5 {
				t.Errorf("accent chip contrast = %.2f, want >= 4.5 (fg=%+v bg=%+v)", ratio, chipFG, chipBG)
			}
		})
	}
}
