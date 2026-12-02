package app

import (
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type animationTick struct{}

type animationTimer interface{ Stop() bool }

var (
	animationAfterFunc = func(d time.Duration, f func()) animationTimer { return time.AfterFunc(d, f) }
	animationNow       = time.Now
)

// animationScheduler owns the event loop's animation tick: at most one
// pending timer, replaced only by an earlier one, and stopped when the event
// loop exits. It is used only on the event loop goroutine.
type animationScheduler struct {
	pending bool
	due     time.Time
	timer   animationTimer
	closed  bool
}

// schedule runs after every redraw. A tick is scheduled only when a drawn
// frame asked for one, so a transition starting during a spinner replaces
// the spinner's slower tick instead of waiting for it.
func (s *animationScheduler) schedule(screen *term.TcellScreen) {
	after, ok := widgets.TakeAnimationRequest()
	if !ok || screen == nil || s.closed {
		return
	}
	due := animationNow().Add(after)
	if s.pending && !due.Before(s.due) {
		return
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	s.pending, s.due = true, due
	s.timer = animationAfterFunc(after, func() {
		_ = screen.PostEvent(tcell.NewEventInterrupt(&animationTick{}))
	})
}

// tick handles a delivered tick. A superseded tick whose timer fired before
// it could be stopped arrives early and leaves the newer one pending.
func (s *animationScheduler) tick() {
	if !animationNow().Before(s.due) {
		s.pending, s.timer = false, nil
	}
}

func (s *animationScheduler) close() {
	s.closed, s.pending = true, false
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// EnableTransitions turns on panel slides for a real terminal. Simulated
// screens leave them off so scripted screenshots show settled layouts.
func EnableTransitions() { widgets.SetTransitionsEnabled(true) }
