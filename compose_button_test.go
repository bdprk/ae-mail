package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComposeButtonClicks(t *testing.T) {
	for _, drag := range []bool{false, true} {
		clicked := false
		view := func(c *ui.Context) {
			build := func() {
				ui.PrimaryButton(c, "").Absolute().Top(40).Left(20).Width(260).Height(40).Children(func() {
					ui.Icon(c, icon("pen-line")).FontSize(15)
					ui.Text(c, "写邮件").SingleLine()
				}).OnClick(func() { clicked = true })
			}
			ui.Column(c).Fill().Children(func() {
				if drag {
					ui.Column(c).Fill().DragWindow().Children(build)
					return
				}
				build()
			})
		}
		tt := ui.NewTester(view, 400, 200)
		tt.Frame()
		tt.Move(100, 60)
		tt.ClickAt(100, 60)
		tt.Frame()
		if !clicked {
			t.Fatalf("drag=%v: click did not reach the button", drag)
		}
	}
}
