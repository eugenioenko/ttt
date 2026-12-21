package ui

import (
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
)

func TestMultiLineDuplicateUndoRedo(t *testing.T) {
	initial := []string{"alpha", "beta", "gamma", "delta"}
	e := newEditorWithLines(initial...)
	e.Undo = &undo.UndoStack{}
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 0}}
	e.Cursor.Line = 2
	e.Cursor.Col = 5

	e.DuplicateLine()
	duplicated := []string{"alpha", "beta", "gamma", "alpha", "beta", "gamma", "delta"}
	if !slices.Equal(e.Buf.Lines, duplicated) {
		t.Fatalf("after DuplicateLine: got %q, want %q", e.Buf.Lines, duplicated)
	}

	e.Undo.Undo(e.Buf)
	if !slices.Equal(e.Buf.Lines, initial) {
		t.Fatalf("after single Undo: got %q, want %q", e.Buf.Lines, initial)
	}

	e.Undo.Redo(e.Buf)
	if !slices.Equal(e.Buf.Lines, duplicated) {
		t.Fatalf("after single Redo: got %q, want %q", e.Buf.Lines, duplicated)
	}
}

func TestMultiLineDeleteUndoRedo(t *testing.T) {
	initial := []string{"alpha", "beta", "gamma", "delta"}
	e := newEditorWithLines(initial...)
	e.Undo = &undo.UndoStack{}
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 0}}
	e.Cursor.Line = 2
	e.Cursor.Col = 5

	e.DeleteLine()
	afterDelete := []string{"delta"}
	if !slices.Equal(e.Buf.Lines, afterDelete) {
		t.Fatalf("after DeleteLine: got %q, want %q", e.Buf.Lines, afterDelete)
	}

	e.Undo.Undo(e.Buf)
	if !slices.Equal(e.Buf.Lines, initial) {
		t.Fatalf("after single Undo: got %q, want %q", e.Buf.Lines, initial)
	}

	e.Undo.Redo(e.Buf)
	if !slices.Equal(e.Buf.Lines, afterDelete) {
		t.Fatalf("after single Redo: got %q, want %q", e.Buf.Lines, afterDelete)
	}
}

func TestMultiLineDeleteAllLinesUndoRedo(t *testing.T) {
	initial := []string{"alpha", "beta", "gamma"}
	e := newEditorWithLines(initial...)
	e.Undo = &undo.UndoStack{}
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 0}}
	e.Cursor.Line = 2
	e.Cursor.Col = 5

	e.DeleteLine()
	if !slices.Equal(e.Buf.Lines, []string{""}) {
		t.Fatalf("after DeleteLine all: got %q, want empty single line", e.Buf.Lines)
	}

	e.Undo.Undo(e.Buf)
	if !slices.Equal(e.Buf.Lines, initial) {
		t.Fatalf("after single Undo: got %q, want %q", e.Buf.Lines, initial)
	}

	e.Undo.Redo(e.Buf)
	if !slices.Equal(e.Buf.Lines, []string{""}) {
		t.Fatalf("after single Redo: got %q, want empty single line", e.Buf.Lines)
	}
}

func TestMultiLineJoinUndoRedo(t *testing.T) {
	initial := []string{"alpha", "  beta", "  gamma", "delta"}
	e := newEditorWithLines(initial...)
	e.Undo = &undo.UndoStack{}
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 0}}
	e.Cursor.Line = 2
	e.Cursor.Col = 7

	e.JoinLines()
	joined := []string{"alpha beta gamma", "delta"}
	if !slices.Equal(e.Buf.Lines, joined) {
		t.Fatalf("after JoinLines: got %q, want %q", e.Buf.Lines, joined)
	}

	e.Undo.Undo(e.Buf)
	if !slices.Equal(e.Buf.Lines, initial) {
		t.Fatalf("after single Undo: got %q, want %q", e.Buf.Lines, initial)
	}

	e.Undo.Redo(e.Buf)
	if !slices.Equal(e.Buf.Lines, joined) {
		t.Fatalf("after single Redo: got %q, want %q", e.Buf.Lines, joined)
	}
}
