package app

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestAnimationTickDuringBracketedPasteIsNotLost(t *testing.T) {
	a := newListenTestApp(t)
	if err := runExecMain(a, func() error { a.animation.pending = true; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []tcell.Event{
		tcell.NewEventPaste(true),
		tcell.NewEventInterrupt(&animationTick{}),
		tcell.NewEventPaste(false),
	} {
		if err := a.Screen.PostEvent(ev); err != nil {
			t.Fatal(err)
		}
	}
	pending := true
	if err := runExecMain(a, func() error { pending = a.animation.pending; return nil }); err != nil {
		t.Fatal(err)
	}
	if pending {
		t.Fatal("a tick that arrived during an empty paste left animations stuck")
	}
}
