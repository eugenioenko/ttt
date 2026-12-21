package app

import "github.com/gdamore/tcell/v3"

const wheelButtons = tcell.WheelUp | tcell.WheelDown | tcell.WheelLeft | tcell.WheelRight

const maxMouseBatch = 64

func isWheelOnly(ev *tcell.EventMouse) bool {
	btn := ev.Buttons()
	return btn&wheelButtons != 0 && btn&^wheelButtons == 0
}

// Redrawing every queued scroll or drag position can leave the screen
// trailing the pointer. The caller must handle the first other event next.
func drainMouseEvents(next func() tcell.Event, accept func(*tcell.EventMouse) bool, handle func(*tcell.EventMouse)) tcell.Event {
	for range maxMouseBatch {
		ev := next()
		if ev == nil {
			return nil
		}
		mev, ok := ev.(*tcell.EventMouse)
		if !ok || !accept(mev) {
			return ev
		}
		handle(mev)
	}
	return nil
}
