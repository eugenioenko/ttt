package undo

import (
	"slices"
	"strings"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/selection"
)

// EditCommand defines the interface for undoable buffer edits.
type EditCommand interface {
	Apply(b *buffer.Buffer)
	Undo(b *buffer.Buffer)
}

// UndoStack manages undo and redo stacks with automatic grouping of
// consecutive character inserts and deletes.
type UndoStack struct {
	undo             []EditCommand
	redo             []EditCommand
	grouping         bool
	savePoint        int // Undo-stack boundary; -1 means it is no longer reachable.
	inTransaction    bool
	transactionDepth int
	transactionIdx   int
	// DeleteCursorStart controls where the cursor lands after undoing a
	// DeleteSelectionCommand. When true, cursor goes to the start of the
	// restored text (Emacs convention); when false, to the end (default).
	DeleteCursorStart bool
}

func (s *UndoStack) BeginTransaction() {
	s.grouping = false
	if s.transactionDepth == 0 {
		s.transactionIdx = len(s.undo)
	}
	s.transactionDepth++
	s.inTransaction = true
}

func (s *UndoStack) EndTransaction() {
	s.EndTransactionAt(nil)
}

func (s *UndoStack) EndTransactionAt(after *EditPosition) {
	if s.transactionDepth == 0 {
		return
	}
	s.transactionDepth--
	s.grouping = false
	if s.transactionDepth > 0 {
		// Inner scope of a nested transaction: keep the outer transaction
		// active and preserve its start index.
		return
	}
	s.inTransaction = false
	idx := s.transactionIdx
	if idx >= len(s.undo) {
		return
	}
	// Boundaries inside the batch disappear; boundaries at its end or in redo shift.
	if s.savePoint > idx {
		if s.savePoint < len(s.undo) {
			s.savePoint = -1
		} else {
			s.savePoint -= len(s.undo) - idx - 1
		}
	}

	cmds := make([]EditCommand, len(s.undo)-idx)
	copy(cmds, s.undo[idx:])
	s.undo = s.undo[:idx]
	batch := &BatchCommand{Commands: cmds, After: after}
	if batch.After == nil {
		batch.After = finalExplicitAfter(cmds[len(cmds)-1])
	}
	s.undo = append(s.undo, batch)
}

// finalExplicitAfter returns the explicit After state of the last nested
// entry, or nil when none was recorded.
func finalExplicitAfter(cmd EditCommand) *EditPosition {
	for {
		batch, ok := cmd.(*BatchCommand)
		if !ok {
			return nil
		}
		if batch.After != nil {
			return batch.After
		}
		if len(batch.Commands) == 0 {
			return nil
		}
		cmd = batch.Commands[len(batch.Commands)-1]
	}
}

func (s *UndoStack) MarkSaved() {
	s.grouping = false
	s.savePoint = len(s.undo)
}

// AtSavePoint compares history boundaries, not buffer contents.
func (s *UndoStack) AtSavePoint() bool {
	return len(s.undo) == s.savePoint
}

// Push adds a command to the undo stack and clears the redo stack.
// Consecutive InsertRuneCommand or DeleteRuneCommand at adjacent positions
// are automatically grouped so a single undo reverses the whole sequence.
func (s *UndoStack) Push(cmd EditCommand) {
	if IsNoop(cmd) {
		return
	}
	// A saved boundary in the redo history is lost when this edit discards it.
	if s.savePoint > len(s.undo) {
		s.savePoint = -1
	}
	s.redo = nil
	if s.grouping {
		if len(s.undo) > 0 {
			if grp, ok := s.undo[len(s.undo)-1].(*BatchCommand); ok {
				if canGroup(grp, cmd) {
					grp.Commands = append(grp.Commands, cmd)
					if pos := cursorAfterRedo(cmd); pos != nil {
						grp.After = &EditPosition{Cursor: *pos}
					}
					return
				}
			}
		}
		s.grouping = false
	}

	switch cmd.(type) {
	case *InsertRuneCommand, *DeleteRuneCommand:
		grp := &BatchCommand{Commands: []EditCommand{cmd}}
		s.undo = append(s.undo, grp)
		s.grouping = true
	default:
		s.undo = append(s.undo, cmd)
	}
}

