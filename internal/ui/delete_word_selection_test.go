package ui

import (
	"reflect"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/gdamore/tcell/v3"
)

// With an active selection, Ctrl+Backspace deletes the selection rather than a
// word from the cursor (matching VS Code).
func TestDeleteWordLeftDeletesSelectionFirst(t *testing.T) {
	e := newEditorWithLines("foobar")
	e.Selection = &selection.Selection{}
	e.Selection.Start(0, 3) // anchor at col 3
	e.Cursor.Line, e.Cursor.Col = 0, 6

	e.DeleteWordLeft()

	if e.Buf.Lines[0] != "foo" {
		t.Fatalf("expected selection %q deleted leaving %q, got %q", "bar", "foo", e.Buf.Lines[0])
	}
	if e.Selection.Active {
		t.Fatal("expected selection cleared after delete")
	}
}

// With an active selection, Ctrl+Delete deletes the selection rather than a word
// to the right of the cursor.
func TestDeleteWordRightDeletesSelectionFirst(t *testing.T) {
	e := newEditorWithLines("foobar")
	e.Selection = &selection.Selection{}
	e.Selection.Start(0, 0) // anchor at col 0
	e.Cursor.Line, e.Cursor.Col = 0, 3

	e.DeleteWordRight()

	if e.Buf.Lines[0] != "bar" {
		t.Fatalf("expected selection %q deleted leaving %q, got %q", "foo", "bar", e.Buf.Lines[0])
	}
	if e.Selection.Active {
		t.Fatal("expected selection cleared after delete")
	}
}

func TestUndoDeleteWordRightKeepsCaretAtStart(t *testing.T) {
	e := newEditorWithLines("foo bar foo")
	e.Cursor.Col = 4
	e.Undo = &undo.UndoStack{}
	e.DeleteWordRight()
	if got := e.Buf.Lines[0]; got != "foo  foo" {
		t.Fatalf("after deleting word: %q, want foo  foo", got)
	}
	pos := e.Undo.Undo(e.Buf)
	if got := e.Buf.Lines[0]; got != "foo bar foo" {
		t.Errorf("after undo: %q, want foo bar foo", got)
	}
	if pos == nil || pos.Line != 0 || pos.Col != 4 {
		t.Errorf("undo caret = %+v, want 0:4", pos)
	}
}

func TestDeleteWordAtEveryCursor(t *testing.T) {
	left := (*EditorPaneWidget).DeleteWordLeft
	right := (*EditorPaneWidget).DeleteWordRight
	for _, tc := range []struct {
		name    string
		lines   []string
		cursors [][2]int
		remove  func(*EditorPaneWidget)
		deleted []string
		typed   []string
	}{
		{"left on several lines", []string{"a one", "b two", "c 界界"}, [][2]int{{0, 5}, {1, 5}, {2, 4}}, left, []string{"a ", "b ", "c "}, []string{"a Y", "b Y", "c Y"}},
		{"right on several lines", []string{"one a", "two b", "界界 c"}, [][2]int{{0, 0}, {1, 0}, {2, 0}}, right, []string{" a", " b", " c"}, []string{"Y a", "Y b", "Y c"}},
		{"left on one line", []string{"one two three"}, [][2]int{{0, 3}, {0, 7}, {0, 13}}, left, []string{"  "}, []string{"Y Y Y"}},
		{"right on one line", []string{"one two three"}, [][2]int{{0, 0}, {0, 4}, {0, 8}}, right, []string{"  "}, []string{"Y Y Y"}},
		{"left inside one word", []string{"foobar baz"}, [][2]int{{0, 3}, {0, 6}, {0, 10}}, left, []string{" "}, []string{"Y Y"}},
		{"right inside one word", []string{"foobar baz"}, [][2]int{{0, 0}, {0, 3}, {0, 7}}, right, []string{" "}, []string{"Y Y"}},
		{"left at line start", []string{"one", "two"}, [][2]int{{0, 3}, {1, 0}}, left, []string{"", "two"}, []string{"Y", "Ytwo"}},
		{"right at line end", []string{"one", "two"}, [][2]int{{0, 3}, {1, 0}}, right, []string{"one", ""}, []string{"oneY", "Y"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newMultiCursorEditor(tc.lines, tc.cursors)
			e.Undo = &undo.UndoStack{}
			original := append([]string(nil), tc.lines...)
			tc.remove(e)
			if !reflect.DeepEqual(e.Buf.Lines, tc.deleted) {
				t.Fatalf("deleted=%q, want %q", e.Buf.Lines, tc.deleted)
			}
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "Y", 0))
			if !reflect.DeepEqual(e.Buf.Lines, tc.typed) {
				t.Fatalf("typed=%q, want %q", e.Buf.Lines, tc.typed)
			}
			e.Undo.Undo(e.Buf)
			e.Undo.Undo(e.Buf)
			if !reflect.DeepEqual(e.Buf.Lines, original) {
				t.Fatalf("undo=%q, want %q", e.Buf.Lines, original)
			}
		})
	}
}

func TestDeleteWordDeletesEverySelection(t *testing.T) {
	for _, remove := range []func(*EditorPaneWidget){
		(*EditorPaneWidget).DeleteWordLeft,
		(*EditorPaneWidget).DeleteWordRight,
	} {
		e := newEditorWithLines("foo = foo + foo", "x foo")
		e.Selection = &selection.Selection{}
		e.Selection.Start(0, 0)
		e.Cursor.Col = 3
		e.SelectAllOccurrences()
		remove(e)
		if want := []string{" =  + ", "x "}; !reflect.DeepEqual(e.Buf.Lines, want) {
			t.Fatalf("deleted=%q, want %q", e.Buf.Lines, want)
		}
		e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "Y", 0))
		if want := []string{"Y = Y + Y", "x Y"}; !reflect.DeepEqual(e.Buf.Lines, want) {
			t.Fatalf("typed=%q, want %q", e.Buf.Lines, want)
		}
	}
}

func TestUndoDeleteWordAtEveryCursorPlacesCaretLikeOneCursor(t *testing.T) {
	left := (*EditorPaneWidget).DeleteWordLeft
	right := (*EditorPaneWidget).DeleteWordRight
	for _, tc := range []struct {
		name     string
		selected bool
		remove   func(*EditorPaneWidget)
		col      int
	}{
		{"left with selections", true, left, 7},
		{"right with selections", true, right, 7},
		{"left without selections", false, left, 7},
		{"right without selections", false, right, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newMultiCursorEditor([]string{"foo foo"}, [][2]int{{0, tc.col - 4}, {0, tc.col}})
			if tc.selected {
				e = newEditorWithLines("foo foo")
				e.Selection = &selection.Selection{}
				e.Selection.Start(0, 0)
				e.Cursor.Col = 3
				e.SelectAllOccurrences()
			}
			e.Undo = &undo.UndoStack{}
			tc.remove(e)
			if got := e.Buf.Lines[0]; got != " " {
				t.Fatalf("deleted=%q, want a space", got)
			}
			if pos := e.Undo.Undo(e.Buf); pos == nil || pos.Line != 0 || pos.Col != tc.col {
				t.Fatalf("undo caret=%+v, want 0:%d", pos, tc.col)
			}
		})
	}
}
