package ui

import (
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/core/multicursor"
	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
)

func (e *EditorPaneWidget) ensureMulti() {
	if e.Multi == nil {
		e.Multi = multicursor.New(e.Cursor.Line, e.Cursor.Col)
		if e.Selection != nil && e.Selection.Active {
			e.Multi.Cursors[0].Sel = *e.Selection
		}
	}
}

func (e *EditorPaneWidget) syncFromMulti() {
	if e.Multi == nil || len(e.Multi.Cursors) == 0 {
		return
	}
	p := e.Multi.PrimaryCursor()
	e.Cursor.Line = p.Line
	e.Cursor.Col = p.Col
	e.Cursor.Goal = p.Goal
	if e.Selection != nil {
		*e.Selection = p.Sel
	}
}

func (e *EditorPaneWidget) syncToMulti() {
	if e.Multi == nil || len(e.Multi.Cursors) == 0 {
		return
	}
	c := &e.Multi.Cursors[e.Multi.Primary]
	c.Line = e.Cursor.Line
	c.Col = e.Cursor.Col
	c.Goal = e.Cursor.Goal
	if e.Selection != nil {
		c.Sel = *e.Selection
	}
}

func (e *EditorPaneWidget) isMultiActive() bool {
	return e.Multi != nil && e.Multi.IsMulti()
}

func (e *EditorPaneWidget) collapseMulti() {
	if e.Multi == nil {
		return
	}
	e.Multi.CollapseToSingle()
	e.syncFromMulti()
	e.Multi = nil
}

func (e *EditorPaneWidget) addCursorVertical(delta int) {
	if e.Buf == nil || len(e.Buf.Lines) == 0 {
		return
	}
	e.ensureMulti()
	e.syncToMulti()
	// The unchanged primary preserves the goal column across short rows.
	p := e.Multi.PrimaryCursor()
	var x int
	if e.WordWrap {
		l := e.layout()
		row, screenCol := l.rowOf(p.Line, p.Col)
		x = screenCol + e.ghostShiftAtRow(l, row, p.Col)
	} else {
		x = bufColToVisualCol(e.Buf.Lines[p.Line], p.Col, e.resolveTabSize())
	}
	i := 0
	if delta > 0 {
		i = len(e.Multi.Cursors) - 1
	}
	edge := e.Multi.Cursors[i]
	line, col, _ := e.wrappedRowMove(edge.Line, edge.Col, delta, x)
	if line == edge.Line && col == edge.Col {
		return
	}
	e.Multi.Add(line, col)
	e.syncFromMulti()
	e.scrollViewportTo(line, col)
}

func (e *EditorPaneWidget) multiExecRune(r rune) {
	e.normalizeMultiCursors()
	var cmds []undo.EditCommand
	for i := len(e.Multi.Cursors) - 1; i >= 0; i-- {
		cs := &e.Multi.Cursors[i]
		if cmd := e.surroundSelection(r, &cs.Sel, &cs.Line, &cs.Col); cmd != nil {
			eff := e.applyAutoClosingEdit(cmd)
			cmds = append(cmds, eff)
			for _, child := range cmd.Commands {
				insert := child.(*undo.InsertRuneCommand)
				e.shiftLaterCursors(i, insert.Line, insert.Col, 1)
			}
			e.adjustMultiCursorsForMirrors(eff, cmd)
			continue
		}
		hadSelection := cs.Sel.Active
		if cs.Sel.Active {
			start, end := cs.Sel.Range(cs.Line, cs.Col)
			delCmd := &undo.DeleteSelectionCommand{
				StartLine: start.Line, StartCol: start.Col,
				EndLine: end.Line, EndCol: end.Col,
			}
			eff := e.applyAutoClosingEdit(delCmd)
			cmds = append(cmds, eff)
			cs.Line = start.Line
			cs.Col = start.Col
			cs.Sel.Clear()
			e.adjustLaterCursors(i, start, end)
			e.adjustMultiCursorsForMirrors(eff, delCmd)
		}
		if !hadSelection && e.autoClosingSkip(cs.Line, cs.Col, r) {
			cs.Col++
			continue
		}
		var cmd undo.EditCommand = &undo.InsertRuneCommand{Line: cs.Line, Col: cs.Col, Rune: r}
		var close rune
		if !hadSelection {
			close = e.autoClosingCloser(cs.Line, cs.Col, r)
		}
		width := 1
		if close != 0 {
			cmd = &autoClosingInsertCommand{InsertStringCommand: undo.InsertStringCommand{Line: cs.Line, Col: cs.Col, Text: string([]rune{r, close})}}
			width = 2
		}
		eff := e.applyAutoClosingEdit(cmd)
		cmds = append(cmds, eff)
		e.adjustMultiCursorsForMirrors(eff, cmd)
		line, col := cs.Line, cs.Col
		if close != 0 {
			e.rememberAutoClosing(line, col, r, close)
		}
		cs.Col++
		e.shiftLaterCursors(i, line, col, width)
	}
	if len(cmds) > 0 {
		if e.Undo != nil {
			e.Undo.Push(&undo.BatchCommand{Commands: cmds})
		}
		e.bufferDirty = true
	}
	e.syncFromMulti()
}