// AppendToTop adds a command to the most recent undo entry, so it is undone
// together with the edit it followed. It does not apply the command.
func (s *UndoStack) AppendToTop(cmd EditCommand) {
	if IsNoop(cmd) {
		return
	}
	if len(s.undo) == 0 {
		s.undo = append(s.undo, &BatchCommand{Commands: []EditCommand{cmd}})
		return
	}
	top := s.undo[len(s.undo)-1]
	if batch, ok := top.(*BatchCommand); ok {
		if batch.After == nil {
			if pos := cursorAfterRedo(batch); pos != nil {
				batch.After = &EditPosition{Cursor: *pos}
			}
		}
		batch.Commands = append(batch.Commands, cmd)
		return
	}
	batch := &BatchCommand{Commands: []EditCommand{top, cmd}}
	if pos := cursorAfterRedo(top); pos != nil {
		batch.After = &EditPosition{Cursor: *pos}
	}
	s.undo[len(s.undo)-1] = batch
}

// SetTopAfter updates the final cursor and selection state for the current
// undo entry when it is a batch.
func (s *UndoStack) SetTopAfter(pos EditPosition) {
	if len(s.undo) == 0 {
		return
	}
	batch, ok := s.undo[len(s.undo)-1].(*BatchCommand)
	if !ok {
		return
	}
	batch.After = &pos
}

// BreakGroup ends the current undo group so the next Push starts a new one.
func (s *UndoStack) BreakGroup() {
	s.grouping = false
}

// ContinueGroup allows subsequent rune inserts to be appended to the
// current top-of-stack entry. Used after replaceSelection so that typing
// over a selection groups the replacement with continued typing.
func (s *UndoStack) ContinueGroup() {
	s.grouping = true
}

func canGroup(grp *BatchCommand, cmd EditCommand) bool {
	if len(grp.Commands) == 0 {
		return false
	}
	var last EditCommand
	for _, v := range slices.Backward(grp.Commands) {
		switch v.(type) {
		case *InsertRuneCommand, *DeleteRuneCommand:
			last = v
		}
		if last != nil {
			break
		}
	}
	switch lc := last.(type) {
	case *InsertRuneCommand:
		if ic, ok := cmd.(*InsertRuneCommand); ok {
			if ic.Line != lc.Line || ic.Col != lc.Col+1 {
				return false
			}
			// Space/tab after non-space starts a new group (space belongs with the next word)
			if (ic.Rune == ' ' || ic.Rune == '\t') && lc.Rune != ' ' && lc.Rune != '\t' {
				return false
			}
			return true
		}
	case *DeleteRuneCommand:
		if dc, ok := cmd.(*DeleteRuneCommand); ok {
			return dc.Line == lc.Line && (dc.Col == lc.Col-1 || dc.Col == lc.Col)
		}
	}
	return false
}

// CursorPos represents a cursor position returned by Undo/Redo.
type CursorPos struct {
	Line, Col int
}

type EditPosition struct {
	Cursor    CursorPos
	Selection selection.Selection
}

// Undo undoes the last command and returns where the cursor should be placed.
func (s *UndoStack) Undo(b *buffer.Buffer) *CursorPos {
	pos, _ := s.UndoWithSelection(b)
	return pos
}

func (s *UndoStack) UndoWithSelection(b *buffer.Buffer) (*CursorPos, selection.Selection) {
	if len(s.undo) == 0 {
		return nil, selection.Selection{}
	}
	s.grouping = false
	cmd := s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]
	cmd.Undo(b)
	s.redo = append(s.redo, cmd)
	if batch, ok := cmd.(*BatchCommand); ok && batch.Before != nil {
		before := *batch.Before
		return clampCursorPos(b, &before.Cursor), before.Selection
	}
	return clampCursorPos(b, s.cursorAfterUndo(cmd)), selection.Selection{}
}

