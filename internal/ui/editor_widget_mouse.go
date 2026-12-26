package ui

import (
	"time"

	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func (e *EditorPaneWidget) OwnsPointerCapture() bool {
	return e.mouseDown || e.conflictPress || e.notePress || e.scrollbar.IsDragging() || e.hscrollbar.IsDragging()
}

func (e *EditorPaneWidget) CancelPointerCapture() bool {
	if !e.OwnsPointerCapture() {
		return false
	}
	e.mouseDown, e.conflictPress, e.notePress = false, false, false
	e.scrollbar.dragging, e.hscrollbar.dragging = false, false
	e.cancelDragAutoScroll()
	return true
}

func (e *EditorPaneWidget) recordMouseJump(fromLine, fromCol int) {
	if e.OnCursorJump != nil && (e.Cursor.Line-fromLine >= 10 || fromLine-e.Cursor.Line >= 10) {
		e.OnCursorJump(fromLine, fromCol)
	}
}

func (e *EditorPaneWidget) PlaceContextMenuCursor(line, col int) {
	if e.isMultiActive() {
		for _, c := range e.Multi.Cursors {
			if c.Sel.Contains(line, col, c.Line, c.Col) {
				return
			}
		}
	} else if e.Selection != nil && e.Selection.Contains(line, col, e.Cursor.Line, e.Cursor.Col) {
		return
	}

	defer e.recordMouseJump(e.Cursor.Line, e.Cursor.Col)
	e.collapseMulti()
	if e.Selection != nil {
		e.Selection.Clear()
	}
	e.ResetCursorGoal()
	if e.Undo != nil {
		e.Undo.BreakGroup()
	}
	e.Cursor.Line, e.Cursor.Col = line, col
}

func (e *EditorPaneWidget) handleMouse(mev *tcell.EventMouse) EventResult {
	e.observeLinkInput(mev)
	btn := mev.Buttons()

	if e.notePress {
		if btn == tcell.ButtonNone {
			e.notePress = false
			return EventConsumed
		}
		return EventCaptured
	}
	if e.handleLinkMouse(mev) {
		return EventConsumed
	}

	if e.conflictPress {
		if btn == tcell.ButtonNone {
			e.conflictPress = false
		} else {
			return EventConsumed
		}
	}

	if !e.mouseDown {
		if result, handled := e.handleScrollbarMouse(mev); handled {
			return result
		}
	}

	sideways := widgets.HorizontalWheelMod(mev.Modifiers())
	if btn&tcell.WheelUp != 0 {
		if sideways {
			e.Viewport.LeftCol -= 4
			e.clampLeftCol()
		} else {
			e.scrollUp(e.MouseScrollLines)
		}
		return EventConsumed
	}
	if btn&tcell.WheelDown != 0 {
		if sideways {
			e.Viewport.LeftCol += 4
			e.clampLeftCol()
		} else {
			e.scrollDown(e.MouseScrollLines)
		}
		return EventConsumed
	}
	if btn&tcell.WheelLeft != 0 {
		e.Viewport.LeftCol -= 4
		e.clampLeftCol()
		return EventConsumed
	}
	if btn&tcell.WheelRight != 0 {
		e.Viewport.LeftCol += 4
		e.clampLeftCol()
		return EventConsumed
	}

	r := e.GetRect()
	mx, my := mev.Position()
	gutterW := e.GutterWidth()
	inGutter := gutterW > 0 && mx >= r.X && mx < r.X+gutterW

	bookmarkSide, bookmarkAction := false, false
	if inGutter {
		row := e.rowAt(my - r.Y)
		bookmarkSide = mx-r.X < row.bookmarkWidth
		bookmarkAction = bookmarkSide && row.bookmarkAction
	}

	if btn == tcell.ButtonNone && !e.mouseDown {
		prevHover := e.gutterHover
		prevLine := e.gutterHoverLine
		prevConflict := e.conflictHover
		e.conflictHover = [2]int{-1, -1}
		if inGutter && !bookmarkSide {
			screenY := my - r.Y
			bufLine := e.screenToBufferLine(screenY)
			e.gutterHover = true
			e.gutterHoverLine = bufLine
		} else {
			e.gutterHover = false
			if row := e.rowAt(my - r.Y); row.conflict {
				if action := e.conflictActionAt(row, mx-r.X-gutterW); action >= 0 {
					e.conflictHover = [2]int{row.bufLine, action}
				}
			}
		}
		if e.gutterHover != prevHover || e.gutterHoverLine != prevLine || e.conflictHover != prevConflict {
			return EventConsumed
		}
	}

	if btn&tcell.Button1 != 0 {
		if !e.mouseDown {
			if action, ok := e.NoteActionAt(mx, my); ok {
				e.notePress = true
				if e.OnNoteAction != nil {
					e.OnNoteAction(action)
				}
				return EventCaptured
			}
			if row := e.rowAt(my - r.Y); row.conflict {
				if action := e.conflictActionAt(row, mx-r.X-gutterW); action >= 0 {
					if e.resolveConflict(row.bufLine, action) {
						e.conflictPress = true
					}
				}
				return EventConsumed
			}
		}
		e.ResetCursorGoal()
		if e.Undo != nil {
			e.Undo.BreakGroup()
		}
		line, col := e.mouseToPos(r, mx, my)

		isAlt := mev.Modifiers()&tcell.ModAlt != 0
		if isAlt && !e.mouseDown {
			e.ensureMulti()
			e.syncToMulti()
			e.Multi.Toggle(line, col)
			if !e.Multi.IsMulti() {
				e.syncFromMulti()
				e.Multi = nil
			} else {
				e.syncFromMulti()
			}
			e.scrollViewport()
			return EventCaptured
		}

		if !e.mouseDown {
			defer e.recordMouseJump(e.Cursor.Line, e.Cursor.Col)
			e.mouseDown = true
			e.mouseDownX = mx
			e.mouseDownY = my

			if e.isMultiActive() {
				e.collapseMulti()
			}

			now := time.Now().UnixMilli()
			if now-e.lastClickTime < DoubleClickMs && line == e.lastClickLine && col == e.lastClickCol {
				e.clickCount++
			} else {
				e.clickCount = 1
			}
			e.lastClickTime = now
			e.lastClickLine = line
			e.lastClickCol = col

			switch e.clickCount {
			case 2:
				e.selectWord(line, col)
			case 3:
				e.selectLine(line)
				e.clickCount = 0
			default:
				if e.Selection != nil {
					e.Selection.Clear()
					e.Selection.Start(line, col)
				}
				e.Cursor.Line = line
				e.Cursor.Col = col
			}
		} else {
			e.extendDragSelection(mx, my)
			return EventCaptured
		}
		if !bookmarkAction {
			e.scrollViewport()
		}
		return EventCaptured
	}
	if btn == tcell.ButtonNone && e.mouseDown {
		e.mouseDown = false
		e.cancelDragAutoScroll()
		if mx == e.mouseDownX && my == e.mouseDownY && inGutter && bookmarkSide && e.OnGutterClick != nil {
			if line, ok := e.gutterLineAt(my - r.Y); ok && e.OnGutterClick(line) {
				if e.Selection != nil {
					e.Selection.Clear()
				}
				return EventConsumed
			}
		}
		if mx == e.mouseDownX && my == e.mouseDownY && inGutter && !bookmarkSide {
			row := e.rowAt(my - r.Y)
			bufLine := row.bufLine
			if !row.isPhantom() && e.Folds != nil && e.Folds.FoldAt(bufLine) != nil {
				e.Folds.Resolve()
				e.Folds.Toggle(bufLine)
				return EventConsumed
			}
		}
		if e.Selection != nil && e.Selection.Active {
			if e.Selection.Anchor.Line == e.Cursor.Line && e.Selection.Anchor.Col == e.Cursor.Col {
				e.Selection.Clear()
			}
		}
	}
	return EventIgnored
}

func (e *EditorPaneWidget) handleScrollbarMouse(mev *tcell.EventMouse) (EventResult, bool) {
	if newTop, consumed := e.scrollbar.HandleEvent(mev); consumed {
		e.setTopRow(e.layout(), newTop)
		if e.scrollbar.IsDragging() {
			return EventCaptured, true
		}
		return EventConsumed, true
	}
	if e.scrollbar.IsDragging() {
		return EventCaptured, true
	}
	if newLeft, consumed := e.hscrollbar.HandleEvent(mev); consumed {
		e.Viewport.LeftCol = newLeft
		e.clampLeftCol()
		if e.hscrollbar.IsDragging() {
			return EventCaptured, true
		}
		return EventConsumed, true
	}
	if e.hscrollbar.IsDragging() {
		return EventCaptured, true
	}
	return EventIgnored, false
}

func (e *EditorPaneWidget) gutterLineAt(screenY int) (int, bool) {
	row := e.rowAt(screenY)
	return row.bufLine, !row.isPhantom() && row.startCol == 0 && row.bufLine >= 0 && row.bufLine < len(e.Buf.Lines)
}

// NoteActionAt returns the action of a clickable note under a screen point.
func (e *EditorPaneWidget) NoteActionAt(mx, my int) (string, bool) {
	r := e.GetRect()
	if !r.Contains(mx, my) {
		return "", false
	}
	lx, ly := mx-r.X, my-r.Y
	for _, hit := range e.noteHits {
		if hit.y == ly && lx >= hit.x1 && lx < hit.x2 {
			return hit.action, true
		}
	}
	return "", false
}

// PreviewAt reports the inline preview under a screen point, the column the
// preview is anchored to, and the offset inside the preview's text at that
// column: a preview has no buffer column of its own.
func (e *EditorPaneWidget) PreviewAt(mx, my int) (line, col, offset int, ok bool) {
	r := e.GetRect()
	gutterW := e.GutterWidth()
	// The text viewport ends before the vertical scrollbar column, so a point
	// on the scrollbar is never a preview hit.
	if mx < r.X+gutterW || mx >= r.X+gutterW+e.Viewport.Width || my < r.Y || my >= r.Y+e.Viewport.Height {
		return 0, 0, 0, false
	}
	row := e.rowAt(my - r.Y)
	if row.isPhantom() || row.bufLine < 0 || row.bufLine >= len(e.Buf.Lines) {
		return 0, 0, 0, false
	}
	ghosts := e.ghostTextsAt(row, e.Viewport.Width)
	if len(ghosts) == 0 {
		return 0, 0, 0, false
	}
	tabW := e.resolveTabSize()
	line = row.bufLine
	leftCol := 0
	if !e.WordWrap {
		leftCol = e.Viewport.LeftCol
	}
	segment := e.Buf.Lines[line][runeByteOffset(e.Buf.Lines[line], row.startCol):]
	x := mx - r.X - gutterW
	shift := 0
	for _, ghost := range ghosts {
		start, end := ghost.screenRange(segment, row.startCol, tabW, leftCol)
		start, end = start+shift, end+shift
		if x < start {
			break
		}
		if x < end {
			return line, ghost.col, x - start, true
		}
		shift += end - start
	}
	return 0, 0, 0, false
}

func (e *EditorPaneWidget) TextPosAt(mx, my int) (line, col int, ok bool) {
	r := e.GetRect()
	if mx < r.X+e.GutterWidth() || mx >= r.X+r.W || my < r.Y || my >= r.Y+r.H {
		return 0, 0, false
	}
	row := e.rowAt(my - r.Y)
	if row.isPhantom() || row.bufLine < 0 || row.bufLine >= len(e.Buf.Lines) {
		return 0, 0, false
	}
	x, ghostCol, onGhost := e.textXAt(row, mx-r.X-e.GutterWidth())
	if onGhost {
		return row.bufLine, ghostCol, false
	}
	line, col = e.mouseToPos(r, mx, my)
	if e.WordWrap {
		runes := []rune(e.Buf.Lines[line])
		if x >= e.Viewport.Width || col >= len(runes) {
			return line, col, false
		}
		segment := string(runes[row.startCol : col+1])
		return line, col, x < bufColToVisualCol(segment, col+1-row.startCol, e.resolveTabSize())
	}
	return line, col, col < len([]rune(e.Buf.Lines[line]))
}

func (e *EditorPaneWidget) mouseToPos(r Rect, mx, my int) (line, col int) {
	if len(e.Buf.Lines) == 0 {
		return 0, 0
	}
	gutterW := e.GutterWidth()
	row := e.rowAt(my - r.Y)
	line = row.bufLine
	if line < 0 {
		line = 0
	}
	if line >= len(e.Buf.Lines) {
		line = len(e.Buf.Lines) - 1
	}
	tabW := e.resolveTabSize()
	x, ghostCol, onGhost := e.textXAt(row, mx-r.X-gutterW)
	if onGhost {
		return line, ghostCol
	}
	if e.WordWrap {
		segVisCol := x
		if segVisCol < 0 {
			segVisCol = 0
		}
		if !row.isPhantom() && row.bufLine == line {
			return line, e.layout().colAtX(row, segVisCol)
		}
		col = visualColToBufCol(e.Buf.Lines[line], segVisCol, tabW)
	} else {
		visCol := x + e.rowLeftCol(line)
		if visCol < 0 {
			visCol = 0
		}
		col = visualColToBufCol(e.Buf.Lines[line], visCol, tabW)
	}
	lineLen := len([]rune(e.Buf.Lines[line]))
	if col > lineLen {
		col = lineLen
	}
	return
}

// textXAt maps a screen column inside the text area to the column the buffer
// text at that position starts at. A point on an inline preview reports the
// column the preview is anchored to, since the preview has no buffer column.
func (e *EditorPaneWidget) textXAt(row editorRow, x int) (int, int, bool) {
	ghosts := e.ghostTextsAt(row, e.Viewport.Width)
	if len(ghosts) == 0 {
		return x, 0, false
	}
	tabW := e.resolveTabSize()
	line := e.Buf.Lines[row.bufLine]
	leftCol := 0
	if !e.WordWrap {
		leftCol = e.Viewport.LeftCol
	}
	segment := line[runeByteOffset(line, row.startCol):]
	shift := 0
	for _, ghost := range ghosts {
		start, end := ghost.screenRange(segment, row.startCol, tabW, leftCol)
		start, end = start+shift, end+shift
		if x < start {
			return x - shift, ghost.col, false
		}
		if x < end {
			return start - shift, ghost.col, true
		}
		shift += end - start
	}
	return x - shift, 0, false
}