// multiExecTab inserts one indent unit at every cursor, mirroring how a typed
// character is applied across cursors.
func (e *EditorPaneWidget) multiExecTab() {
	e.normalizeMultiCursors()
	indent := e.IndentUnit()
	n := len([]rune(indent))
	var cmds []undo.EditCommand
	for i := len(e.Multi.Cursors) - 1; i >= 0; i-- {
		cs := &e.Multi.Cursors[i]
		if cs.Sel.Active {
			start, end := cs.Sel.Range(cs.Line, cs.Col)
			delCmd := &undo.DeleteSelectionCommand{
				StartLine: start.Line, StartCol: start.Col,
				EndLine: end.Line, EndCol: end.Col,
			}
			eff := e.applyAutoClosingEdit(delCmd)
			cmds = append(cmds, eff)
			cs.Line = start.Line
			cs.Col = start.Col
			cs.Sel.Clear()
			e.adjustLaterCursors(i, start, end)
			e.adjustMultiCursorsForMirrors(eff, delCmd)
		}
		cmd := &undo.InsertStringCommand{Line: cs.Line, Col: cs.Col, Text: indent}
		eff := e.applyAutoClosingEdit(cmd)
		cmds = append(cmds, eff)
		e.adjustMultiCursorsForMirrors(eff, cmd)
		line, col := cs.Line, cs.Col
		cs.Col += n
		e.shiftLaterCursors(i, line, col, n)
	}
	if e.Undo != nil {
		e.Undo.Push(&undo.BatchCommand{Commands: cmds})
	}
	e.bufferDirty = true
	e.syncFromMulti()
}

func (e *EditorPaneWidget) multiExecBackspace() {
	e.normalizeMultiCursors()
	var cmds []undo.EditCommand
	for i := len(e.Multi.Cursors) - 1; i >= 0; i-- {
		cs := &e.Multi.Cursors[i]
		if cs.Sel.Active {
			start, end := cs.Sel.Range(cs.Line, cs.Col)
			delCmd := &undo.DeleteSelectionCommand{
				StartLine: start.Line, StartCol: start.Col,
				EndLine: end.Line, EndCol: end.Col,
			}
			eff := e.applyAutoClosingEdit(delCmd)
			cmds = append(cmds, eff)
			cs.Line = start.Line
			cs.Col = start.Col
			cs.Sel.Clear()
			e.adjustLaterCursors(i, start, end)
			e.adjustMultiCursorsForMirrors(eff, delCmd)
			continue
		}
		cs.Line = e.Buf.ClampLine(cs.Line)
		if e.autoClosingDelete(cs.Line, cs.Col) {
			cmd := &undo.DeleteSelectionCommand{StartLine: cs.Line, StartCol: cs.Col - 1, EndLine: cs.Line, EndCol: cs.Col + 1}
			eff := e.applyAutoClosingEdit(cmd)
			cmds = append(cmds, eff)
			cs.Col--
			e.shiftLaterCursors(i, cs.Line, cs.Col, -2)
			e.adjustMultiCursorsForMirrors(eff, cmd)
		} else if cs.Col > 0 {
			cmd := &undo.DeleteRuneCommand{Line: cs.Line, Col: cs.Col - 1}
			eff := e.applyAutoClosingEdit(cmd)
			cmds = append(cmds, eff)
			cs.Col--
			e.shiftLaterCursors(i, cs.Line, cs.Col, -1)
			e.adjustMultiCursorsForMirrors(eff, cmd)
		} else if cs.Line > 0 {
			prevLen := len([]rune(e.Buf.Lines[cs.Line-1]))
			cmd := &undo.JoinLineCommand{Line: cs.Line}
			eff := e.applyAutoClosingEdit(cmd)
			cmds = append(cmds, eff)
			e.shiftLaterLines(i, cs.Line, -1)
			cs.Line--
			cs.Col = prevLen
			e.adjustMultiCursorsForMirrors(eff, cmd)
		}
	}
	if len(cmds) > 0 {
		if e.Undo != nil {
			e.Undo.Push(&undo.BatchCommand{Commands: cmds})
		}
		e.bufferDirty = true
	}
	e.Multi.Deduplicate()
	e.syncFromMulti()
}

