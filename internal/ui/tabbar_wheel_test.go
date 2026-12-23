package ui

import (
	"fmt"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func wheelTabBar(t *testing.T, count int) *TabBarWidget {
	t.Helper()
	tb := NewTabBarWidget()
	tb.OnNextTab = func() { t.Fatal("wheel activated the next tab") }
	tb.OnPrevTab = func() { t.Fatal("wheel activated the previous tab") }
	tabs := make([]Tab, count)
	for i := range tabs {
		tabs[i] = Tab{Name: fmt.Sprintf("file%02d.go", i), Active: i == 0}
	}
	tb.SetTabs(tabs)
	tb.SetRect(Rect{W: 60, H: 3})
	tabLabelX(t, tb, "file00.go")
	return tb
}

func TestTabBarWheelScrollsWithoutSwitching(t *testing.T) {
	tb := wheelTabBar(t, 12)
	scroll := func(button tcell.ButtonMask) {
		t.Helper()
		if tb.HandleEvent(tcell.NewEventMouse(10, 1, button, tcell.ModNone)) != EventConsumed {
			t.Fatal("wheel event escaped the tab strip")
		}
		tb.Render(NewRenderSurface(makeGrid(60, 3), tb.GetRect()))
	}

	scroll(tcell.WheelDown)
	scroll(tcell.WheelRight)
	if tb.ScrollOffset != 2*tabBarWheelStep {
		t.Fatalf("scroll offset = %d, want %d", tb.ScrollOffset, 2*tabBarWheelStep)
	}
	for range 30 {
		scroll(tcell.WheelDown)
	}
	tabLabelX(t, tb, "file11.go")
	if tb.hasOverflowRight || !tb.hasOverflowLeft {
		t.Fatal("scrolling past the last tab did not stop at the right edge")
	}
	end := tb.ScrollOffset
	scroll(tcell.WheelLeft)
	if tb.ScrollOffset != end-tabBarWheelStep {
		t.Fatal("reversing direction did not immediately scroll back")
	}
	for range 30 {
		scroll(tcell.WheelUp)
	}
	if tb.ScrollOffset != 0 {
		t.Fatalf("scroll offset at the left edge = %d, want 0", tb.ScrollOffset)
	}
}

func TestTabBarWheelRevealsNewActiveTab(t *testing.T) {
	tb := wheelTabBar(t, 12)
	for range 10 {
		tb.HandleEvent(tcell.NewEventMouse(10, 1, tcell.WheelDown, tcell.ModNone))
	}
	tb.Render(NewRenderSurface(makeGrid(60, 3), tb.GetRect()))
	if !tb.hasOverflowLeft {
		t.Fatal("expected the active tab to scroll out of view")
	}
	tabs := tb.Tabs[1:]
	tabs[0].Active = true
	tb.SetTabs(tabs)
	tabLabelX(t, tb, "file01.go")
}

func TestTabBarWheelWhenTabsFit(t *testing.T) {
	tb := wheelTabBar(t, 2)
	for _, button := range []tcell.ButtonMask{tcell.WheelDown, tcell.WheelUp} {
		tb.HandleEvent(tcell.NewEventMouse(10, 1, button, tcell.ModNone))
		if tb.ScrollOffset != 0 {
			t.Fatal("tabs that fit should stay put")
		}
	}
}

func TestTabBarChevronAfterWheelDoesNotWrap(t *testing.T) {
	tb := wheelTabBar(t, 12)
	tb.HandleEvent(tcell.NewEventMouse(10, 1, tcell.WheelDown, tcell.ModNone))
	tb.Render(NewRenderSurface(makeGrid(60, 3), tb.GetRect()))
	tb.HandleEvent(tcell.NewEventMouse(1, 1, tcell.Button1, tcell.ModNone))
	tabLabelX(t, tb, "file00.go")
}
