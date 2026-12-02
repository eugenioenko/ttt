package ui

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type boxOverlay struct {
	BaseWidget
	box Rect
}

func (b *boxOverlay) Render(surface Surface) {
	for y := b.box.Y; y < b.box.Y+b.box.H; y++ {
		for x := b.box.X; x < b.box.X+b.box.W; x++ {
			surface.SetCell(x, y, term.Cell{Ch: '#'})
		}
	}
}

func (b *boxOverlay) HandleEvent(tcell.Event) EventResult { return EventConsumed }

func withTransitionClock(t *testing.T) *time.Time {
	t.Helper()
	now := time.Unix(0, 0)
	restore := widgets.SetAnimationClock(func() time.Time { return now })
	widgets.SetTransitionsEnabled(true)
	t.Cleanup(func() {
		restore()
		widgets.SetTransitionsEnabled(false)
		widgets.TakeAnimationRequest()
	})
	return &now
}

func renderRoot(r *Root) [][]term.Cell {
	widgets.BeginAnimationFrame()
	cells := makeGrid(r.Width, r.Height)
	r.Render(cells)
	return cells
}

func overlayRows(cells [][]term.Cell, box Rect) int {
	rows := 0
	for y := box.Y; y < box.Y+box.H; y++ {
		if cells[y][box.X].Ch == '#' {
			rows++
		}
	}
	return rows
}

func newOverlayRoot() *Root {
	r := NewRoot(NewSidebarWidget())
	r.Width, r.Height = 40, 20
	return r
}

func TestOverlayRollsOpenThenClosed(t *testing.T) {
	now := withTransitionClock(t)
	r := newOverlayRoot()
	box := Rect{X: 5, Y: 4, W: 10, H: 10}
	menu := &boxOverlay{box: box}

	r.PushOverlay(Overlay{Widget: menu, Modal: true})
	*now = now.Add(OverlayTransitionDuration / 4)
	if rows := overlayRows(renderRoot(r), box); rows == 0 || rows >= box.H {
		t.Fatalf("rows mid-open = %d, want a partial roll from the top", rows)
	}
	if !widgets.TransitionDrawn() {
		t.Fatal("a rolling overlay should hide the terminal cursor for the frame")
	}
	*now = now.Add(OverlayTransitionDuration)
	if rows := overlayRows(renderRoot(r), box); rows != box.H {
		t.Fatalf("rows open = %d, want %d", rows, box.H)
	}

	r.PopOverlay()
	*now = now.Add(OverlayTransitionDuration / 4)
	if rows := overlayRows(renderRoot(r), box); rows == 0 || rows >= box.H {
		t.Fatalf("rows mid-close = %d, want the last frame rolling up", rows)
	}
	*now = now.Add(OverlayTransitionDuration)
	if rows := overlayRows(renderRoot(r), box); rows != 0 {
		t.Fatalf("rows closed = %d, want 0", rows)
	}
	if len(r.closingOverlays) != 0 || len(r.overlayAnimations) != 0 {
		t.Fatal("finished transitions must be released")
	}
}

func TestNewOverlayReplacesClosingOne(t *testing.T) {
	now := withTransitionClock(t)
	r := newOverlayRoot()
	first := &boxOverlay{box: Rect{X: 0, Y: 0, W: 5, H: 5}}
	r.PushOverlay(Overlay{Widget: first, Modal: true})
	*now = now.Add(time.Second)
	renderRoot(r)
	r.PopOverlay()
	r.PushOverlay(Overlay{Widget: &boxOverlay{box: Rect{X: 20, Y: 0, W: 5, H: 5}}, Modal: true})
	if rows := overlayRows(renderRoot(r), first.box); rows != 0 {
		t.Fatalf("closed menu still drawn %d rows after the next one opened", rows)
	}
}

func TestOverlayDrawsSettledWithoutTransitions(t *testing.T) {
	r := newOverlayRoot()
	box := Rect{X: 2, Y: 2, W: 4, H: 4}
	r.PushOverlay(Overlay{Widget: &boxOverlay{box: box}, Modal: true})
	if rows := overlayRows(renderRoot(r), box); rows != box.H {
		t.Fatalf("rows = %d, want the overlay drawn at once", rows)
	}
	r.PopOverlay()
	if rows := overlayRows(renderRoot(r), box); rows != 0 {
		t.Fatalf("rows = %d, want the overlay gone at once", rows)
	}
}

func TestRemovingALowerOverlayDoesNotRollOverTheOneAbove(t *testing.T) {
	now := withTransitionClock(t)
	r := newOverlayRoot()
	lower := &boxOverlay{box: Rect{X: 0, Y: 0, W: 10, H: 10}}
	upper := &boxOverlay{box: Rect{X: 20, Y: 0, W: 10, H: 10}}
	r.PushOverlay(Overlay{Widget: lower, Modal: true})
	r.PushOverlay(Overlay{Widget: upper, Modal: true})
	*now = now.Add(time.Second)
	renderRoot(r)

	r.RemoveOverlay(lower)
	if len(r.closingOverlays) != 0 || r.overlayAnimations[lower] != nil {
		t.Fatal("an overlay removed from under another must close at once")
	}
	if rows := overlayRows(renderRoot(r), lower.box); rows != 0 {
		t.Fatalf("removed lower overlay still drawn on %d rows", rows)
	}
}

func TestClosingOverlayKeepsImagesSuppressedUntilItIsGone(t *testing.T) {
	now := withTransitionClock(t)
	r := newOverlayRoot()
	r.PushOverlay(Overlay{Widget: &boxOverlay{box: Rect{X: 2, Y: 2, W: 6, H: 6}}, Modal: true})
	*now = now.Add(time.Second)
	renderRoot(r)

	r.PopOverlay()
	*now = now.Add(OverlayTransitionDuration / 2)
	widgets.BeginAnimationFrame()
	if !r.drawsClosingOverlay() {
		t.Fatal("a closing overlay mid-roll should keep images suppressed")
	}
	*now = now.Add(OverlayTransitionDuration)
	widgets.BeginAnimationFrame()
	if r.drawsClosingOverlay() {
		t.Fatal("a finished closing overlay must release images on the same frame")
	}
}
