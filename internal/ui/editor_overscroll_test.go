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

func TestOverscrollReachesRowsAddedByTheScrollbar(t *testing.T) {
	e := newRowsEditor([]string{""}, 40, 10)
	e.WordWrap = true
	renderRows(e)
	width := e.Viewport.Width
	e = newRowsEditor([]string{strings.Repeat("x", 2*width-1)}, 40, 10)
	e.WordWrap = true
	renderRows(e)
	if total := e.layout().total(); total != 2 {
		t.Fatalf("setup: %d rows, want 2", total)
	}
	for want := 1; want <= 2; want++ {
		e.scrollDown(1)
		renderRows(e)
		renderRows(e)
		if top := e.topRow(e.layout()); top != want || !e.scrollbar.Visible() {
			t.Fatalf("top=%d visible=%v, want row %d", top, e.scrollbar.Visible(), want)
		}
	}
}

func TestVerticalScrollbarColumnRevealsHorizontalScrollbar(t *testing.T) {
	for _, count := range []int{5, 30} {
		e := newRowsEditor(numberedLines(count), 40, 10)
		e.Buf.Lines[2] = strings.Repeat("x", 40-e.GutterWidth())
		renderRows(e)
		e.scrollDown(2)
		renderRows(e)
		if !e.scrollbar.Visible() || !e.hscrollbar.Visible() || e.hscrollbar.Y != 9 || e.Viewport.Height != 9 {
			t.Fatalf("%d lines: vertical=%v horizontal=%v y=%d height=%d", count,
				e.scrollbar.Visible(), e.hscrollbar.Visible(), e.hscrollbar.Y, e.Viewport.Height)
		}
	}
}

func TestOverscrollRestoresUnevenSplitWrapWidth(t *testing.T) {
	for _, w := range []int{80, 81} {
		d := NewDiffEditorWidget("test.txt", diff.FileDiff{}, []string{"a", "b"}, []string{"a", "c"}, true)
		d.SetWrapped(true)
		renderDiffEditor(d, w, 3)
		width := d.left.Viewport.Width
		full := strings.Repeat("x", width-1)
		d = NewDiffEditorWidget("test.txt", diff.FileDiff{}, []string{full, full}, []string{full, full + "y"}, true)
		d.SetWrapped(true)
		renderDiffEditor(d, w, 3)
		visible := d.left.scrollbar.Visible()
		lead := d.lead()
		lead.scrollDown(1)
		renderDiffEditor(d, w, 3)
		if d.left.Viewport.Width != width-1 || d.right.Viewport.Width != width-1 {
			t.Fatalf("width %d scrolled: %d/%d, want %d", w, d.left.Viewport.Width, d.right.Viewport.Width, width-1)
		}
		lead.scrollUp(9)
		renderDiffEditor(d, w, 3)
		if visible || d.left.scrollbar.Visible() || d.right.scrollbar.Visible() ||
			d.left.Viewport.Width != width || d.right.Viewport.Width != width {
			t.Fatalf("width %d back at top: first=%v bars=%v/%v widths=%d/%d, want %d", w, visible,
				d.left.scrollbar.Visible(), d.right.scrollbar.Visible(), d.left.Viewport.Width, d.right.Viewport.Width, width)
		}
	}
}

func TestHiddenHorizontalScrollbarIgnoresClicks(t *testing.T) {
	e := newRowsEditor(numberedLines(10), 40, 10)
	e.Buf.Lines[2] = strings.Repeat("x", 40-e.GutterWidth())
	e.scrollDown(2)
	renderRows(e)
	if !e.hscrollbar.Visible() {
		t.Fatal("setup expects a horizontal scrollbar")
	}
	e.scrollUp(2)
	renderRows(e)
	e.HandleEvent(tcell.NewEventMouse(e.GutterWidth()+3, 9, tcell.Button1, tcell.ModNone))
	if e.hscrollbar.IsDragging() || e.Cursor.Line != 9 || e.Cursor.Col != 3 {
		t.Fatalf("dragging=%v cursor=%d:%d, want caret at 9:3", e.hscrollbar.IsDragging(), e.Cursor.Line, e.Cursor.Col)
	}
}

func TestOverscrollScrollbarCountsRewrappedNotes(t *testing.T) {
	e := newRowsEditor(numberedLines(3), 40, 10)
	note := "a " + strings.Repeat("b", 40-e.GutterWidth()-3)
	e.SetDiffOverlay(noteOverlay(map[int]string{0: note}))
	renderRows(e)
	before := e.layout().total()
	e.scrollDown(1)
	renderRows(e)
	total := e.layout().total()
	if total != before+1 {
		t.Fatalf("setup: rows went from %d to %d, want one more", before, total)
	}
	if want := total + e.scrollbar.Height - 1; e.scrollbar.TotalItems != want {
		t.Fatalf("scrollbar covers %d items, want %d", e.scrollbar.TotalItems, want)
	}
}
