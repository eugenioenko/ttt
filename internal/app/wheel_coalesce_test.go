package app

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

func queuedEvents(evs ...tcell.Event) func() tcell.Event {
	return func() tcell.Event {
		if len(evs) == 0 {
			return nil
		}
		ev := evs[0]
		evs = evs[1:]
		return ev
	}
}

func TestDrainWheelEventsHandlesQueuedWheelAndStopsAtOtherEvent(t *testing.T) {
	key := tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone)
	next := queuedEvents(
		tcell.NewEventMouse(5, 5, tcell.WheelDown, tcell.ModNone),
		tcell.NewEventMouse(5, 5, tcell.WheelDown, tcell.ModNone),
		tcell.NewEventMouse(5, 5, tcell.WheelUp, tcell.ModNone),
		key,
		tcell.NewEventMouse(5, 5, tcell.WheelDown, tcell.ModNone),
	)
	var handled []tcell.ButtonMask
	got := drainWheelEvents(next, func(ev *tcell.EventMouse) { handled = append(handled, ev.Buttons()) })

	want := []tcell.ButtonMask{tcell.WheelDown, tcell.WheelDown, tcell.WheelUp}
	if len(handled) != len(want) {
		t.Fatalf("handled %v, want %v", handled, want)
	}
	for i := range want {
		if handled[i] != want[i] {
			t.Fatalf("handled %v, want %v", handled, want)
		}
	}
	if got != key {
		t.Fatalf("returned %v, want the queued key event", got)
	}
}

func TestDrainWheelEventsLeavesButtonEventsForTheCaller(t *testing.T) {
	click := tcell.NewEventMouse(5, 5, tcell.Button1, tcell.ModNone)
	dragWheel := tcell.NewEventMouse(5, 5, tcell.Button1|tcell.WheelDown, tcell.ModNone)
	for _, ev := range []*tcell.EventMouse{click, dragWheel} {
		got := drainWheelEvents(queuedEvents(ev), func(*tcell.EventMouse) {
			t.Fatalf("handled %v, want it returned", ev.Buttons())
		})
		if got != ev {
			t.Fatalf("returned %v, want %v", got, ev)
		}
	}
}

func TestDrainWheelEventsReturnsNilWhenQueueEmpties(t *testing.T) {
	count := 0
	got := drainWheelEvents(queuedEvents(tcell.NewEventMouse(1, 1, tcell.WheelUp, tcell.ModNone)), func(*tcell.EventMouse) { count++ })
	if got != nil || count != 1 {
		t.Fatalf("got %v after %d handled, want nil after 1", got, count)
	}
}

func TestDrainWheelEventsStopsAtBatchLimit(t *testing.T) {
	evs := make([]tcell.Event, maxWheelBatch+10)
	for i := range evs {
		evs[i] = tcell.NewEventMouse(1, 1, tcell.WheelDown, tcell.ModNone)
	}
	next := queuedEvents(evs...)
	count := 0
	got := drainWheelEvents(next, func(*tcell.EventMouse) { count++ })
	if got != nil || count != maxWheelBatch {
		t.Fatalf("got %v after %d handled, want nil after %d", got, count, maxWheelBatch)
	}
	if next() != evs[maxWheelBatch] {
		t.Fatal("events past the limit were consumed, want them left queued")
	}
}