// Redo re-applies the last undone command and returns where the cursor should be placed.
func (s *UndoStack) Redo(b *buffer.Buffer) *CursorPos {
	pos, _ := s.RedoWithSelection(b)
	return pos
}

func (s *UndoStack) RedoWithSelection(b *buffer.Buffer) (*CursorPos, selection.Selection) {
	if len(s.redo) == 0 {
		return nil, selection.Selection{}
	}
	s.grouping = false
	cmd := s.redo[len(s.redo)-1]
	s.redo = s.redo[:len(s.redo)-1]
	cmd.Apply(b)
	s.undo = append(s.undo, cmd)
	if batch, ok := cmd.(*BatchCommand); ok && batch.After != nil {
		after := *batch.After
		return clampCursorPos(b, &after.Cursor), after.Selection
	}
	return clampCursorPos(b, cursorAfterRedo(cmd)), selection.Selection{}
}

// lineCursor lets a command defined outside this package report a cursor.
// Move Line wraps its ReplaceLinesCommand, so the type switch never sees it.
type lineCursor interface {
	UndoCursor() (line, col int)
	RedoCursor() (line, col int)
}

func clampCursorPos(b *buffer.Buffer, pos *CursorPos) *CursorPos {
	if pos == nil || len(b.Lines) == 0 {
		return pos
	}
	if pos.Line < 0 {
		pos.Line = 0
	} else if pos.Line >= len(b.Lines) {
		pos.Line = len(b.Lines) - 1
	}
	return pos
}

func (s *UndoStack) cursorAfterUndo(cmd EditCommand) *CursorPos {
	switch c := cmd.(type) {
	case *InsertRuneCommand:
		return &CursorPos{c.Line, c.Col}
	case *DeleteRuneCommand:
		if c.Forward {
			return &CursorPos{c.Line, c.Col}
		}
		return &CursorPos{c.Line, c.Col + 1}
	case *InsertStringCommand:
		return &CursorPos{c.Line, c.Col}
	case *SplitLineCommand:
		return &CursorPos{c.Line, c.Col}
	case *JoinLineCommand:
		return &CursorPos{c.Line - 1, c.PrevLen}
	case *JoinNextLineCommand:
		return &CursorPos{c.Line, c.JoinCol}
	case *DeleteSelectionCommand:
		if c.Forward || s.DeleteCursorStart {
			return &CursorPos{c.StartLine, c.StartCol}
		}
		return &CursorPos{c.EndLine, c.EndCol}
	case *PasteCommand:
		return &CursorPos{c.Line, c.Col}
	case *InsertLineCommand:
		line := c.Idx
		if !c.Above && line > 0 {
			line--
		}
		return &CursorPos{line, 0}
	case *DeleteLineCommand:
		return &CursorPos{c.Idx, 0}
	case *SwapLineCommand:
		return &CursorPos{c.Line1, 0}
	case *ReplaceLinesCommand:
		return &CursorPos{c.Start, 0}
	case *BatchCommand:
		if len(c.Commands) > 0 {
			return s.cursorAfterUndo(c.Commands[0])
		}
	case lineCursor:
		line, col := c.UndoCursor()
		return &CursorPos{line, col}
	}
	return nil
}

