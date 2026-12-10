package app

import "github.com/gdamore/tcell/v3"

const wheelButtons = tcell.WheelUp | tcell.WheelDown | tcell.WheelLeft | tcell.WheelRight

const maxWheelBatch = 64

func isWheelOnly(ev *tcell.EventMouse) bool {
	btn := ev.Buttons()
	return btn&wheelButtons != 0 && btn&^wheelButtons == 0
}

// Wheel events can arrive faster than a frame renders; redrawing each one lets them
// pile up and keep scrolling after the gesture ends. The returned event must be handled next.
func drainWheelEvents(next func() tcell.Event, handle func(*tcell.EventMouse)) tcell.Event {
	for range maxWheelBatch {
		ev := next()
		if ev == nil {
			return nil
		}
		mev, ok := ev.(*tcell.EventMouse)
		if !ok || !isWheelOnly(mev) {
			return ev
		}
		handle(mev)
	}
	return nil
}
