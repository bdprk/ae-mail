package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Motion follows the design library's tokens: short, directional and
// physically plausible, so screens change without drawing attention to the
// change itself.
const (
	motionFast     = 120 * time.Millisecond
	motionStandard = 200 * time.Millisecond
	motionPage     = 180 * time.Millisecond
)

// motionEase is the library's cubic-bezier(0.2, 0, 0, 1): a firm start that
// settles softly.
var motionEase = ui.CubicBezier(0.2, 0, 0, 1)

func motionAnim(d time.Duration) ui.Animation {
	return ui.Animation{Duration: d, Ease: motionEase}
}

// enterState is what an element last entered as.
type enterState struct {
	id string
}

// enterPose brings el in from offsetY, faded, when id changes: the first
// time it is built, and each time it shows something else, as the reader
// shows another mail or the list another folder. The entrance pose is set
// at once and the next frame moves it home, the way MyGo's poses ask for.
func enterPose(c *ui.Context, el ui.Element, id string, offsetY float32) {
	st := ui.Local(el, "motion-enter", func() enterState { return enterState{} })
	if st.id != id {
		st.id = id
		el.AnimatePose(ui.Pose{Y: offsetY, Fade: 1}, ui.Animation{Duration: time.Millisecond, Ease: ui.Linear})
		c.Invalidate()
		return
	}
	el.AnimatePose(ui.Pose{}, motionAnim(motionPage))
}

// hoverPose lifts el by a hair while the pointer rests on it, and sets it
// back when it leaves.
func hoverPose(el ui.Element, hovered bool) {
	p := ui.Pose{}
	if hovered {
		p.Y = -1
	}
	el.AnimatePose(p, motionAnim(motionFast))
}

// motionExpandEase is the design system's expansion curve: it leaves fast
// and settles slowly, so a panel or a pill arrives without a bounce.
var motionExpandEase = ui.CubicBezier(0.32, 0.72, 0, 1)

// motionExpandAnim is the desktop duration of an expansion: two thirds of
// the phone's 450ms.
func motionExpandAnim() ui.Animation {
	return ui.Animation{Duration: 300 * time.Millisecond, Ease: motionExpandEase}
}

// pillStretch is how much a pill widens while it travels, by its speed, so
// its leading edge leads and its trailing edge follows.
func pillStretch(velocity float32, max float32) float32 {
	if velocity < 0 {
		velocity = -velocity
	}
	s := velocity * 0.02
	if s > max {
		s = max
	}
	return s
}
