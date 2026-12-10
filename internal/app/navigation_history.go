package app

import (
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/ui"
)

// navPosition is one position in the Back/Forward navigation history. An
// editor position is a file plus a 0-based buffer line and rune column. A
// diff position (Diff set) names the diff tab ("<file> (diff)") and the
// diff row of the search result inside it.
type navPosition struct {
	Path string
	Line int
	Col  int
	Diff bool
}

const maxNavHistory = 512

func (a *App) currentNavPosition() (navPosition, bool) {
	if a.EditorGroup == nil {
		return navPosition{}, false
	}
	if dv := a.EditorGroup.ActiveDiffWidget(); dv != nil {
		if dv.Loading {
			return navPosition{}, false
		}
		path := a.EditorGroup.ActiveFilePath()
		if path == "" {
			return navPosition{}, false
		}
		return navPosition{Path: path, Line: dv.CursorRow(), Col: diffCursorCol(dv), Diff: true}, true
	}
	if !a.EditorGroup.IsEditorActive() {
		return navPosition{}, false
	}
	path := a.EditorGroup.ActiveFilePath()
	if path == "" {
		return navPosition{}, false
	}
	line, col := a.EditorGroup.ActiveCursor()
	return navPosition{Path: path, Line: line, Col: col}, true
}

func diffCursorCol(dv *ui.DiffEditorWidget) int {
	pane := dv.KeyPane()
	if pane == nil || pane.Cursor == nil {
		return 0
	}
	return pane.Cursor.Col
}

func placeDiffCursorCol(dv *ui.DiffEditorWidget, col int) {
	pane := dv.KeyPane()
	if pane == nil || pane.Cursor == nil || pane.Buf == nil {
		return
	}
	if pane.Cursor.Line < 0 || pane.Cursor.Line >= len(pane.Buf.Lines) {
		return
	}
	pane.Cursor.Col = min(max(col, 0), len([]rune(pane.Buf.Lines[pane.Cursor.Line])))
}

func (a *App) normalizeNavIndex() {
	if a.navIndex >= len(a.navHistory) {
		a.navIndex = len(a.navHistory) - 1
	}
	if a.navIndex < -1 {
		a.navIndex = -1
	}
}

// recordNavigationJump records a completed jump from before to the current
// position. A jump that does not change the position adds no entry and does
// not truncate the forward continuation; callers invoke it only after a
// successful move, so cancellations and failed jumps never record.
func (a *App) recordNavigationJump(before navPosition, beforeOK bool) {
	after, ok := a.currentNavPosition()
	if !ok {
		return
	}
	a.recordNavTransition(before, beforeOK, after)
}

// recordDiffNavigationJump records a completed jump into a diff tab (a
// search-result selection) from the restorable position before, which may
// be an editor position or the actual diff position occupied immediately
// before the jump.
func (a *App) recordDiffNavigationJump(before navPosition, beforeOK bool, tabName string, line, col int) {
	if !beforeOK {
		return
	}
	a.recordNavTransition(before, true, navPosition{Path: tabName, Line: line, Col: col, Diff: true})
}

func (a *App) recordNavTransition(before navPosition, beforeOK bool, after navPosition) {
	if beforeOK && before == after {
		return
	}
	a.normalizeNavIndex()
	a.navHistory = a.navHistory[:a.navIndex+1]
	if beforeOK && (a.navIndex < 0 || a.navHistory[a.navIndex] != before) {
		a.navHistory = append(a.navHistory, before)
		a.navIndex++
	}
	a.navHistory = append(a.navHistory, after)
	a.navIndex++
	if len(a.navHistory) > maxNavHistory {
		drop := len(a.navHistory) - maxNavHistory
		a.navHistory = append([]navPosition(nil), a.navHistory[drop:]...)
		a.navIndex -= drop
	}
}

// NavigateBack moves to the previous recorded position. In an empty backward
// direction the position does not change.
func (a *App) NavigateBack() { a.navStep(-1) }

// NavigateForward moves to the next recorded position. In an empty forward
// direction the position does not change.
func (a *App) NavigateForward() { a.navStep(1) }

func (a *App) navStep(dir int) {
	if a.EditorGroup == nil {
		return
	}
	a.normalizeNavIndex()
	targetIdx := a.navIndex + dir
	if targetIdx < 0 || targetIdx >= len(a.navHistory) {
		return
	}
	target := a.navHistory[targetIdx]
	if target.Diff {
		if !a.switchToDiffTab(target.Path) {
			a.StatusWarn(i18n.Text("editor.navDiffTabClosed"))
			return
		}
		if dv := a.EditorGroup.ActiveDiffWidget(); dv != nil {
			dv.ScrollToLine(target.Line)
			placeDiffCursorCol(dv, target.Col)
		}
		a.navIndex = targetIdx
		a.Root.SetFocus(a.EditorGroup)
		return
	}
	if err := a.EditorGroup.OpenFile(target.Path); err != nil {
		a.StatusWarn(err.Error())
		return
	}
	a.EditorGroup.GoToLineCol(target.Line+1, target.Col+1)
	a.navIndex = targetIdx
	a.Root.SetFocus(a.EditorGroup)
}

// goToLine jumps to a 1-based line in the current file, recorded in the
// navigation history when the position changes.
func (a *App) goToLine(line int) {
	before, ok := a.currentNavPosition()
	a.EditorGroup.GoToLine(line)
	a.recordNavigationJump(before, ok)
}
