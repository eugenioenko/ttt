package ui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/gdamore/tcell/v3"
)

func TestSelectAllOccurrencesKeepsExistingSelectionDirections(t *testing.T) {
	for _, backward := range []bool{false, true} {
		lines := []string{"界界 gamma", "界界 gamma", "界界 gamma"}
		col, anchor := 8, 3
		if backward {
			col, anchor = 3, 8
		}
		e := newMultiCursorEditor(lines, [][2]int{{1, col}, {2, 3}})
		e.Selection = &selection.Selection{}
		e.Selection.Start(1, anchor)
		e.syncToMulti()
		for i := range e.Multi.Cursors {
			c := &e.Multi.Cursors[i]
			if c.Line == 2 {
				c.Sel.Start(2, 8)
			}
		}
		e.syncFromMulti()
		primary := e.Multi.PrimaryCursor()
		for range 2 {
			e.SelectAllOccurrences()
		}
		if len(e.Multi.Cursors) != 3 {
			t.Fatalf("backward=%v: cursors=%+v", backward, e.Multi.Cursors)
		}
		if got := e.Multi.PrimaryCursor(); got.Line != primary.Line || got.Col != primary.Col || got.Sel != primary.Sel {
			t.Fatalf("primary direction changed: %+v -> %+v", primary, got)
		}
		for _, c := range e.Multi.Cursors {
			start, end := c.Sel.Range(c.Line, c.Col)
			if start != (selection.Position{Line: c.Line, Col: 3}) || end != (selection.Position{Line: c.Line, Col: 8}) {
				t.Fatalf("incorrect selected range: %+v", c)
			}
			if c.Line == 2 && (c.Col != 3 || c.Sel.Anchor.Col != 8) {
				t.Fatalf("secondary direction changed: %+v", c)
			}
		}
		if got := e.multiCopyPieces(); !reflect.DeepEqual(got, []string{"gamma", "gamma", "gamma"}) {
			t.Fatalf("copied=%q", got)
		}
		e.Undo = &undo.UndoStack{}
		e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "Y", 0))
		if !reflect.DeepEqual(e.Buf.Lines, []string{"界界 Y", "界界 Y", "界界 Y"}) {
			t.Fatalf("replacement=%q", e.Buf.Lines)
		}
		e.Undo.Undo(e.Buf)
		if !reflect.DeepEqual(e.Buf.Lines, lines) {
			t.Fatalf("undo=%q", e.Buf.Lines)
		}
	}
}

func TestSelectAllOccurrencesKeepsAdjacentBackwardMatch(t *testing.T) {
	e := newEditorWithLines("gammagamma")
	e.Selection = &selection.Selection{}
	e.Selection.Start(0, 10)
	e.Cursor.Col = 5
	e.SelectAllOccurrences()
	if len(e.Multi.Cursors) != 2 {
		t.Fatalf("adjacent matches=%+v", e.Multi.Cursors)
	}
	e.UndoLastCursor()
	if e.Multi != nil || e.Cursor.Col != 5 || !e.Selection.Active || e.Selection.Anchor.Col != 10 {
		t.Fatalf("removing added cursor lost original backward selection: cursor=%+v selection=%+v", e.Cursor, e.Selection)
	}
}

func TestSelectNextOccurrenceKeepsMatchStartForLongMatch(t *testing.T) {
	word := strings.Repeat("w", 12)
	e := newRowsEditor([]string{word, strings.Repeat("x", 20) + word}, 10, 4)
	e.Selection.Start(0, 0)
	e.Cursor.Col = len(word)
	e.SelectNextOccurrence()
	if e.Viewport.LeftCol != 20 {
		t.Fatalf("LeftCol = %d, want 20 (the match start)", e.Viewport.LeftCol)
	}
}

func TestMoveLinePreservesAdjacentOccurrenceSelections(t *testing.T) {
	e := newEditorWithLines("gammagamma", "tail")
	e.Selection = &selection.Selection{}
	e.Selection.Start(0, 10)
	e.Cursor.Col = 5
	e.SelectAllOccurrences()
	e.MoveLineDown()
	if len(e.Multi.Cursors) != 2 {
		t.Fatalf("moving adjacent matches dropped a selection: %+v", e.Multi.Cursors)
	}
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "Y", 0))
	if !reflect.DeepEqual(e.Buf.Lines, []string{"tail", "YY"}) {
		t.Fatalf("replacement after moving line=%q", e.Buf.Lines)
	}
}
