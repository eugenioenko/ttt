package ui

import (
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/gdamore/tcell/v3"
)

func TestInsertLineAtEveryCursor(t *testing.T) {
	below := (*EditorPaneWidget).InsertLineBelow
	above := (*EditorPaneWidget).InsertLineAbove
	for _, tc := range []struct {
		name    string
		lines   []string
		cursors [][2]int
		insert  func(*EditorPaneWidget)
		want    []string
	}{
		{"below", []string{"A", "B", "C"}, [][2]int{{0, 0}, {2, 0}}, below, []string{"A", "x", "B", "C", "x"}},
		{"above", []string{"A", "B", "C"}, [][2]int{{0, 0}, {2, 0}}, above, []string{"x", "A", "B", "x", "C"}},
		{"below with the primary last", []string{"A", "B", "C"}, [][2]int{{2, 1}, {0, 1}, {1, 0}}, below, []string{"A", "x", "B", "x", "C", "x"}},
		{"above with the primary last", []string{"A", "B", "C"}, [][2]int{{2, 1}, {0, 1}, {1, 0}}, above, []string{"x", "A", "x", "B", "x", "C"}},
		{"below twice on one line", []string{"one two", "B"}, [][2]int{{0, 3}, {0, 7}}, below, []string{"one two", "x", "x", "B"}},
		{"above twice on one line", []string{"one two", "B"}, [][2]int{{0, 3}, {0, 7}}, above, []string{"x", "x", "one two", "B"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newMultiCursorEditor(slices.Clone(tc.lines), tc.cursors)
			e.Undo = &undo.UndoStack{}
			tc.insert(e)
			inserted := slices.Clone(e.Buf.Lines)
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
			if !slices.Equal(e.Buf.Lines, tc.want) {
				t.Fatalf("typed=%q, want %q", e.Buf.Lines, tc.want)
			}
			e.Undo.Undo(e.Buf)
			e.Undo.Undo(e.Buf)
			if !slices.Equal(e.Buf.Lines, tc.lines) {
				t.Fatalf("undo=%q, want %q", e.Buf.Lines, tc.lines)
			}
			e.Undo.Redo(e.Buf)
			if !slices.Equal(e.Buf.Lines, inserted) {
				t.Fatalf("redo=%q, want %q", e.Buf.Lines, inserted)
			}
		})
	}
}

func TestInsertLineAtEverySelectionKeepsSelectedText(t *testing.T) {
	for _, tc := range []struct {
		insert func(*EditorPaneWidget)
		want   []string
	}{
		{(*EditorPaneWidget).InsertLineBelow, []string{"foo a", "x", "b", "foo c", "x"}},
		{(*EditorPaneWidget).InsertLineAbove, []string{"x", "foo a", "b", "x", "foo c"}},
	} {
		e := newEditorWithLines("foo a", "b", "foo c")
		e.Selection = &selection.Selection{}
		e.Selection.Start(0, 0)
		e.Cursor.Col = 3
		e.SelectAllOccurrences()
		tc.insert(e)
		e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
		if !slices.Equal(e.Buf.Lines, tc.want) {
			t.Fatalf("typed=%q, want %q", e.Buf.Lines, tc.want)
		}
	}
}

func TestInsertLineAtEveryCursorRevealsFoldedCursors(t *testing.T) {
	e := newFoldedEditor(1, foldSample...)
	e.Cursor.Line = 5
	e.ensureMulti()
	e.Multi.Add(1, 0)
	e.InsertLineBelow()
	if e.Folds.IsCollapsed(1) {
		t.Fatal("the fold should open so the line inserted under its header is visible")
	}
}

func TestInsertLineAtEveryCursorOpensNestedFolds(t *testing.T) {
	for name, insert := range map[string]func(*EditorPaneWidget){
		"below": (*EditorPaneWidget).InsertLineBelow,
		"above": (*EditorPaneWidget).InsertLineAbove,
	} {
		t.Run(name, func(t *testing.T) {
			e := newFoldedEditor(1, "foo", "outer", "  inner", "    foo", "    tail", "end")
			e.Folds.CollapseAll()
			e.Cursor.Line = 0
			e.Selection = &selection.Selection{}
			e.Selection.Start(0, 0)
			e.Cursor.Col = 3
			e.SelectAllOccurrences()
			insert(e)
			if len(e.Multi.Cursors) != 2 {
				t.Fatalf("cursors=%d, want 2", len(e.Multi.Cursors))
			}
			for _, cs := range e.Multi.Cursors {
				if r := e.Folds.ContainingFold(cs.Line); r != nil {
					t.Fatalf("line %d is hidden by the fold at line %d", cs.Line, r.StartLine)
				}
			}
		})
	}
}
