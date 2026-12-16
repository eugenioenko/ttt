package app

import (
	"os"
	"path/filepath"

	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/ui"
)

// navPosition is one position in the Back/Forward navigation history. An
// editor position is a file plus a 0-based buffer line and rune column. A
// diff position (Diff set) names the diff tab ("<file> (diff)"), the diff
// row inside it, and the projection side the cursor was on (Right set for
// the added side), because a changed row alone does not identify which
// side's line the cursor occupied. SrcLine is the 1-based file line on
// that side; the diff row changes meaning when the context mode rebuilds
// the projection, so restoration resolves SrcLine when it is known.
type navPosition struct {
	Path    string
	Line    int
	Col     int
	Diff    bool
	Right   bool
	SrcLine int
	// Group is the editor group (split view) the position was recorded
	// in, so Back restores the coordinates in that view when it still
	// exists instead of whichever split happens to be active.
	Group *ui.EditorGroupWidget
}

const maxNavHistory = 512

// pendingNavStep is a Back/Forward step deferred while its diff tab
// fetches file contents. It is owned as one unit so a content result
// for a different diff cannot consume or cancel it. navIndex stays at
// the source while the step is pending, so targetIdx records the
// deferred destination index an opposite step must compute from.
type pendingNavStep struct {
	dir       int
	widget    *ui.DiffEditorWidget
	targetIdx int
}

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
		row, right := dv.CursorRowSide()
		srcLine, _ := dv.CursorSourceLine()
		return navPosition{Path: path, Line: row, Col: diffCursorCol(dv), Diff: true, Right: right, SrcLine: srcLine, Group: a.EditorGroup}, true
	}
	if !a.EditorGroup.IsEditorActive() {
		return navPosition{}, false
	}
	path := a.EditorGroup.ActiveFilePath()
	if path == "" {
		return navPosition{}, false
	}
	line, col := a.EditorGroup.ActiveCursor()
	return navPosition{Path: path, Line: line, Col: col, Group: a.EditorGroup}, true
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
	// Setting the column alone leaves a wide line's match off-screen when
	// wrapping is off; reveal it horizontally too.
	pane.EnsureCursorVisible()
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
func (a *App) recordDiffNavigationJump(before navPosition, beforeOK bool, tabName string, line int, right bool, srcLine int, col int) {
	a.recordNavTransition(before, beforeOK, navPosition{Path: tabName, Line: line, Col: col, Diff: true, Right: right, SrcLine: srcLine, Group: a.EditorGroup})
}

// renameNavHistoryPath rewrites recorded editor positions from one path to
// another. Save As changes a tab's path without changing the document, so
// history entries recorded under the old path (for example an untitled
// placeholder) must follow it; otherwise Back would reopen the stale path
// as a new empty buffer. Diff positions name their tab, not the document,
// and are left alone.
func (a *App) renameNavHistoryPath(oldPath, newPath string) {
	if oldPath == "" || newPath == "" || oldPath == newPath {
		return
	}
	for i := range a.navHistory {
		if !a.navHistory[i].Diff && a.navHistory[i].Path == oldPath {
			a.navHistory[i].Path = newPath
		}
	}
}

