package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func linkProbeApp(t *testing.T) *app {
	t.Helper()
	a := newTestListApp()
	a.messages = []Message{{
		ID: "probe", AccountID: "demo", Folder: "inbox", UID: 1,
		FromName: "Probe", FromEmail: "probe@example.com",
		Subject: "Link probe",
		HTML:    `<p>first line</p><p><a href="https://example.com/one">alpha link</a> between <a href="https://example.com/two">beta link</a></p><p>last line</p>`,
		Date:    time.Now(),
	}}
	a.selected = 0
	a.richBody = true
	a.autoLoadImages = false
	return a
}

// The reader must hand the editor the same document from frame to frame:
// the caret, the selection and the link a press began on live there, and a
// new document each frame would reset them before a click completes.
func TestReaderKeepsItsDocument(t *testing.T) {
	a := linkProbeApp(t)
	tt := ui.NewTester(a.view, 1000, 800)
	tt.Frame()
	first := a.richDoc
	if first == nil {
		t.Fatal("the reader kept no document")
	}
	tt.Frame()
	tt.Frame()
	if a.richDoc != first {
		t.Fatal("the reader rebuilt its document between frames")
	}
}

// A right-click opens the menu of the link under the pointer, not of the
// last link in the mail.
func TestRightClickUsesTheLinkUnderThePointer(t *testing.T) {
	a := linkProbeApp(t)
	tt := ui.NewTester(a.view, 1000, 800)
	tt.Frame()
	// Let the reader's entrance motion settle before reading coordinates.
	tt.Advance(time.Second)
	seen := map[string]float32{}
	for y := 200; y < 400 && len(seen) < 2; y += 4 {
		for x := 540; x < 980; x += 4 {
			tt.RightClickAt(float32(x), float32(y))
			menu := tt.Menu()
			if len(menu) > 0 && strings.HasPrefix(menu[0], "打开链接：") {
				link := strings.TrimPrefix(menu[0], "打开链接：")
				if _, ok := seen[link]; !ok {
					seen[link] = float32(x)
				}
			}
			tt.CloseMenu()
		}
	}
	one, okOne := seen["https://example.com/one"]
	two, okTwo := seen["https://example.com/two"]
	if !okOne || !okTwo {
		t.Fatalf("right-click found %v, want both links", seen)
	}
	if two <= one {
		t.Fatalf("the second link sits at %v, the first at %v", two, one)
	}
}

// A left click on a link opens it once the document survives the frames a
// click takes.
func TestLeftClickOpensTheLink(t *testing.T) {
	a := linkProbeApp(t)
	prev := openURLExternal
	defer func() { openURLExternal = prev }()
	opened := make(chan string, 4)
	openURLExternal = func(link string) error {
		opened <- link
		return nil
	}
	tt := ui.NewTester(a.view, 1000, 800)
	tt.Frame()
	for y := 200; y < 400; y += 4 {
		for x := 540; x < 980; x += 4 {
			tt.Advance(time.Second)
			tt.ClickAt(float32(x), float32(y))
			select {
			case link := <-opened:
				if link != "https://example.com/one" && link != "https://example.com/two" {
					t.Fatalf("opened %q", link)
				}
				return
			default:
			}
		}
	}
	t.Fatal("no click opened a link")
}