func (e *EditorPaneWidget) multiExecDelete() {
	e.normalizeMultiCursors()
	var cmds []undo.EditCommand
	for i := len(e.Multi.Cursors) - 1; i >= 0; i-- {
		cs := &e.Multi.Cursors[i]
		if cs.Sel.Active {
			start, end := cs.Sel.Range(cs.Line, cs.Col)
			delCmd := &undo.DeleteSelectionCommand{
				StartLine: start.Line, StartCol: start.Col,
				EndLine: end.Line, EndCol: end.Col,
			}
			eff := e.applyAutoClosingEdit(delCmd)
			cmds = append(cmds, eff)
			cs.Line = start.Line
			cs.Col = start.Col
			cs.Sel.Clear()
			e.adjustLaterCursors(i, start, end)
			e.adjustMultiCursorsForMirrors(eff, delCmd)
			continue
		}
		cs.Line = e.Buf.ClampLine(cs.Line)
		lineLen := len([]rune(e.Buf.Lines[cs.Line]))
		if cs.Col < lineLen {
			cmd := &undo.DeleteRuneCommand{Line: cs.Line, Col: cs.Col, Forward: true}
			eff := e.applyAutoClosingEdit(cmd)
			cmds = append(cmds, eff)
			e.shiftLaterCursors(i, cs.Line, cs.Col, -1)
			e.adjustMultiCursorsForMirrors(eff, cmd)
		} else if cs.Line < len(e.Buf.Lines)-1 {
			cmd := &undo.JoinLineCommand{Line: cs.Line + 1}
			eff := e.applyAutoClosingEdit(cmd)
			cmds = append(cmds, eff)
			e.shiftLaterLines(i, cs.Line+1, -1)
			e.adjustMultiCursorsForMirrors(eff, cmd)
		}
	}
	if len(cmds) > 0 {
		if e.Undo != nil {
			e.Undo.Push(&undo.BatchCommand{Commands: cmds})
		}
		e.bufferDirty = true
	}
	e.Multi.Deduplicate()
	e.syncFromMulti()
}

