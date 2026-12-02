package app

import (
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type animationTick struct{}

var (
	animationAfterFunc = func(d time.Duration, f func()) { time.AfterFunc(d, f) }
	animationNow       = time.Now
)

// scheduleAnimationFrame runs after every redraw. A tick is scheduled only
// when a drawn frame asked for one, and a pending tick is replaced only by an
// earlier one, so a transition starting during a spinner is not slowed down.
func (a *App) scheduleAnimationFrame(screen *term.TcellScreen) {
	after, ok := widgets.TakeAnimationRequest()
	if !ok || screen == nil {
		return
	}
	due := animationNow().Add(after)
	if a.animationPending && !due.Before(a.animationDue) {
		return
	}
	a.animationPending = true
	a.animationDue = due
	animationAfterFunc(after, func() {
		_ = screen.PostEvent(tcell.NewEventInterrupt(&animationTick{}))
	})
}

// A superseded tick still arrives; it only costs one extra redraw.
func (a *App) handleAnimationTick() {
	if !animationNow().Before(a.animationDue) {
		a.animationPending = false
	}
}

// EnableTransitions turns on panel slides for a real terminal. Simulated
// screens leave them off so scripted screenshots show settled layouts.
func EnableTransitions() { widgets.SetTransitionsEnabled(true) }
