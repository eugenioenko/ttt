package ui

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/gdamore/tcell/v3"
)

func TestOverscrollShowsScrollbarInShortFile(t *testing.T) {
	e := newRowsEditor(numberedLines(5), 40, 10)
	renderRows(e)
	width := e.Viewport.Width
	if e.scrollbar.Visible() {
		t.Fatal("unscrolled short file shows a scrollbar")
	}

	e.scrollDown(2)
	rows := renderRows(e)
	if !e.scrollbar.Visible() || e.scrollbar.TopItem != 2 || e.Viewport.Width != width-1 {
		t.Fatalf("overscrolled: visible=%v top=%d width=%d", e.scrollbar.Visible(), e.scrollbar.TopItem, e.Viewport.Width)
	}
	if rows[0] != "line 2" {
		t.Fatalf("first row = %q", rows[0])
	}

	e.scrollUp(2)
	renderRows(e)
	if e.scrollbar.Visible() || e.Viewport.Width != width {
		t.Fatalf("back at top: visible=%v width=%d", e.scrollbar.Visible(), e.Viewport.Width)
	}
	clickAt(e, 39, 9)
	renderRows(e)
	if e.Viewport.TopLine != 0 {
		t.Fatalf("click where the scrollbar was scrolled to line %d", e.Viewport.TopLine)
	}
}

func TestOverscrollThumbDragSurvivesReachingTop(t *testing.T) {
	e := newRowsEditor(numberedLines(8), 40, 10)
	e.scrollDown(7)
	renderRows(e)
	x := e.scrollbar.X
	thumb, _ := e.scrollbar.ThumbPos()
	drag := func(y int, btn tcell.ButtonMask) {
		e.HandleEvent(tcell.NewEventMouse(x, y, btn, tcell.ModNone))
		renderRows(e)
	}
	drag(thumb, tcell.Button1)
	drag(0, tcell.Button1)
	if e.Viewport.TopLine != 0 || !e.scrollbar.IsDragging() || !e.scrollbar.Visible() {
		t.Fatalf("at top: line=%d dragging=%v visible=%v", e.Viewport.TopLine, e.scrollbar.IsDragging(), e.scrollbar.Visible())
	}
	drag(thumb, tcell.Button1)
	if e.Viewport.TopLine != 7 {
		t.Fatalf("drag back down reached line %d, want 7", e.Viewport.TopLine)
	}
	drag(0, tcell.Button1)
	drag(0, tcell.ButtonNone)
	if e.scrollbar.Visible() || e.scrollbar.IsDragging() {
		t.Fatal("scrollbar remained after releasing at the top")
	}
}

func TestOverscrollWithinWrappedLineShowsScrollbar(t *testing.T) {
	e := newRowsEditor([]string{strings.Repeat("x", 100)}, 40, 10)
	e.WordWrap = true
	renderRows(e)
	e.scrollDown(1)
	for range 3 {
		renderRows(e)
		if !e.scrollbar.Visible() || e.topRow(e.layout()) != 1 {
			t.Fatalf("visible=%v top=%d", e.scrollbar.Visible(), e.topRow(e.layout()))
		}
	}
}

func TestStaleScrollPositionDoesNotShowScrollbar(t *testing.T) {
	e := newRowsEditor(numberedLines(3), 40, 10)
	e.Viewport.TopLine = 50
	renderRows(e)
	if e.Viewport.TopLine != 0 || e.scrollbar.Visible() {
		t.Fatalf("top=%d visible=%v", e.Viewport.TopLine, e.scrollbar.Visible())
	}
}

func TestOverscrollKeepsWrappedSplitDiffPanesAligned(t *testing.T) {
	old := numberedLines(6)
	cur := numberedLines(6)
	cur[2] = "changed"
	d := NewDiffEditorWidget("test.txt", diff.FileDiff{}, old, cur, true)
	d.SetWrapped(true)
	renderDiffEditor(d, 81, 12)
	width := d.left.Viewport.Width
	lead := d.lead()
	check := func(visible bool, want int) {
		t.Helper()
		renderDiffEditor(d, 81, 12)
		if d.left.scrollbar.Visible() != visible || d.right.scrollbar.Visible() != visible {
			t.Fatalf("visible left=%v right=%v, want %v", d.left.scrollbar.Visible(), d.right.scrollbar.Visible(), visible)
		}
		if d.left.Viewport.Width != want || d.right.Viewport.Width != want {
			t.Fatalf("widths %d/%d, want %d", d.left.Viewport.Width, d.right.Viewport.Width, want)
		}
	}
	check(false, width)
	lead.scrollDown(2)
	check(true, width-1)
	lead.scrollbar.dragging = true
	lead.setTopRow(lead.layout(), 0)
	check(true, width-1)
	lead.scrollbar.dragging = false
	check(false, width)
}