// multiDeleteWord deletes the selection, or else the word beside the cursor, at every cursor.
func (e *EditorPaneWidget) multiDeleteWord(right bool) {
	e.syncToMulti()
	wordStarts := map[[2]int]bool{}
	for i := range e.Multi.Cursors {
		cs := &e.Multi.Cursors[i]
		if cs.Sel.Active {
			continue
		}
		cs.Line, cs.Col = e.Buf.ClampPosition(cs.Line, cs.Col)
		cs.Sel.Start(cs.Line, cs.Col)
		wordStarts[[2]int{cs.Line, cs.Col}] = right
		runes := []rune(e.Buf.Lines[cs.Line])
		if right {
			cs.Col = wordBoundaryRight(runes, cs.Col)
		} else {
			cs.Col = wordBoundaryLeft(runes, cs.Col)
		}
	}
	// Cursors in the same word cover overlapping text.
	e.Multi.MergeSelections()

	version, prevLines := e.Buf.Version(), len(e.Buf.Lines)
	var cmds []undo.EditCommand
	for i := len(e.Multi.Cursors) - 1; i >= 0; i-- {
		cs := &e.Multi.Cursors[i]
		if !cs.Sel.Active {
			continue
		}
		start, end := cs.Sel.Range(cs.Line, cs.Col)
		cmd := &undo.DeleteSelectionCommand{
			StartLine: start.Line, StartCol: start.Col,
			EndLine: end.Line, EndCol: end.Col,
			Forward: wordStarts[[2]int{start.Line, start.Col}],
		}
		e.applyAutoClosingEdit(cmd)
		cmds = append(cmds, cmd)
		cs.Line, cs.Col = start.Line, start.Col
		cs.Sel.Clear()
		e.adjustLaterCursors(i, start, end)
	}
	if len(cmds) > 0 {
		if e.Undo != nil {
			e.Undo.Push(&undo.BatchCommand{Commands: cmds})
		}
		e.bufferDirty = true
	}
	e.Multi.Deduplicate()
	e.syncFromMulti()
	e.refreshFoldsAfterEdit(version, prevLines)
	e.scrollViewport()
}

func (e *EditorPaneWidget) multiExecEnter() {
	e.normalizeMultiCursors()
	var cmds []undo.EditCommand
	for i := len(e.Multi.Cursors) - 1; i >= 0; i-- {
		cs := &e.Multi.Cursors[i]
		if cs.Sel.Active {
			start, end := cs.Sel.Range(cs.Line, cs.Col)
			delCmd := &undo.DeleteSelectionCommand{
				StartLine: start.Line, StartCol: start.Col,
				EndLine: end.Line, EndCol: end.Col,
			}
			eff := e.applyAutoClosingEdit(delCmd)
			cmds = append(cmds, eff)
			cs.Line = start.Line
			cs.Col = start.Col
			cs.Sel.Clear()
			e.adjustLaterCursors(i, start, end)
			e.adjustMultiCursorsForMirrors(eff, delCmd)
		}
		cs.Line = e.Buf.ClampLine(cs.Line)
		indent := ""
		if e.AutoIndent {
			indent = leadingWhitespace(e.Buf.Lines[cs.Line])
		}
		cmd := &undo.SplitLineCommand{Line: cs.Line, Col: cs.Col}
		eff := e.applyAutoClosingEdit(cmd)
		cmds = append(cmds, eff)
		e.shiftLaterLines(i, cs.Line, 1)
		cs.Line++
		cs.Col = 0
		e.adjustMultiCursorsForMirrors(eff, cmd)
		if len(indent) > 0 {
			indCmd := &undo.InsertStringCommand{Line: cs.Line, Col: 0, Text: indent}
			eff := e.applyAutoClosingEdit(indCmd)
			cmds = append(cmds, eff)
			e.adjustMultiCursorsForMirrors(eff, indCmd)
			cs.Col = len([]rune(indent))
		}
	}
	if e.Undo != nil {
		e.Undo.Push(&undo.BatchCommand{Commands: cmds})
	}
	e.bufferDirty = true
	e.syncFromMulti()
}

func collectOriginalCommands(cmd undo.EditCommand, out map[undo.EditCommand]bool) {
	if batch, ok := cmd.(*undo.BatchCommand); ok {
		for _, child := range batch.Commands {
			collectOriginalCommands(child, out)
		}
		return
	}
	out[cmd] = true
}