func cursorAfterRedo(cmd EditCommand) *CursorPos {
	switch c := cmd.(type) {
	case *InsertRuneCommand:
		return &CursorPos{c.Line, c.Col + 1}
	case *DeleteRuneCommand:
		return &CursorPos{c.Line, c.Col}
	case *InsertStringCommand:
		return &CursorPos{c.Line, c.Col + len([]rune(c.Text))}
	case *SplitLineCommand:
		return &CursorPos{c.Line + 1, 0}
	case *JoinLineCommand:
		return &CursorPos{c.Line - 1, c.PrevLen}
	case *JoinNextLineCommand:
		return &CursorPos{c.Line, c.JoinCol}
	case *DeleteSelectionCommand:
		return &CursorPos{c.StartLine, c.StartCol}
	case *PasteCommand:
		lines := splitLines(c.Text)
		if len(lines) == 1 {
			return &CursorPos{c.Line, c.Col + len([]rune(lines[0]))}
		}
		return &CursorPos{c.Line + len(lines) - 1, len([]rune(lines[len(lines)-1]))}
	case *InsertLineCommand:
		return &CursorPos{c.Idx, 0}
	case *DeleteLineCommand:
		return &CursorPos{c.Idx, 0}
	case *SwapLineCommand:
		return &CursorPos{c.Line2, 0}
	case *ReplaceLinesCommand:
		return &CursorPos{c.Start, 0}
	case *BatchCommand:
		if len(c.Commands) > 0 {
			return cursorAfterRedo(c.Commands[len(c.Commands)-1])
		}
	case lineCursor:
		line, col := c.RedoCursor()
		return &CursorPos{line, col}
	}
	return nil
}

// InsertRuneCommand implements EditCommand for inserting a rune.
type InsertRuneCommand struct {
	Line, Col int
	Rune      rune
}

func (c *InsertRuneCommand) Apply(b *buffer.Buffer) {
	b.InsertRune(c.Line, c.Col, c.Rune)
}

func (c *InsertRuneCommand) Undo(b *buffer.Buffer) {
	b.DeleteRune(c.Line, c.Col)
}

// DeleteRuneCommand implements EditCommand for deleting a rune.
type DeleteRuneCommand struct {
	Line, Col int
	Rune      rune
	Forward   bool // the Delete key: the cursor sat on Col, not after it
}

func (c *DeleteRuneCommand) Apply(b *buffer.Buffer) {
	if c.Line < 0 || c.Line >= len(b.Lines) {
		return
	}
	runes := []rune(b.Lines[c.Line])
	if c.Col < 0 || c.Col >= len(runes) {
		return
	}
	c.Rune = runes[c.Col]
	b.DeleteRune(c.Line, c.Col)
}

func (c *DeleteRuneCommand) Undo(b *buffer.Buffer) {
	b.InsertRune(c.Line, c.Col, c.Rune)
}

// SplitLineCommand implements EditCommand for splitting a line (Enter key).
type SplitLineCommand struct {
	Line, Col int
}

func (c *SplitLineCommand) Apply(b *buffer.Buffer) {
	if c.Line < 0 || c.Line >= len(b.Lines) {
		return
	}
	line := []rune(b.Lines[c.Line])
	col := c.Col
	if col < 0 {
		col = 0
	}
	if col > len(line) {
		col = len(line)
	}
	left := string(line[:col])
	right := string(line[col:])
	b.Splice(c.Line, 1, left, right)
	b.Dirty = true
}

func (c *SplitLineCommand) Undo(b *buffer.Buffer) {
	if c.Line+1 >= len(b.Lines) {
		return
	}
	b.Splice(c.Line, 2, b.Lines[c.Line]+b.Lines[c.Line+1])
	b.Dirty = true
}

// JoinLineCommand implements EditCommand for joining a line with the previous one (Backspace at col 0).
type JoinLineCommand struct {
	Line    int
	PrevLen int
}

func (c *JoinLineCommand) Apply(b *buffer.Buffer) {
	if c.Line <= 0 || c.Line >= len(b.Lines) {
		return
	}
	c.PrevLen = len([]rune(b.Lines[c.Line-1]))
	b.Splice(c.Line-1, 2, b.Lines[c.Line-1]+b.Lines[c.Line])
	b.Dirty = true
}

