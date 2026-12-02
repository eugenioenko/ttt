package app

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
)

func TestAnimationFrameSchedulesOneTickOnlyWhileRequested(t *testing.T) {
	scheduled := 0
	prev := animationAfterFunc
	animationAfterFunc = func(time.Duration, func()) { scheduled++ }
	t.Cleanup(func() { animationAfterFunc = prev; widgets.TakeAnimationRequest() })

	a := &App{}
	screen := &term.TcellScreen{}
	widgets.TakeAnimationRequest()

	a.scheduleAnimationFrame(screen)
	if scheduled != 0 {
		t.Fatal("an idle frame must not schedule a tick")
	}

	widgets.SpinnerRune()
	a.scheduleAnimationFrame(screen)
	widgets.SpinnerRune()
	a.scheduleAnimationFrame(screen)
	if scheduled != 1 {
		t.Fatalf("scheduled %d ticks, want one pending at a time", scheduled)
	}

	a.handleAnimationTick()
	widgets.SpinnerRune()
	a.scheduleAnimationFrame(screen)
	if scheduled != 2 {
		t.Fatalf("scheduled %d ticks, want the next one after the tick", scheduled)
	}
}