// adjustMultiCursorsForMirrors moves every cursor and selection anchor across
// the snippet mirror edits in effective, which are not part of original.
func (e *EditorPaneWidget) adjustMultiCursorsForMirrors(effective, original undo.EditCommand) {
	if e.Multi == nil {
		return
	}
	orig := make(map[undo.EditCommand]bool)
	collectOriginalCommands(original, orig)
	var walk func(undo.EditCommand)
	walk = func(cmd undo.EditCommand) {
		if batch, ok := cmd.(*undo.BatchCommand); ok {
			for _, child := range batch.Commands {
				walk(child)
			}
			return
		}
		if orig[cmd] {
			return
		}
		start, end, inserted, ok := snippetEditSpan(cmd, e.Buf)
		if !ok {
			return
		}
		for i := range e.Multi.Cursors {
			cs := &e.Multi.Cursors[i]
			p := selection.Position{Line: cs.Line, Col: cs.Col}
			if moved := snippetMove(p, start, end, inserted, false); moved != p {
				cs.Line, cs.Col = moved.Line, moved.Col
			}
			if cs.Sel.Active {
				a := cs.Sel.Anchor
				if moved := snippetMove(a, start, end, inserted, false); moved != a {
					cs.Sel.Anchor = moved
				}
			}
		}
	}
	walk(effective)
}

func (e *EditorPaneWidget) adjustLaterCursors(editedIdx int, start, end selection.Position) {
	adjust := func(line, col *int) {
		if *line == end.Line && *col >= end.Col {
			*col = start.Col + (*col - end.Col)
			*line = start.Line
		} else if *line > end.Line {
			*line -= end.Line - start.Line
		}
	}
	for j := editedIdx + 1; j < len(e.Multi.Cursors); j++ {
		cs := &e.Multi.Cursors[j]
		adjust(&cs.Line, &cs.Col)
		if cs.Sel.Active {
			adjust(&cs.Sel.Anchor.Line, &cs.Sel.Anchor.Col)
		}
	}
}

func (e *EditorPaneWidget) shiftLaterCursors(editedIdx, line, col, delta int) {
	for j := editedIdx + 1; j < len(e.Multi.Cursors); j++ {
		cs := &e.Multi.Cursors[j]
		if cs.Line == line && cs.Col >= col {
			cs.Col = max(0, cs.Col+delta)
		}
		if cs.Sel.Active && cs.Sel.Anchor.Line == line && cs.Sel.Anchor.Col >= col {
			cs.Sel.Anchor.Col = max(0, cs.Sel.Anchor.Col+delta)
		}
	}
}

func (e *EditorPaneWidget) shiftLaterLines(editedIdx, fromLine, delta int) {
	for j := editedIdx + 1; j < len(e.Multi.Cursors); j++ {
		if e.Multi.Cursors[j].Line >= fromLine {
			e.Multi.Cursors[j].Line += delta
		}
	}
}

func (e *EditorPaneWidget) multiMoveAll(extend bool, moveFn func(cs *multicursor.CursorState)) {
	e.syncToMulti()
	for i := range e.Multi.Cursors {
		c := &e.Multi.Cursors[i]
		c.Line = e.Buf.ClampLine(c.Line)
		if !extend {
			c.Sel.Clear()
		} else if !c.Sel.Active {
			c.Sel.Start(c.Line, c.Col)
		}
		moveFn(c)
		c.Line = e.Buf.ClampLine(c.Line)
	}
	if extend {
		e.Multi.MergeSelections()
	} else {
		e.Multi.Deduplicate()
	}
	e.syncFromMulti()
}

func (e *EditorPaneWidget) SelectNextOccurrence() {
	if e.Selection == nil {
		return
	}
	word := ""
	if e.Selection.Active {
		word = e.Selection.Text(e.Buf.Lines, e.Cursor.Line, e.Cursor.Col)
	}
	if word == "" {
		e.selectWord(e.Cursor.Line, e.Cursor.Col)
		e.ensureMulti()
		e.syncToMulti()
		return
	}
	e.ensureMulti()
	e.syncToMulti()
	e.Multi.NormalizePrimary()
	e.syncFromMulti()

	lastCursor := e.Multi.Cursors[len(e.Multi.Cursors)-1]
	startLine := lastCursor.Line
	startCol := lastCursor.Col

	for line := startLine; line < len(e.Buf.Lines)+startLine; line++ {
		l := line % len(e.Buf.Lines)
		runes := []rune(e.Buf.Lines[l])
		searchRunes := []rune(word)
		fromCol := 0
		if l == startLine {
			fromCol = startCol
		}
		for col := fromCol; col <= len(runes)-len(searchRunes); col++ {
			if string(runes[col:col+len(searchRunes)]) == word {
				already := false
				for _, c := range e.Multi.Cursors {
					s, end := c.Sel.Range(c.Line, c.Col)
					if s.Line == l && s.Col == col && end.Col == col+len(searchRunes) {
						already = true
						break
					}
				}
				if already {
					continue
				}
				sel := selection.Selection{Active: true, Anchor: selection.Position{Line: l, Col: col}}
				e.Multi.AddWithSelection(l, col+len(searchRunes), sel)
				e.syncFromMulti()
				e.scrollViewportToRange(l, col, col+len(searchRunes))
				return
			}
		}
	}
}

