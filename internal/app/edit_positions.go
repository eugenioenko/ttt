package app

import (
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

// completionShift moves positions from the text a completion was requested for
// to the current one. Only the word at the cursor can have changed in between.
type completionShift struct {
	line, col, cursor, delta int
}

func (a *App) completionShift(lines []string) completionShift {
	line, _, cursor := a.identStart()
	s := completionShift{line: line, col: cursor, cursor: cursor}
	if buf := a.editorBuffer(); lines != nil && line < len(lines) && line < len(buf.Lines) {
		s.delta = len([]rune(buf.Lines[line])) - len([]rune(lines[line]))
		s.col = cursor - s.delta
	}
	return s
}

func (s completionShift) start(line, col int) int {
	if line == s.line && col > s.col {
		return col + s.delta
	}
	if line == s.line {
		return min(col, s.cursor)
	}
	return col
}

func (s completionShift) end(line, col int) int {
	if line == s.line && col == s.col {
		return s.cursor
	}
	return s.start(line, col)
}

func editPosition(e *ui.EditorPaneWidget) *undo.EditPosition {
	pos := &undo.EditPosition{Cursor: undo.CursorPos{Line: e.Cursor.Line, Col: e.Cursor.Col}}
	if e.Selection != nil {
		pos.Selection = *e.Selection
	}
	return pos
}
