package ui

import (
	"fmt"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestLocationMenuClippingAndDrag(t *testing.T) {
	labels := make([]string, 15)
	for i := range labels {
		labels[i] = fmt.Sprintf("project%d/generated/very-long-shared-directory/service.go:12:1", i)
	}
	menu := NewLocationMenu(labels, 20, 17, nil)
	dismissed := false
	menu.OnDismiss = func() { dismissed = true }
	surface := NewRenderSurface(makeGrid(40, 18), Rect{W: 40, H: 18})
	for i := range 2 {
		menu.SetSelectedIndex(i)
		menu.Render(surface)
		r := menu.GetRect()
		if cell, _ := surface.CellAt(r.X+8, r.Y+r.H); cell.Ch != rune('0'+i) {
			t.Fatalf("selected project %d hidden, got %q", i, cell.Ch)
		}
	}
	r := menu.GetRect()
	mouse := func(x, y int, b tcell.ButtonMask) { menu.HandleEvent(tcell.NewEventMouse(x, y, b, 0)) }
	mouse(r.X+r.W-1, r.Y, tcell.Button1)
	mouse(0, 17, tcell.Button1)
	mouse(0, 17, tcell.ButtonNone)
	if dismissed || menu.ScrollTop() == 0 || menu.OwnsPointerCapture() {
		t.Fatal("drag outside the menu did not scroll and release")
	}
	mouse(0, 17, tcell.Button1)
	if !dismissed {
		t.Fatal("outside click did not dismiss")
	}
}
