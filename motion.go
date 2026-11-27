package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

var (
	controlMotion = ui.ElementTransition{Colors: true, Duration: 130 * time.Millisecond}
	pressMotion   = ui.Animation{Duration: 105 * time.Millisecond, Ease: ui.EaseOut}
	revealMotion  = ui.Animation{Duration: 205 * time.Millisecond, Ease: ui.EaseOut}
	pageMotion    = ui.ElementTransition{
		Duration: 170 * time.Millisecond,
		Enter:    &ui.Motion{Y: 5, Opacity: .72},
		Exit:     &ui.Motion{},
	}
	ticketMotion = ui.ElementTransition{
		Duration: 210 * time.Millisecond,
		Position: true,
		Enter:    &ui.Motion{Y: -6, Opacity: .65},
		Exit:     &ui.Motion{Y: 4},
	}
	fadeMotion = ui.ElementTransition{
		Duration: 125 * time.Millisecond,
		Enter:    &ui.Motion{},
		Exit:     &ui.Motion{},
	}
	noticeMotion = ui.ElementTransition{
		Duration: 200 * time.Millisecond,
		Enter:    &ui.Motion{Y: 10, Opacity: .60},
		Exit:     &ui.Motion{Y: 6},
	}
)

func pressFeedback(e ui.Element) {
	pose := ui.Pose{}
	if e.Pressed() {
		pose.Scale = .97
	}
	e.Transition(controlMotion).AnimatePose(pose, pressMotion)
}

// An overlay may be mounted with the whole native surface, so its first
// animation frame has to be seeded explicitly before MyGo can retarget it.
func reveal(c *ui.Context, e ui.Element, start ui.Pose) {
	shown := ui.Local(e, "revealed", func() bool { return false })
	if !*shown && !c.Preferences().ReduceMotion {
		*shown = true
		e.AnimatePose(start, revealMotion)
		c.Invalidate()
		return
	}
	*shown = true
	e.AnimatePose(ui.Pose{}, revealMotion)
}

func (a *app) imageDropArea(e ui.Element, p palette, background ui.Color) bool {
	// The element consumes its own drop. The window listener remains the
	// fallback for files dropped elsewhere in the window.
	over := e.FileDragOver()
	if files := e.DroppedFiles(); len(files) > 0 {
		a.uploadFiles(files)
	}
	line := p.dash
	if over {
		background, line = p.soft, p.accent
		e.BorderStyle(ui.BorderSolid)
	}
	e.Background(background).Border(1, line).Transition(controlMotion)
	return over
}
