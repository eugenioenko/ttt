package ui

import (
	"strings"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
)

type autoClosingPair struct {
	open, close    selection.Position
	opener, closer rune
}

type autoClosingState struct {
	buf     *buffer.Buffer
	version uint64
	pairs   []autoClosingPair
	path    string
	syntax  *highlight.Highlighter
}

type autoClosingInsertCommand struct{ undo.InsertStringCommand }

func (c *autoClosingInsertCommand) UndoCursor() (int, int) { return c.Line, c.Col }
func (c *autoClosingInsertCommand) RedoCursor() (int, int) { return c.Line, c.Col + 1 }

func (e *EditorPaneWidget) syncAutoClosing() *autoClosingState {
	if e.autoClosing == nil {
		e.autoClosing = &autoClosingState{}
	}
	s := e.autoClosing
	// Undo, reloads and edits outside this pane must never turn existing text into generated pairs.
	if s.buf != e.Buf || s.version != e.Buf.Version() {
		s.pairs = nil
		s.buf, s.version = e.Buf, e.Buf.Version()
	}
	return s
}

func (e *EditorPaneWidget) autoClosingSyntax() *highlight.Highlighter {
	if e.plainText {
		return nil
	}
	if e.Highlighter != nil {
		return e.Highlighter
	}
	s := e.syncAutoClosing()
	if s.path != e.autoClosingPath || s.syntax == nil {
		s.syntax.Close()
		s.path = e.autoClosingPath
		s.syntax = highlight.NewForLines(s.path, e.Buf.Lines)
	}
	return s.syntax
}

func (e *EditorPaneWidget) autoClosingEnabled(r rune) bool {
	enabled := e.AutoClosing.Brackets
	if r == '\'' || r == '"' {
		enabled = e.AutoClosing.Quotes
	}
	return enabled && (e.AutoClosing.PlainText || e.autoClosingSyntax() != nil)
}

func (e *EditorPaneWidget) autoClosingCloser(line, col int, r rune) rune {
	var close rune
	switch r {
	case '(':
		close = ')'
	case '[':
		close = ']'
	case '{':
		close = '}'
	case '\'', '"':
		close = r
	default:
		return 0
	}
	if !e.autoClosingEnabled(r) {
		return 0
	}
	runes := []rune(e.Buf.Lines[line])
	if col < 0 || col > len(runes) {
		return 0
	}
	if col < len(runes) && !unicode.IsSpace(runes[col]) && !closingBrackets[runes[col]] {
		return 0
	}
	if r == close {
		if autoClosingEscaped(runes, col) {
			return 0
		}
		if col > 0 && (unicode.IsLetter(runes[col-1]) || unicode.IsDigit(runes[col-1]) || runes[col-1] == '_') {
			return 0
		}
	}
	if !e.AutoClosing.InStrings {
		if h := e.autoClosingSyntax(); h != nil {
			inside, known := h.StringAt(e.Buf, line, col)
			if !known || inside {
				return 0
			}
		}
	}
	return close
}

func (e *EditorPaneWidget) rememberAutoClosing(line, col int, open, close rune) {
	s := e.syncAutoClosing()
	s.pairs = append(s.pairs, autoClosingPair{
		open:   selection.Position{Line: line, Col: col},
		close:  selection.Position{Line: line, Col: col + 1},
		opener: open, closer: close,
	})
}

func (e *EditorPaneWidget) autoClosingPairAt(line, col int) int {
	s := e.syncAutoClosing()
	for i := len(s.pairs) - 1; i >= 0; i-- {
		p := s.pairs[i]
		if p.close.Line == line && p.close.Col == col && e.autoClosingEnabled(p.opener) {
			return i
		}
	}
	return -1
}

func (e *EditorPaneWidget) autoClosingSkip(line, col int, r rune) bool {
	if !e.AutoClosing.SkipClosing {
		return false
	}
	if (r == '\'' || r == '"') && autoClosingEscaped([]rune(e.Buf.Lines[line]), col) {
		return false
	}
	i := e.autoClosingPairAt(line, col)
	if i < 0 || e.autoClosing.pairs[i].closer != r {
		return false
	}
	e.autoClosing.pairs = append(e.autoClosing.pairs[:i], e.autoClosing.pairs[i+1:]...)
	if e.Undo != nil {
		e.Undo.BreakGroup()
	}
	return true
}

