package app

import (
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type animationTick struct{}

var animationAfterFunc = func(d time.Duration, f func()) { time.AfterFunc(d, f) }

// scheduleAnimationFrame runs after every redraw. At most one tick is pending;
// the redraw it triggers asks again only if something animated is still drawn.
func (a *App) scheduleAnimationFrame(screen *term.TcellScreen) {
	if !widgets.TakeAnimationRequest() || a.animationPending || screen == nil {
		return
	}
	a.animationPending = true
	animationAfterFunc(widgets.AnimationFrameInterval, func() {
		_ = screen.PostEvent(tcell.NewEventInterrupt(&animationTick{}))
	})
}

func (a *App) handleAnimationTick() {
	a.animationPending = false
}
