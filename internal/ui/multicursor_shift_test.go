package ui

import (
	"reflect"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/gdamore/tcell/v3"
)

func TestMultiCursorShiftMovementsCopyAndReplaceEverySelection(t *testing.T) {
	lines := []string{"alpha beta gamma", "界界 tail", "  short end"}
	for _, tc := range []struct {
		name             string
		cols             []int
		move             func(*EditorPaneWidget)
		pieces, replaced []string
	}{
		{"word right", []int{0, 0, 2}, func(e *EditorPaneWidget) { e.MoveWordRight(true) }, []string{"alpha", "界界", "short"}, []string{"Y beta gamma", "Y tail", "  Y end"}},
		{"word left", []int{5, 2, 7}, func(e *EditorPaneWidget) { e.MoveWordLeft(true) }, []string{"alpha", "界界", "short"}, []string{"Y beta gamma", "Y tail", "  Y end"}},
		{"home", []int{10, 7, 7}, func(e *EditorPaneWidget) { e.MoveToLineEdge(false, true) }, []string{"alpha beta", "界界 tail", "short"}, []string{"Y gamma", "Y", "  Y end"}},
		{"end", []int{6, 3, 8}, func(e *EditorPaneWidget) { e.MoveToLineEdge(true, true) }, []string{"beta gamma", "tail", "end"}, []string{"alpha Y", "界界 Y", "  short Y"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newMultiCursorEditor(lines, [][2]int{{0, tc.cols[0]}, {1, tc.cols[1]}, {2, tc.cols[2]}})
			e.Undo = &undo.UndoStack{}
			tc.move(e)
			if got := e.multiCopyPieces(); !reflect.DeepEqual(got, tc.pieces) {
				t.Fatalf("copied pieces=%q, want %q", got, tc.pieces)
			}
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "Y", 0))
			if !reflect.DeepEqual(e.Buf.Lines, tc.replaced) {
				t.Fatalf("replacement=%q, want %q", e.Buf.Lines, tc.replaced)
			}
			e.Undo.Undo(e.Buf)
			if !reflect.DeepEqual(e.Buf.Lines, lines) {
				t.Fatalf("undo=%q, want %q", e.Buf.Lines, lines)
			}
		})
	}
}
