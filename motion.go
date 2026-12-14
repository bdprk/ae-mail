package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Motion follows the Editorial design contract's tokens: tactile, directional,
// and settled without bounce.
const (
	motionFast     = 150 * time.Millisecond
	motionStandard = 200 * time.Millisecond
	motionPage     = 280 * time.Millisecond
)

// motionEase is the design contract's cubic-bezier(.32,.72,0,1): fast departure,
// unhurried editorial settle.
var motionEase = ui.CubicBezier(0.32, 0.72, 0, 1)

func motionAnim(d time.Duration) ui.Animation {
	return ui.Animation{Duration: d, Ease: motionEase}
}

type enterState struct {
	id string
}

// enterPose brings el in from offsetY with subtle scale and fade when id changes.
func enterPose(c *ui.Context, el ui.Element, id string, offsetY float32) {
	st := ui.Local(el, "motion-enter", func() enterState { return enterState{} })
	if st.id != id {
		st.id = id
		el.AnimatePose(ui.Pose{Y: offsetY, Scale: 0.992, Fade: 1}, ui.Animation{Duration: time.Millisecond, Ease: ui.Linear})
		c.Invalidate()
		return
	}
	el.AnimatePose(ui.Pose{}, motionAnim(motionPage))
}

// enterSlideX brings el in horizontally from offsetX with fade, used for reading
// pane switches and folder content transitions.
func enterSlideX(c *ui.Context, el ui.Element, id string, offsetX float32) {
	st := ui.Local(el, "motion-slide-x", func() enterState { return enterState{} })
	if st.id != id {
		st.id = id
		el.AnimatePose(ui.Pose{X: offsetX, Fade: 1}, ui.Animation{Duration: time.Millisecond, Ease: ui.Linear})
		c.Invalidate()
		return
	}
	el.AnimatePose(ui.Pose{}, motionAnim(motionPage))
}

// enterScaleFade gives toolbars and floating panels a crisp upward settle.
func enterScaleFade(c *ui.Context, el ui.Element, id string) {
	st := ui.Local(el, "motion-scale-fade", func() enterState { return enterState{} })
	if st.id != id {
		st.id = id
		el.AnimatePose(ui.Pose{Y: 6, Scale: 0.98, Fade: 1}, ui.Animation{Duration: time.Millisecond, Ease: ui.Linear})
		c.Invalidate()
		return
	}
	el.AnimatePose(ui.Pose{}, motionAnim(motionStandard))
}

// motionExpandEase is the design system's expansion curve.
var motionExpandEase = ui.CubicBezier(0.32, 0.72, 0, 1)

func motionExpandAnim() ui.Animation {
	return ui.Animation{Duration: 300 * time.Millisecond, Ease: motionExpandEase}
}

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
