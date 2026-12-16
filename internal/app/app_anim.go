package app

import (
	"time"

	"github.com/eugenioenko/ttt/v2/internal/anim"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/ui"

	"github.com/gdamore/tcell/v3"
)

type animFrame struct{}

// animationState drives anim.Engine from the event loop. The engine starts
// disabled: only a running event loop draws frames, and tests and headless
// --exec scripts that redraw by hand must see layouts settle at once.
type animationState struct {
	engine *anim.Engine
	// framesReady is set once the event loop draws frames on a real terminal.
	framesReady bool
	// framePending is true while a timer will post the next animFrame, so a
	// burst of events never stacks timers.
	framePending bool
}

func newAnimationState() animationState {
	engine := anim.NewEngine(nil)
	engine.SetEnabled(false)
	return animationState{engine: engine}
}

func (a *App) wireAnimations() {
	a.SplitPanel.Anim = a.anim.engine
	a.Sidebar.Sliding = a.SplitPanel.Animating
	a.ContentSplit.Anim = a.anim.engine
}

// enableAnimationFrames is called by the event loop, which draws the frames.
// Headless --exec runs leave them off so each scripted step shows its result.
func (a *App) enableAnimationFrames() {
	if a.Screen != nil {
		_, a.anim.framesReady = a.Screen.Tty()
	}
	a.applyAnimationSettings(*a.Settings)
}

func (a *App) applyAnimationSettings(s config.Settings) {
	a.anim.engine.SetEnabled(a.anim.framesReady && s.Appearance.IsAnimationsEnabled())
}

func (a *App) animationDuration() time.Duration {
	return time.Duration(a.Settings.Appearance.AnimationDurationMs()) * time.Millisecond
}

func (a *App) unrollMenu(menu *ui.ContextMenuWidget) {
	menu.AnimateOpen(a.anim.engine, a.animationDuration())
}

func (a *App) beginAnimationFrame() { a.anim.engine.BeginFrame() }

// endAnimationFrame runs after a frame is drawn and asks for the next one
// while anything still moves.
func (a *App) endAnimationFrame() {
	a.anim.engine.Step()
	if a.anim.framePending || a.Screen == nil {
		return
	}
	wait, ok := a.anim.engine.NextFrame()
	if !ok {
		return
	}
	a.anim.framePending = true
	screen := a.Screen
	time.AfterFunc(wait, func() {
		_ = screen.PostEvent(tcell.NewEventInterrupt(&animFrame{}))
	})
}

func (a *App) handleAnimFrame() { a.anim.framePending = false }