func (c *JoinLineCommand) Undo(b *buffer.Buffer) {
	if c.Line-1 < 0 || c.Line-1 >= len(b.Lines) {
		return
	}
	combined := []rune(b.Lines[c.Line-1])
	left := string(combined[:c.PrevLen])
	right := string(combined[c.PrevLen:])
	b.Splice(c.Line-1, 1, left, right)
	b.Dirty = true
}

// JoinNextLineCommand implements EditCommand for joining the current line with the next one.
// It trims leading whitespace from the next line and joins with a single space
// (unless the current line ends with a space or the trimmed next line is empty).
type JoinNextLineCommand struct {
	Line     int    // the current line (joins with Line+1)
	JoinCol  int    // column where the join happened (set by Apply)
	NextText string // original text of the next line (for undo)
}

func (c *JoinNextLineCommand) Apply(b *buffer.Buffer) {
	if c.Line < 0 || c.Line >= len(b.Lines)-1 {
		return
	}
	currentLine := b.Lines[c.Line]
	nextLine := b.Lines[c.Line+1]
	c.NextText = nextLine

	trimmed := strings.TrimLeftFunc(nextLine, unicode.IsSpace)
	currentRunes := []rune(currentLine)
	c.JoinCol = len(currentRunes)

	separator := ""
	if len(currentRunes) > 0 && trimmed != "" && currentRunes[len(currentRunes)-1] != ' ' {
		separator = " "
	}

	b.Splice(c.Line, 2, currentLine+separator+trimmed)
	b.Dirty = true
}

func (c *JoinNextLineCommand) Undo(b *buffer.Buffer) {
	if c.Line < 0 || c.Line >= len(b.Lines) {
		return
	}
	// Restore the current line to its original length
	currentRunes := []rune(b.Lines[c.Line])
	b.Splice(c.Line, 1, string(currentRunes[:c.JoinCol]), c.NextText)
	b.Dirty = true
}

// InsertLineCommand implements EditCommand for inserting a line.
type InsertLineCommand struct {
	Idx   int
	Text  string
	Above bool // inserted at the caret; undo stays on Idx instead of the line above
}

func (c *InsertLineCommand) Apply(b *buffer.Buffer) {
	b.InsertLine(c.Idx, c.Text)
}

func (c *InsertLineCommand) Undo(b *buffer.Buffer) {
	b.DeleteLine(c.Idx)
}

type DeleteLineCommand struct {
	Idx  int
	Text string
}

func (c *DeleteLineCommand) Apply(b *buffer.Buffer) {
	if c.Idx < 0 || c.Idx >= len(b.Lines) {
		return
	}
	c.Text = b.Lines[c.Idx]
	b.DeleteLine(c.Idx)
	b.Dirty = true
}

func (c *DeleteLineCommand) Undo(b *buffer.Buffer) {
	b.InsertLine(c.Idx, c.Text)
}

type SwapLineCommand struct {
	Line1, Line2 int // Line1 is the pre-move line; Line2 is where it moved
}

func (c *SwapLineCommand) Apply(b *buffer.Buffer) {
	if c.Line1 < 0 || c.Line2 < 0 || c.Line1 >= len(b.Lines) || c.Line2 >= len(b.Lines) {
		return
	}
	l1, l2 := b.Lines[c.Line1], b.Lines[c.Line2]
	b.SetLine(c.Line1, l2)
	b.SetLine(c.Line2, l1)
	b.Dirty = true
}

func (c *SwapLineCommand) Undo(b *buffer.Buffer) {
	c.Apply(b)
}

// InsertStringCommand implements EditCommand for inserting multiple runes (e.g. tab spaces).
type InsertStringCommand struct {
	Line, Col int
	Text      string
}

