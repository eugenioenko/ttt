package app

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
)

type fakeAnimationTimer struct {
	delay   time.Duration
	stopped bool
}

func (f *fakeAnimationTimer) Stop() bool {
	f.stopped = true
	return true
}

func TestAnimationSchedulerOwnsOneTimer(t *testing.T) {
	var timers []*fakeAnimationTimer
	now := time.Unix(0, 0)
	prevAfter, prevNow := animationAfterFunc, animationNow
	animationAfterFunc = func(d time.Duration, _ func()) animationTimer {
		timer := &fakeAnimationTimer{delay: d}
		timers = append(timers, timer)
		return timer
	}
	animationNow = func() time.Time { return now }
	restoreClock := widgets.SetAnimationClock(func() time.Time { return now })
	widgets.SetTransitionsEnabled(true)
	t.Cleanup(func() {
		animationAfterFunc, animationNow = prevAfter, prevNow
		restoreClock()
		widgets.SetTransitionsEnabled(false)
		widgets.TakeAnimationRequest()
	})

	var s animationScheduler
	screen := &term.TcellScreen{}
	widgets.TakeAnimationRequest()

	s.schedule(screen)
	if len(timers) != 0 {
		t.Fatal("an idle frame must not schedule a tick")
	}

	widgets.SpinnerRune()
	s.schedule(screen)
	widgets.SpinnerRune()
	s.schedule(screen)
	if len(timers) != 1 || timers[0].delay != widgets.AnimationFrameInterval {
		t.Fatalf("%d timers, want one spinner tick pending at a time", len(timers))
	}

	var tr widgets.Transition
	tr.Start(0, 10, time.Second)
	s.schedule(screen)
	if len(timers) != 2 || timers[1].delay != widgets.TransitionFrameInterval || !timers[0].stopped {
		t.Fatal("a transition should replace and stop the slower pending tick")
	}

	now = now.Add(widgets.TransitionFrameInterval)
	s.tick()
	if s.pending {
		t.Fatal("the due tick should clear the pending state")
	}

	widgets.SpinnerRune()
	s.schedule(screen)
	s.close()
	if !timers[2].stopped || s.pending {
		t.Fatal("closing should stop the pending timer")
	}
	widgets.SpinnerRune()
	s.schedule(screen)
	if len(timers) != 3 {
		t.Fatal("a closed scheduler must not start new timers")
	}
}
