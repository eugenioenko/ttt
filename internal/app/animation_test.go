package app

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
)

func TestAnimationFrameSchedulesOneTickOnlyWhileRequested(t *testing.T) {
	var delays []time.Duration
	now := time.Unix(0, 0)
	prevAfter, prevNow := animationAfterFunc, animationNow
	animationAfterFunc = func(d time.Duration, _ func()) { delays = append(delays, d) }
	animationNow = func() time.Time { return now }
	restoreClock := widgets.SetAnimationClock(func() time.Time { return now })
	widgets.SetTransitionsEnabled(true)
	t.Cleanup(func() {
		animationAfterFunc, animationNow = prevAfter, prevNow
		restoreClock()
		widgets.SetTransitionsEnabled(false)
		widgets.TakeAnimationRequest()
	})

	a := &App{}
	screen := &term.TcellScreen{}
	widgets.TakeAnimationRequest()

	a.scheduleAnimationFrame(screen)
	if len(delays) != 0 {
		t.Fatal("an idle frame must not schedule a tick")
	}

	widgets.SpinnerRune()
	a.scheduleAnimationFrame(screen)
	widgets.SpinnerRune()
	a.scheduleAnimationFrame(screen)
	if len(delays) != 1 || delays[0] != widgets.AnimationFrameInterval {
		t.Fatalf("ticks = %v, want one spinner tick pending at a time", delays)
	}

	var tr widgets.Transition
	tr.Start(0, 10, time.Second)
	a.scheduleAnimationFrame(screen)
	if len(delays) != 2 || delays[1] != widgets.TransitionFrameInterval {
		t.Fatalf("ticks = %v, want a transition to replace the slower pending tick", delays)
	}

	now = now.Add(widgets.TransitionFrameInterval)
	a.handleAnimationTick()
	if a.animationPending {
		t.Fatal("the due tick should clear the pending state")
	}
}