func (e *EditorPaneWidget) SelectAllOccurrences() {
	if e.Selection == nil {
		return
	}
	word := ""
	if e.Selection.Active {
		word = e.Selection.Text(e.Buf.Lines, e.Cursor.Line, e.Cursor.Col)
	}
	if word == "" {
		e.selectWord(e.Cursor.Line, e.Cursor.Col)
		if e.Selection.Active {
			word = e.Selection.Text(e.Buf.Lines, e.Cursor.Line, e.Cursor.Col)
		}
	}
	if word == "" {
		return
	}
	e.ensureMulti()
	e.syncToMulti()

	searchRunes := []rune(word)
	for line := 0; line < len(e.Buf.Lines); line++ {
		runes := []rune(e.Buf.Lines[line])
		for col := 0; col <= len(runes)-len(searchRunes); col++ {
			if string(runes[col:col+len(searchRunes)]) == word {
				sel := selection.Selection{Active: true, Anchor: selection.Position{Line: line, Col: col}}
				e.Multi.AddWithSelection(line, col+len(searchRunes), sel)
			}
		}
	}
	e.syncFromMulti()
}

func (e *EditorPaneWidget) UndoLastCursor() {
	if e.Multi == nil || !e.Multi.IsMulti() {
		return
	}
	e.Multi.RemoveLast()
	if !e.Multi.IsMulti() {
		e.syncFromMulti()
		e.Multi = nil
	} else {
		e.syncFromMulti()
	}
	e.scrollViewport()
}

func (e *EditorPaneWidget) SplitSelectionToLines() {
	if e.Selection == nil || !e.Selection.Active {
		return
	}
	start, end := e.Selection.Range(e.Cursor.Line, e.Cursor.Col)
	if start.Line == end.Line {
		return
	}
	if start.Line >= len(e.Buf.Lines) || end.Line >= len(e.Buf.Lines) {
		e.Selection.Clear()
		return
	}
	// If the selection ends at column 0 of the last line,
	// exclude that line (cursor sits at the start, nothing selected there)
	if end.Col == 0 && end.Line > start.Line {
		end.Line--
		end.Col = len([]rune(e.Buf.Lines[end.Line]))
	}
	if start.Line == end.Line {
		e.Selection.Clear()
		return
	}
	e.ensureMulti()
	e.syncToMulti()
	// Place the primary cursor at the end of the first selected line
	firstLineLen := len([]rune(e.Buf.Lines[start.Line]))
	col := firstLineLen
	primary := &e.Multi.Cursors[e.Multi.Primary]
	primary.Line, primary.Col = start.Line, col
	primary.Sel.Clear()
	primary.Goal.Reset()
	// Add a cursor at the end of each subsequent line in the selection
	for line := start.Line + 1; line <= end.Line; line++ {
		lineLen := len([]rune(e.Buf.Lines[line]))
		c := lineLen
		if line == end.Line && end.Col < c {
			c = end.Col
		}
		e.Multi.Add(line, c)
	}
	e.Selection.Clear()
	// Clear selections on all cursors

	for i := range e.Multi.Cursors {
		e.Multi.Cursors[i].Sel.Clear()
	}
	e.syncFromMulti()
	e.scrollViewport()
}

// Merge before editing so replacing a selection cannot strand a cursor inside it.
func (e *EditorPaneWidget) normalizeMultiCursors() {
	e.syncToMulti()
	e.Multi.MergeSelections()
	e.syncFromMulti()
}

