package ui

import (
	"fmt"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func wheelTabBar(switched *int) *TabBarWidget {
	tb := NewTabBarWidget()
	tb.OnNextTab = func() { *switched++ }
	tb.OnPrevTab = func() { *switched++ }
	tabs := make([]Tab, 12)
	for i := range tabs {
		tabs[i] = Tab{Name: fmt.Sprintf("file%02d.go", i), Active: i == 0}
	}
	tb.SetTabs(tabs)
	tb.SetRect(Rect{W: 60, H: 3})
	return tb
}

func TestTabBarWheelSwitchesTabsByDefault(t *testing.T) {
	switched := 0
	tb := wheelTabBar(&switched)
	x := tabLabelX(t, tb, "file00.go")
	tb.HandleEvent(tcell.NewEventMouse(x, 1, tcell.WheelDown, tcell.ModNone))
	if switched != 1 {
		t.Fatalf("%d tab switches, want 1", switched)
	}
}

func TestTabBarWheelScrollsStripWhenSwitchingIsOff(t *testing.T) {
	switched := 0
	tb := wheelTabBar(&switched)
	tb.NoWheelSwitch = true
	x := tabLabelX(t, tb, "file00.go")

	tb.HandleEvent(tcell.NewEventMouse(x, 1, tcell.WheelDown, tcell.ModNone))
	tb.HandleEvent(tcell.NewEventMouse(x, 1, tcell.WheelDown, tcell.ModNone))
	tb.Render(NewRenderSurface(makeGrid(60, 3), Rect{W: 60, H: 3}))
	if switched != 0 {
		t.Fatalf("%d tab switches, want none", switched)
	}
	if tb.ScrollOffset != 2*tabBarWheelStep {
		t.Fatalf("scroll offset %d, want %d: the active tab pulled the strip back", tb.ScrollOffset, 2*tabBarWheelStep)
	}

	// Activating another tab brings it into view again.
	tabs := make([]Tab, 12)
	for i := range tabs {
		tabs[i] = Tab{Name: fmt.Sprintf("file%02d.go", i), Active: i == 1}
	}
	tb.SetTabs(tabs)
	tabLabelX(t, tb, "file01.go")
}