func (a *App) recordNavTransition(before navPosition, beforeOK bool, after navPosition) {
	// A completed jump supersedes any nav step deferred on a diff fetch.
	a.pendingNav = nil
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

// navTabOpen reports whether any editor group already has a tab for path
// (including untitled buffers with no file on disk). Switching to it is
// the restoration path for such entries, so the caller activates groups
// itself afterwards via OpenFile.
func (a *App) navTabOpen(path string) bool {
	for _, g := range a.editorGroups() {
		for i := 0; i < g.TabCount(); i++ {
			if tabPath, _ := g.TabInfo(i); tabPath == path {
				return true
			}
		}
	}
	return false
}

func (a *App) navStep(dir int) {
	if a.EditorGroup == nil {
		return
	}
	// A fresh step supersedes one deferred on a pending diff fetch; the
	// retry path in applyDiffContent clears this again before calling in.
	if a.pendingNav != nil {
		pending := a.pendingNav
		a.pendingNav = nil
		if a.EditorGroup.ActiveDiffWidget() == pending.widget &&
			dir == -pending.dir && pending.targetIdx >= 0 && pending.targetIdx < len(a.navHistory) {
			// The deferred destination tab is already active although
			// navIndex still points at its source, so an opposite step
			// must be computed from the pending target to land back on
			// the source instead of falling off the history end.
			a.navIndex = pending.targetIdx
		}
	}
	skippedWarning := ""
	drop := func(idx int) {
		a.navHistory = append(a.navHistory[:idx], a.navHistory[idx+1:]...)
		if idx < a.navIndex {
			a.navIndex--
		}
	}
	for {
		a.normalizeNavIndex()
		targetIdx := a.navIndex + dir
		if targetIdx < 0 || targetIdx >= len(a.navHistory) {
			if skippedWarning != "" {
				a.StatusWarn(skippedWarning)
			}
			return
		}
		target := a.navHistory[targetIdx]
		if target.Diff {
			// Prefer the recorded split when it still holds this diff
			// tab; the generic search would pick the first split that
			// has it, which can be the wrong copy.
			switched := false
			if target.Group != nil {
				for _, g := range a.editorGroups() {
					if g != target.Group || g.DiffWidgetByTab(target.Path) == nil {
						continue
					}
					a.activateEditorGroup(g)
					for i := 0; i < g.TabCount(); i++ {
						if tabPath, _ := g.TabInfo(i); tabPath == target.Path {
							g.SwitchTab(i)
							switched = true
							break
						}
					}
					break
				}
			}
			if !switched {
				switched = a.switchToDiffTab(target.Path)
			}
			if !switched {
				// A closed diff tab is unreachable, and leaving the index
				// on it would retry it on every later step. Drop the
				// entry and keep travelling in the same direction.
				drop(targetIdx)
				skippedWarning = i18n.Text("editor.navDiffTabClosed")
				continue
			}
			if dv := a.EditorGroup.ActiveDiffWidget(); dv != nil {
				restored := false
				if target.SrcLine > 0 {
					_, restored = dv.ScrollToSourceLine(target.SrcLine, target.Right)
				}
				if !restored && dv.Loading {
					// Restoring the source line started (or found) a context
					// fetch. Defer the step, bound to this widget, instead of
					// committing the fallback row: its content result retries
					// it once loaded.
					a.pendingNav = &pendingNavStep{dir: dir, widget: dv, targetIdx: targetIdx}
					a.Root.SetFocus(a.EditorGroup)
					return
				}
				if !restored {
					dv.ScrollToLineOnSide(target.Line, target.Right)
				}
				placeDiffCursorCol(dv, target.Col)
			}
			a.navIndex = targetIdx
			a.Root.SetFocus(a.EditorGroup)
			if skippedWarning != "" {
				a.StatusWarn(skippedWarning)
			}
			return
		}
		if target.Group != nil {
			for _, g := range a.editorGroups() {
				if g == target.Group {
					a.activateEditorGroup(g)
					break
				}
			}
		}
		if filepath.IsAbs(target.Path) && !a.navTabOpen(target.Path) {
			// A closed disk-backed file deleted since recording would
			// reopen as a new empty tab and strand Back there; skip it.
			// Bare untitled names still restore through OpenFile below.
			if _, statErr := os.Stat(target.Path); statErr != nil {
				drop(targetIdx)
				skippedWarning = i18n.Text("editor.navEntryUnavailable")
				continue
			}
		}
		if err := a.EditorGroup.OpenFile(target.Path); err != nil {
			drop(targetIdx)
			skippedWarning = err.Error()
			continue
		}
		if a.EditorGroup.ActiveBuffer() == nil {
			// The path now opens as a content viewer (image, plugin tab),
			// not an editor: no source cursor can be placed, so the entry
			// is unreachable rather than restorable.
			drop(targetIdx)
			skippedWarning = i18n.Text("editor.navEntryUnavailable")
			continue
		}
		a.EditorGroup.GoToLineCol(target.Line+1, target.Col+1)
		a.navIndex = targetIdx
		a.Root.SetFocus(a.EditorGroup)
		if skippedWarning != "" {
			a.StatusWarn(skippedWarning)
		}
		return
	}
}

// goToLine jumps to a 1-based line in the current file, recorded in the
// navigation history when the position changes.
func (a *App) goToLine(line int) {
	before, ok := a.currentNavPosition()
	a.EditorGroup.GoToLine(line)
	a.recordNavigationJump(before, ok)
}