func (e *EditorPaneWidget) autoClosingDelete(line, col int) bool {
	if !e.AutoClosing.DeletePairs {
		return false
	}
	i := e.autoClosingPairAt(line, col)
	return i >= 0 && e.autoClosing.pairs[i].open == (selection.Position{Line: line, Col: col - 1})
}

func (e *EditorPaneWidget) applyAutoClosingEdit(cmd undo.EditCommand) undo.EditCommand {
	if batch, ok := cmd.(*undo.BatchCommand); ok {
		return e.applyAutoClosingBatch(batch)
	}
	if e.autoClosing == nil {
		return e.applyEdit(cmd)
	}
	s := e.prepareAutoClosingEdit(cmd)
	effective := e.applyEdit(cmd)
	if batch, ok := effective.(*undo.BatchCommand); ok {
		e.transformAutoClosingMirrors(s, batch.Commands[1:])
	}
	s.version = e.Buf.Version()
	return effective
}

// applyAutoClosingBatch applies all children of a batch before mirroring the
// final placeholder text, so replacement deletions and insertions stay valid.
func (e *EditorPaneWidget) applyAutoClosingBatch(batch *undo.BatchCommand) undo.EditCommand {
	leaves := flattenEditLeaves(batch)
	root := e.snippetTop()
	var refs []snippetPlaceholderRef
	effective := make([]undo.EditCommand, 0, len(leaves))
	changed := len(leaves) != len(batch.Commands)
	var acs *autoClosingState
	for _, leaf := range leaves {
		var s *autoClosingState
		if e.autoClosing != nil {
			s = e.prepareAutoClosingEdit(leaf)
			acs = s
		}
		applied := e.applyEditLeaf(leaf, &refs)
		if applied != leaf {
			changed = true
		}
		effective = append(effective, applied)
		if s != nil {
			s.version = e.Buf.Version()
		}
	}
	mirrors := e.mirrorSnippetRefs(root, refs)
	if len(mirrors) > 0 {
		changed = true
		if acs != nil {
			e.transformAutoClosingMirrors(acs, mirrors)
			acs.version = e.Buf.Version()
		}
		if e.snippets != nil {
			e.snippets.version = e.Buf.Version()
		}
		effective = append(effective, mirrors...)
	}
	if !changed {
		return batch
	}
	after := batch.After
	if len(mirrors) > 0 {
		if after != nil {
			after = e.shiftAfterPosition(after, mirrors)
		} else if len(effective) > 0 {
			after = e.snippetAfterEditBatch(leaves, mirrors)
		}
	} else if after == nil && len(effective) > 0 {
		after = effectiveAfterPosition(effective[len(effective)-1])
	}
	return &undo.BatchCommand{Commands: effective, Before: batch.Before, After: after, GroupAnchor: batch.GroupAnchor}
}

func (e *EditorPaneWidget) shiftAfterPosition(after *undo.EditPosition, mirrors []undo.EditCommand) *undo.EditPosition {
	shifted := *after
	pos := selection.Position{Line: shifted.Cursor.Line, Col: shifted.Cursor.Col}
	anchor := shifted.Selection.Anchor
	for _, mirror := range mirrors {
		start, end, inserted, ok := snippetEditSpan(mirror, e.Buf)
		if !ok {
			continue
		}
		pos = snippetMove(pos, start, end, inserted, false)
		if shifted.Selection.Active {
			anchor = snippetMove(anchor, start, end, inserted, false)
		}
	}
	shifted.Cursor = undo.CursorPos{Line: pos.Line, Col: pos.Col}
	shifted.Selection.Anchor = anchor
	return &shifted
}

func flattenEditLeaves(cmd undo.EditCommand) []undo.EditCommand {
	if batch, ok := cmd.(*undo.BatchCommand); ok {
		var out []undo.EditCommand
		for _, child := range batch.Commands {
			out = append(out, flattenEditLeaves(child)...)
		}
		return out
	}
	return []undo.EditCommand{cmd}
}

