package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/anim"
	"github.com/gdamore/tcell/v3"
)

func newRevealMenu() *ContextMenuWidget {
	items := []ContextMenuItem{{Label: "One"}, {Label: "Two"}, {Label: "Three"}, {Label: "Four"}}
	return NewContextMenuWidget(items, 2, 1)
}

func TestMenuUnrollsDownFromItsAnchor(t *testing.T) {
	c := newRevealClock()
	menu := newRevealMenu()
	menu.AnimateOpen(c.engine, revealTestDuration)

	renderContextMenu(menu, 40, 20)
	if r := menu.GetRect(); r.Y != 1 || r.H != 2 {
		t.Fatalf("menu at open = %+v, want only its borders at row 1", r)
	}

	c.advance(revealTestDuration / 2)
	cells := renderContextMenu(menu, 40, 20)
	r := menu.GetRect()
	if want := revealSize(anim.OutCubic(0.5), 6); r.Y != 1 || r.H != want {
		t.Fatalf("menu midway = %+v, want top row 1 and height %d", r, want)
	}
	if got := cells[r.Y+r.H-1][r.X].Ch; got != '└' {
		t.Fatalf("midway bottom-left = %q, want the bottom border", got)
	}
	if got := cells[r.Y+r.H][r.X].Ch; got == '│' || got == '└' {
		t.Fatal("menu drew below its unrolled height")
	}

	c.advance(revealTestDuration)
	renderContextMenu(menu, 40, 20)
	if menu.Animating() || menu.GetRect().H != 6 {
		t.Fatalf("menu after unrolling = %+v, animating %v; want full height 6", menu.GetRect(), menu.Animating())
	}
}

func TestMenuNearBottomUnrollsInPlace(t *testing.T) {
	c := newRevealClock()
	menu := newRevealMenu()
	menu.AnchorY = 18
	menu.AnimateOpen(c.engine, revealTestDuration)

	c.advance(revealTestDuration / 2)
	renderContextMenu(menu, 40, 20)
	if got := menu.GetRect().Y; got != 14 {
		t.Fatalf("menu top while unrolling = %d, want 14 where the full menu fits", got)
	}
}

func TestMenuWithoutEnabledEngineOpensAtOnce(t *testing.T) {
	c := newRevealClock()
	c.engine.SetEnabled(false)
	menu := newRevealMenu()
	menu.AnimateOpen(c.engine, revealTestDuration)
	renderContextMenu(menu, 40, 20)
	if menu.Animating() || menu.GetRect().H != 6 {
		t.Fatalf("menu = %+v, want full height at once", menu.GetRect())
	}
}

func TestMenuInputFinishesUnrollBeforeActing(t *testing.T) {
	for name, ev := range map[string]tcell.Event{
		"right key": tcell.NewEventKey(tcell.KeyRight, "", tcell.ModNone),
		"hover":     tcell.NewEventMouse(5, 2, tcell.ButtonNone, tcell.ModNone),
	} {
		c := newRevealClock()
		items := []ContextMenuItem{{Label: "More", Submenu: []ContextMenuItem{{Label: "Hidden", Command: "x"}}}, {Label: "Two"}}
		menu := NewContextMenuWidget(items, 2, 1)
		menu.firstEvent = false
		menu.AnimateOpen(c.engine, revealTestDuration)
		c.advance(revealTestDuration / 4)
		renderContextMenu(menu, 40, 20)

		menu.HandleEvent(ev)
		if menu.Submenu == nil {
			t.Fatalf("%s: submenu did not open", name)
		}
		if menu.Animating() {
			t.Fatalf("%s: submenu opened while its parent was still unrolling", name)
		}
		renderContextMenu(menu, 40, 20)
		if menu.Submenu.GetRect().W == 0 {
			t.Fatalf("%s: open submenu was not drawn", name)
		}
	}
}