func (c *InsertStringCommand) Apply(b *buffer.Buffer) {
	if c.Line < 0 || c.Line >= len(b.Lines) {
		return
	}
	runes := []rune(b.Lines[c.Line])
	col := c.Col
	if col > len(runes) {
		col = len(runes)
	}
	insert := []rune(c.Text)
	newRunes := append([]rune{}, runes[:col]...)
	newRunes = append(newRunes, insert...)
	newRunes = append(newRunes, runes[col:]...)
	b.SetLine(c.Line, string(newRunes))
	b.Dirty = true
}

func (c *InsertStringCommand) Undo(b *buffer.Buffer) {
	if c.Line < 0 || c.Line >= len(b.Lines) {
		return
	}
	runes := []rune(b.Lines[c.Line])
	tLen := len([]rune(c.Text))
	col := c.Col
	if col+tLen > len(runes) {
		return
	}
	newRunes := append(runes[:col], runes[col+tLen:]...)
	b.SetLine(c.Line, string(newRunes))
	b.Dirty = true
}

// IsNoop reports whether cmd was applied without changing the buffer, so it
// should not be recorded as an undo step.
func IsNoop(cmd EditCommand) bool {
	n, ok := cmd.(interface{ Noop() bool })
	return ok && n.Noop()
}

// DeleteSelectionCommand deletes a multi-line range and stores the deleted text for undo.
type DeleteSelectionCommand struct {
	StartLine, StartCol int
	EndLine, EndCol     int
	Forward             bool
	Deleted             string
	applied             bool
}

// Noop reports whether the last Apply deleted nothing (an empty, reversed or
// out-of-range selection).
func (c *DeleteSelectionCommand) Noop() bool {
	return !c.applied
}

func (c *DeleteSelectionCommand) normalize(b *buffer.Buffer) bool {
	if c.StartLine < 0 || c.StartLine >= len(b.Lines) || c.EndLine < c.StartLine {
		return false
	}
	if c.EndLine >= len(b.Lines) {
		c.EndLine = len(b.Lines) - 1
		c.EndCol = len([]rune(b.Lines[c.EndLine]))
	}
	c.StartCol = clampCol(c.StartCol, len([]rune(b.Lines[c.StartLine])))
	c.EndCol = clampCol(c.EndCol, len([]rune(b.Lines[c.EndLine])))
	if c.StartLine == c.EndLine && c.StartCol > c.EndCol {
		c.StartCol = c.EndCol
	}
	return true
}

func clampCol(col, length int) int {
	if col < 0 {
		return 0
	}
	if col > length {
		return length
	}
	return col
}

func (c *DeleteSelectionCommand) ComputeDeleted(b *buffer.Buffer) string {
	if !c.normalize(b) {
		return ""
	}

	startRunes := []rune(b.Lines[c.StartLine])
	if c.StartLine == c.EndLine {
		c.Deleted = string(startRunes[c.StartCol:c.EndCol])
		return c.Deleted
	}

	endRunes := []rune(b.Lines[c.EndLine])
	var del []rune
	del = append(del, startRunes[c.StartCol:]...)
	del = append(del, '\n')
	for l := c.StartLine + 1; l < c.EndLine; l++ {
		del = append(del, []rune(b.Lines[l])...)
		del = append(del, '\n')
	}
	del = append(del, endRunes[:c.EndCol]...)
	c.Deleted = string(del)
	return c.Deleted
}

func (c *DeleteSelectionCommand) Apply(b *buffer.Buffer) {
	c.applied = false
	if !c.normalize(b) || c.ComputeDeleted(b) == "" {
		return
	}
	c.applied = true

	startRunes := []rune(b.Lines[c.StartLine])
	endRunes := []rune(b.Lines[c.EndLine])
	b.Splice(c.StartLine, c.EndLine-c.StartLine+1, string(startRunes[:c.StartCol])+string(endRunes[c.EndCol:]))
	b.Dirty = true
}

