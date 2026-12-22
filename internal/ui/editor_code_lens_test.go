package ui

import (
	"reflect"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
)

func TestDecorationNoteAboveRendersAboveLine(t *testing.T) {
	e := newRowsEditor([]string{"a", "b", "c"}, 20, 6)
	o := NewAnnotationOverlay()
	o.NoteTexts[0] = append(o.NoteTexts[0], NoteText{Text: "Run test", Style: term.StyleNote, Above: true, NoFill: true, NoPad: true, Action: "lens-0"})
	e.SetDiffOverlay(o)
	got := renderRows(e)
	want := []string{"Run test", "a", "b", "c", "", ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
	r := e.GetRect()
	grid := makeGrid(r.W, r.H)
	e.Render(NewRenderSurface(grid, Rect{X: 0, Y: 0, W: r.W, H: r.H}))
	if grid[0][e.GutterWidth()+1].Style != term.StyleNote || grid[0][r.W-1].Style != term.StyleDefault {
		t.Fatalf("note styles = %v and %v, want the note style then the editor background", grid[0][e.GutterWidth()+1].Style, grid[0][r.W-1].Style)
	}

	var clicked string
	calls := 0
	e.OnNoteAction = func(action string) { clicked = action; calls++ }
	clickAt(e, e.GutterWidth()+1, 0)
	if clicked != "lens-0" || calls != 1 {
		t.Fatalf("clicked action = %q after %d calls, want lens-0 after 1 call", clicked, calls)
	}
	clickAt(e, e.GutterWidth()+1, 1)
	if calls != 1 {
		t.Fatalf("click below the note invoked the callback (%d calls), want 1", calls)
	}
}

func TestDecorationRowsAboveAndBelowSameAnchor(t *testing.T) {
	e := newRowsEditor([]string{"a", "b", "c"}, 20, 7)
	o := NewAnnotationOverlay()
	o.NoteTexts[0] = append(o.NoteTexts[0], NoteText{Text: "below a", Style: term.StyleNote})
	o.NoteTexts[1] = append(o.NoteTexts[1], NoteText{Text: "above b", Above: true, Style: term.StyleNote})
	e.SetDiffOverlay(o)
	rows := renderRows(e)
	if rows[0] != "a" || rows[3] != "b" {
		t.Fatalf("rows = %q, want both notes between a and b", rows)
	}
	first, second := rows[1], rows[2]
	ok := (first == " below a" && second == " above b") || (first == " above b" && second == " below a")
	if !ok {
		t.Fatalf("rows = %q, want both notes between a and b", rows)
	}
}