// multiCopyPieces returns selected text or the complete line for each cursor.
func (e *EditorPaneWidget) multiCopyPieces() []string {
	if e.Multi == nil || len(e.Multi.Cursors) == 0 {
		return nil
	}

	e.normalizeMultiCursors()
	pieces := make([]string, 0, len(e.Multi.Cursors))

	for _, cs := range e.Multi.Cursors {
		if cs.Sel.Active {
			pieces = append(
				pieces,
				cs.Sel.Text(e.Buf.Lines, cs.Line, cs.Col),
			)
		} else if cs.Line >= 0 && cs.Line < len(e.Buf.Lines) {
			pieces = append(pieces, e.Buf.Lines[cs.Line])
		}
	}

	return pieces
}

// pastePieces distributes clipboard lines when their count matches
// the number of cursors; otherwise, it repeats the full text.
func pastePieces(text string, n int) []string {
	if n <= 0 {
		return nil
	}
	if n == 1 {
		return []string{text}
	}

	parts := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(parts) == n {
		return parts
	}

	pieces := make([]string, n)
	for i := range pieces {
		pieces[i] = text
	}

	return pieces
}

// multiPasteText inserts clipboard text at each cursor in one undo step.
func (e *EditorPaneWidget) multiPasteText(text string) {
	version := e.Buf.Version()
	if e.Multi == nil || len(e.Multi.Cursors) == 0 {
		return
	}

	e.normalizeMultiCursors()
	pieces := pastePieces(text, len(e.Multi.Cursors))
	var commands []undo.EditCommand

	// Work from bottom to top to avoid shifting later edit positions.
	for i := len(e.Multi.Cursors) - 1; i >= 0; i-- {
		cs := &e.Multi.Cursors[i]

		if cs.Sel.Active {
			start, end := cs.Sel.Range(cs.Line, cs.Col)
			cmd := &undo.DeleteSelectionCommand{
				StartLine: start.Line,
				StartCol:  start.Col,
				EndLine:   end.Line,
				EndCol:    end.Col,
			}
			eff := e.applyAutoClosingEdit(cmd)

			if !undo.IsNoop(cmd) {
				commands = append(commands, eff)
			}

			cs.Line, cs.Col = start.Line, start.Col
			cs.Sel.Clear()
			e.adjustLaterCursors(i, start, end)
			e.adjustMultiCursorsForMirrors(eff, cmd)
		}

		line := e.Buf.ClampLine(cs.Line)
		runes := []rune(e.Buf.Lines[line])
		col := min(max(cs.Col, 0), len(runes))

		parts := strings.Split(pieces[i], "\n")

		if len(parts) == 1 {
			cmd := &undo.InsertStringCommand{
				Line: line,
				Col:  col,
				Text: parts[0],
			}
			eff := e.applyAutoClosingEdit(cmd)
			commands = append(commands, eff)
			cs.Line, cs.Col = line, col+len([]rune(parts[0]))

			// Shift previously processed cursors on the same line.
			e.shiftLaterCursors(i, line, col, len([]rune(parts[0])))
			e.adjustMultiCursorsForMirrors(eff, cmd)
			continue
		}

		newLines := make([]string, 0, len(parts)+1)
		newLines = append(newLines, string(runes[:col])+parts[0])
		newLines = append(newLines, parts[1:len(parts)-1]...)
		newLines = append(
			newLines,
			parts[len(parts)-1]+string(runes[col:]),
		)

		cmd := &undo.ReplaceLinesCommand{
			Start:    line,
			OldLines: []string{e.Buf.Lines[line]},
			NewLines: newLines,
		}
		eff := e.applyAutoClosingEdit(cmd)
		commands = append(commands, eff)

		cs.Line = line + len(parts) - 1
		cs.Col = len([]rune(parts[len(parts)-1]))

		// Earlier insertions shift already-processed cursors down.
		addedLines := len(parts) - 1
		for j := i + 1; j < len(e.Multi.Cursors); j++ {
			other := &e.Multi.Cursors[j]

			if other.Line > line {
				other.Line += addedLines
			} else if other.Line == line && other.Col >= col {
				other.Line += addedLines
				other.Col = len([]rune(parts[len(parts)-1])) + other.Col - col
			}
		}
		e.adjustMultiCursorsForMirrors(eff, cmd)
	}

	if len(commands) > 0 && e.Undo != nil {
		e.Undo.Push(&undo.BatchCommand{Commands: commands})
	}

	e.bufferDirty = true
	e.syncFromMulti()
	e.remapFolds(version)
	e.refreshFolds()
	e.scrollViewport()
}

