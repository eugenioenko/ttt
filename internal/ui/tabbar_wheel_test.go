package ui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestTabBarWheelSwitchCanBeTurnedOff(t *testing.T) {
	for _, off := range []bool{false, true} {
		switched := 0
		tb := NewTabBarWidget()
		tb.NoWheelSwitch = off
		tb.OnNextTab = func() { switched++ }
		tb.OnPrevTab = func() { switched++ }
		tb.SetTabs([]Tab{{Name: "a.go", Active: true}, {Name: "b.go"}})
		tb.SetRect(Rect{W: 60, H: 3})
		x := tabLabelX(t, tb, "a.go")

		for _, wheel := range []tcell.ButtonMask{tcell.WheelDown, tcell.WheelUp} {
			if got := tb.HandleEvent(tcell.NewEventMouse(x, 1, wheel, tcell.ModNone)); got != EventConsumed {
				t.Errorf("off=%v: wheel event not consumed", off)
			}
		}
		if want := map[bool]int{false: 2, true: 0}[off]; switched != want {
			t.Errorf("off=%v: %d tab switches, want %d", off, switched, want)
		}
	}
}
