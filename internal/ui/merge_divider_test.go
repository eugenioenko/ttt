package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestMergeDividerDragAcrossLayouts(t *testing.T) {
	g, m, _ := openTestMerge(t)
	g.SetRect(Rect{X: 3, Y: 2, W: 93, H: 30})
	cells := makeGrid(100, 35)
	render := func() { g.Render(NewRenderSurface(cells, g.GetRect())) }
	render()
	drag := func(x, y, toX, toY int, shape string) {
		t.Helper()
		if got := g.PointerShapeAt(x, y); got != shape {
			t.Fatalf("pointer at %d,%d = %q, want %q", x, y, got, shape)
		}
		g.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
		if !g.OwnsPointerCapture() {
			t.Fatal("divider did not capture the drag")
		}
		g.HandleEvent(tcell.NewEventMouse(toX, toY, tcell.Button1, 0))
		render()
		g.HandleEvent(tcell.NewEventMouse(toX, toY, tcell.ButtonNone, 0))
		if g.OwnsPointerCapture() {
			t.Fatal("capture survived release")
		}
	}
	left := m.sources[0].GetRect()
	x := left.X + left.W
	y := m.preview.GetRect().Y - 2
	if cells[y][x].Ch != '┴' || cells[y][x+1].Ch != '─' || cells[y-1][x].Ch != '│' {
		t.Fatal("missing divider junction or lines")
	}
	drag(x, left.Y, x-8, left.Y, term.PointerEWResize)
	if m.sources[0].GetRect().W != left.W-8 {
		t.Fatal("source widths did not update")
	}
	drag(x, y, x, y-4, term.PointerNSResize)
	if m.preview.GetRect().Y != y-2 {
		t.Fatal("Result did not gain four rows")
	}
	topResult := m.preview.GetRect()
	g.SwitchMergeView(config.MergeThree)
	render()
	left, right := m.sources[0].GetRect(), m.sources[1].GetRect()
	result := m.preview.GetRect()
	drag(result.X-1, result.Y, result.X-7, result.Y, term.PointerEWResize)
	if m.sources[1].GetRect() != right || m.preview.GetRect().W != result.W+6 {
		t.Fatal("left edge moved the far source")
	}
	newLeft := m.sources[0].GetRect()
	drag(right.X-1, right.Y, right.X+3, right.Y, term.PointerEWResize)
	if m.sources[0].GetRect() != newLeft || m.preview.GetRect().W != result.W+10 {
		t.Fatal("right edge moved the far source")
	}
	if left.Y != result.Y || left.H != result.H {
		t.Fatal("Result should span the full height")
	}
	g.SwitchMergeView(config.MergeTwo)
	render()
	if m.preview.GetRect() != topResult {
		t.Fatal("layout switch lost the split position")
	}
	drag(x, y-4, x, -100, term.PointerNSResize)
	if m.sources[0].GetRect().H != 1 {
		t.Fatal("upper pane lost its header or final editable row")
	}
	if m.Remaining() != 2 || g.IsDirty() {
		t.Fatal("divider gesture changed a conflict")
	}
}

func TestMergeDividerCancellation(t *testing.T) {
	g, m, _ := openTestMerge(t)
	g.SetRect(Rect{W: 72, H: 20})
	g.Render(NewRenderSurface(makeGrid(72, 20), g.GetRect()))
	p := m.sources[0].GetRect()
	g.HandleEvent(tcell.NewEventMouse(p.X+p.W, p.Y, tcell.Button1, 0))
	if !g.InvalidatePointerInteraction() || g.OwnsPointerCapture() {
		t.Fatal("divider retained capture after invalidation")
	}
}