// adjustSelectionAnchorAfterLineDelete keeps a selection anchor
// aligned when a line above it is removed.
func adjustSelectionAnchorAfterLineDelete(cs *multicursor.CursorState, deletedLine int) {
	if !cs.Sel.Active {
		return
	}

	if cs.Sel.Anchor.Line > deletedLine {
		cs.Sel.Anchor.Line--
	} else if cs.Sel.Anchor.Line == deletedLine {
		cs.Sel.Anchor.Line = deletedLine
		cs.Sel.Anchor.Col = 0
	}
}

// multiCut cuts selections or entire lines in one undo step.
func (e *EditorPaneWidget) multiCut() {
	if e.Multi == nil || len(e.Multi.Cursors) == 0 {
		return
	}
	version := e.Buf.Version()

	e.normalizeMultiCursors()
	// Avoid deleting the same original line more than once.
	seenLines := make(map[int]bool)
	unique := make([]multicursor.CursorState, 0, len(e.Multi.Cursors))
	newPrimary := 0

	for i, cs := range e.Multi.Cursors {
		if !cs.Sel.Active && seenLines[cs.Line] {
			continue
		}

		if !cs.Sel.Active {
			seenLines[cs.Line] = true
		}

		if i == e.Multi.Primary {
			newPrimary = len(unique)
		}

		unique = append(unique, cs)
	}

	e.Multi.Cursors = unique
	e.Multi.Primary = newPrimary

	var commands []undo.EditCommand

	// Process cursors from bottom to top so earlier line positions
	// remain stable as later lines are deleted.
	for i := len(e.Multi.Cursors) - 1; i >= 0; i-- {
		cs := &e.Multi.Cursors[i]

		if cs.Sel.Active {
			start, end := cs.Sel.Range(cs.Line, cs.Col)
			cmd := &undo.DeleteSelectionCommand{
				StartLine: start.Line,
				StartCol:  start.Col,
				EndLine:   end.Line,
				EndCol:    end.Col,
			}
			eff := e.applyAutoClosingEdit(cmd)

			if !undo.IsNoop(cmd) {
				commands = append(commands, eff)
			}

			cs.Line, cs.Col = start.Line, start.Col
			cs.Sel.Clear()
			e.adjustLaterCursors(i, start, end)
			e.adjustMultiCursorsForMirrors(eff, cmd)
			continue
		}

		line := e.Buf.ClampLine(cs.Line)

		if len(e.Buf.Lines) == 1 {
			cmd := &undo.ReplaceLinesCommand{
				Start:    0,
				OldLines: []string{e.Buf.Lines[0]},
				NewLines: []string{""},
			}
			eff := e.applyAutoClosingEdit(cmd)
			commands = append(commands, eff)
			cs.Line, cs.Col = 0, 0
			e.adjustMultiCursorsForMirrors(eff, cmd)
			continue
		}

		cmd := &undo.DeleteLineCommand{Idx: line}
		eff := e.applyAutoClosingEdit(cmd)
		commands = append(commands, eff)
		// Adjust cursor positions and active selection anchors.
		for j := range e.Multi.Cursors {
			other := &e.Multi.Cursors[j]

			adjustSelectionAnchorAfterLineDelete(other, line)

			if other.Line > line {
				other.Line--
			} else if other.Line == line {
				other.Line = e.Buf.ClampLine(line)
				other.Col = 0
			}
		}
		e.adjustMultiCursorsForMirrors(eff, cmd)
	}

	if len(commands) > 0 && e.Undo != nil {
		e.Undo.Push(&undo.BatchCommand{Commands: commands})
	}

	e.bufferDirty = true
	e.remapFolds(version)
	e.refreshFolds()
	e.Multi.Deduplicate()
	e.syncFromMulti()
	e.scrollViewport()
}
