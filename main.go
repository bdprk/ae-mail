package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var rootView func(*ui.Context)

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		// Another AE Mail already owns the cache; let it come to the front.
		return
	}
	a := newApp()
	rootView = func(c *ui.Context) { ui.Box(c).Fill() }
	mygo.App.OnSecondInstance(func(args []string, wd string) {
		if a.win == nil {
			return
		}
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Show()
		a.win.Focus()
	})
	mygo.App.WhenReady(func() {
		a.loadState()
		a.applyTheme()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:             "AE Mail",
			Width:             1000,
			Height:            640,
			UseContentSize:    true,
			MinWidth:          860,
			MinHeight:         560,
			StateKey:          "main-v2",
			TitleBarStyle:     mygo.TitleBarHidden,
			TitleBarHeight:    captionStripHeight,
			HideWindowButtons: true,
			BackgroundColor:   "light-dark(#fafaf8, #161719)",
			Content:           ui.View(func(c *ui.Context) { rootView(c) }),
		})
		a.win.OnClosed(func() { a.closed = true })
		mainWindowChrome = chromeFor(a.win)
		a.win.Center()
		rootView = a.view
		a.win.Show()
		a.win.Invalidate()
		go a.syncAfterLoad()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
