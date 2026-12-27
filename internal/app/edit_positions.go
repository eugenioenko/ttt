package app

import (
	"github.com/eugenioenko/ttt/v2/internal/core/multicursor"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

// completionShift moves positions from the text a completion was requested for
// to the current one as the user keeps typing.
type completionShift struct {
	cursors []multicursor.CursorState
	delta   int
}

func (a *App) completionShift(lines []string) completionShift {
	line, _, cursor := a.identStart()
	buf := a.editorBuffer()
	if line >= len(lines) || line >= len(buf.Lines) {
		return completionShift{}
	}
	delta := len([]rune(buf.Lines[line])) - len([]rune(lines[line]))
	if delta == 0 {
		return completionShift{}
	}
	cursors := a.EditorGroup.GetCursors()
	if len(cursors) < 2 {
		cursors = []multicursor.CursorState{{Line: line, Col: cursor}}
	}
	// Count the primary cursor and every other copy of the same keystroke on this line.
	n := 1
	for _, c := range cursors {
		if c.Line == line && c.Col != cursor {
			n++
		}
	}
	return completionShift{cursors: cursors, delta: delta / n}
}

func (s completionShift) adjust(line, col int, end bool) int {
	// Walk left to right so col includes the shifts at earlier cursors.
	for _, c := range s.cursors {
		if c.Line != line {
			continue
		}
		before := c.Col - s.delta
		if col < before || col == before && !end {
			return min(col, c.Col)
		}
		col += s.delta
	}
	return col
}

func editPosition(e *ui.EditorPaneWidget) *undo.EditPosition {
	pos := &undo.EditPosition{Cursor: undo.CursorPos{Line: e.Cursor.Line, Col: e.Cursor.Col}}
	if e.Selection != nil {
		pos.Selection = *e.Selection
	}
	return pos
}