func (c *DeleteSelectionCommand) Undo(b *buffer.Buffer) {
	if !c.applied || c.StartLine >= len(b.Lines) {
		return
	}

	// Split current merged line at StartCol
	runes := []rune(b.Lines[c.StartLine])
	sc := c.StartCol
	if sc > len(runes) {
		sc = len(runes)
	}
	prefix := string(runes[:sc])
	suffix := string(runes[sc:])

	// Re-insert deleted text
	delLines := splitLines(c.Deleted)
	delLines[0] = prefix + delLines[0]
	delLines[len(delLines)-1] += suffix
	b.Splice(c.StartLine, 1, delLines...)
	b.Dirty = true
}

type PasteCommand struct {
	Line, Col int
	Text      string
	Suffix    string
}

func (c *PasteCommand) Apply(b *buffer.Buffer) {
	if c.Line < 0 || c.Line >= len(b.Lines) {
		return
	}
	lines := splitLines(c.Text)
	currentRunes := []rune(b.Lines[c.Line])
	col := c.Col
	if col > len(currentRunes) {
		col = len(currentRunes)
	}
	prefix := string(currentRunes[:col])

	lines[0] = prefix + lines[0]
	lines[len(lines)-1] += c.Suffix
	b.Splice(c.Line, 1, lines...)
	b.Dirty = true
}

func (c *PasteCommand) Undo(b *buffer.Buffer) {
	lines := splitLines(c.Text)
	if len(lines) == 1 {
		if c.Line < 0 || c.Line >= len(b.Lines) {
			return
		}
		runes := []rune(b.Lines[c.Line])
		tLen := len([]rune(lines[0]))
		col := c.Col
		if col+tLen > len(runes) {
			return
		}
		newRunes := append(runes[:col], runes[col+tLen:]...)
		b.SetLine(c.Line, string(newRunes))
	} else {
		if c.Line < 0 || c.Line >= len(b.Lines) {
			return
		}
		runes := []rune(b.Lines[c.Line])
		col := c.Col
		if col > len(runes) {
			col = len(runes)
		}
		restored := string(runes[:col]) + c.Suffix
		endLine := c.Line + len(lines) - 1
		if endLine >= len(b.Lines) {
			endLine = len(b.Lines) - 1
		}
		b.Splice(c.Line, endLine-c.Line+1, restored)
	}
	b.Dirty = true
}

type BatchCommand struct {
	Commands []EditCommand
	Before   *EditPosition
	After    *EditPosition
}

func (c *BatchCommand) Apply(b *buffer.Buffer) {
	for _, cmd := range c.Commands {
		cmd.Apply(b)
	}
}

func (c *BatchCommand) Undo(b *buffer.Buffer) {
	for i := len(c.Commands) - 1; i >= 0; i-- {
		c.Commands[i].Undo(b)
	}
}

// ReplaceLinesCommand replaces a contiguous range of buffer lines with new content.
// Used by sort, reverse, and unique line operations.
// The caller must set OldLines to the current buffer content being replaced
// and NewLines to the desired replacement.
type ReplaceLinesCommand struct {
	Start    int      // first line index (inclusive)
	OldLines []string // original lines (caller must populate before exec)
	NewLines []string // replacement lines
}

func (c *ReplaceLinesCommand) Apply(b *buffer.Buffer) {
	if c.Start < 0 || c.Start >= len(b.Lines) {
		return
	}
	end := c.Start + len(c.OldLines)
	if end > len(b.Lines) {
		end = len(b.Lines)
	}
	b.Splice(c.Start, end-c.Start, c.NewLines...)
	b.Dirty = true
}

func (c *ReplaceLinesCommand) Undo(b *buffer.Buffer) {
	if c.Start < 0 || c.Start >= len(b.Lines) {
		return
	}
	end := c.Start + len(c.NewLines)
	if end > len(b.Lines) {
		end = len(b.Lines)
	}
	b.Splice(c.Start, end-c.Start, c.OldLines...)
	b.Dirty = true
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i, ch := range s {
		if ch == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	lines = append(lines, s[start:])
	return lines
}