func (e *EditorPaneWidget) prepareAutoClosingEdit(cmd undo.EditCommand) *autoClosingState {
	s := e.syncAutoClosing()
	if len(s.pairs) != 0 {
		if start, end, inserted, ok := e.autoClosingEditSpan(cmd); ok {
			s.transformPairs(start, end, inserted)
		} else {
			s.pairs = nil
		}
	}
	return s
}

func (e *EditorPaneWidget) transformAutoClosingMirrors(s *autoClosingState, mirrors []undo.EditCommand) {
	for _, mirror := range mirrors {
		if len(s.pairs) == 0 {
			return
		}
		if start, end, inserted, ok := e.autoClosingEditSpan(mirror); ok {
			s.transformPairs(start, end, inserted)
		} else {
			s.pairs = nil
			return
		}
	}
}

func effectiveAfterPosition(cmd undo.EditCommand) *undo.EditPosition {
	if batch, ok := cmd.(*undo.BatchCommand); ok {
		if batch.After != nil {
			return batch.After
		}
		if len(batch.Commands) > 0 {
			return effectiveAfterPosition(batch.Commands[len(batch.Commands)-1])
		}
		return nil
	}
	pos, ok := snippetCursorAfterCommand(cmd)
	if !ok {
		return nil
	}
	return &undo.EditPosition{Cursor: undo.CursorPos{Line: pos.Line, Col: pos.Col}}
}

func (s *autoClosingState) transformPairs(start, end, inserted selection.Position) {
	kept := s.pairs[:0]
	for _, p := range s.pairs {
		open, openOK := autoClosingMove(p.open, start, end, inserted)
		close, closeOK := autoClosingMove(p.close, start, end, inserted)
		if openOK && closeOK {
			p.open, p.close = open, close
			kept = append(kept, p)
		}
	}
	s.pairs = kept
}

func (e *EditorPaneWidget) autoClosingEditSpan(cmd undo.EditCommand) (start, end, inserted selection.Position, ok bool) {
	switch c := cmd.(type) {
	case *autoClosingInsertCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		inserted = selection.Position{Col: 2}
	case *undo.InsertRuneCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		inserted.Col = 1
	case *undo.InsertStringCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		inserted.Col = len([]rune(c.Text))
	case *undo.DeleteRuneCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = selection.Position{Line: c.Line, Col: c.Col + 1}
	case *undo.DeleteSelectionCommand:
		start = selection.Position{Line: c.StartLine, Col: c.StartCol}
		end = selection.Position{Line: c.EndLine, Col: c.EndCol}
	case *undo.SplitLineCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		inserted.Line = 1
	case *undo.JoinLineCommand:
		if c.Line > 0 && c.Line < len(e.Buf.Lines) {
			start = selection.Position{Line: c.Line - 1, Col: len([]rune(e.Buf.Lines[c.Line-1]))}
			end = selection.Position{Line: c.Line}
		}
	case *undo.PasteCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		lines := strings.Split(c.Text, "\n")
		inserted = selection.Position{Line: len(lines) - 1, Col: len([]rune(lines[len(lines)-1]))}
	default:
		return start, end, inserted, false
	}
	return start, end, inserted, true
}

func autoClosingMove(p, start, end, inserted selection.Position) (selection.Position, bool) {
	before := func(a, b selection.Position) bool { return a.Line < b.Line || (a.Line == b.Line && a.Col < b.Col) }
	if before(p, start) {
		return p, true
	}
	if before(p, end) {
		return p, false
	}
	if p.Line == end.Line {
		p.Col -= end.Col
		p.Col += inserted.Col
		if inserted.Line == 0 {
			p.Col += start.Col
		}
	}
	p.Line += start.Line + inserted.Line - end.Line
	return p, true
}

func autoClosingEscaped(runes []rune, col int) bool {
	slashes := 0
	for i := min(col, len(runes)) - 1; i >= 0 && runes[i] == '\\'; i-- {
		slashes++
	}
	return slashes%2 != 0
}
