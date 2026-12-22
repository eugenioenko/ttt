package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/core/cursor"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

const navigationLimit = 500

type editorLocation struct {
	path      string
	groupID   int
	line, col int
}

type navigationHistory struct {
	// The current slot follows the live cursor. Temporary views leave it
	// in place so returning to the editor preserves both directions.
	entries  []editorLocation
	index    int
	revision uint64
}

func (h *navigationHistory) record(from, to editorLocation) {
	if from == to {
		return
	}
	h.revision++
	if len(h.entries) == 0 {
		if from.path == "" {
			return
		}
		h.entries = append(h.entries, from)
	} else if from.path != "" {
		h.entries[h.index] = from
	}
	if to.path == "" || to == h.entries[h.index] {
		return
	}
	if h.index > 0 && h.entries[h.index-1] == h.entries[h.index] {
		h.index--
	}
	h.entries = append(h.entries[:h.index+1], to)
	if h.index == navigationLimit {
		h.entries = slices.Delete(h.entries, 0, 1)
	} else {
		h.index++
	}
}

func (h *navigationHistory) step(direction int, current editorLocation, restore func(editorLocation) bool) {
	if len(h.entries) == 0 {
		return
	}
	i := h.index + direction
	if current.path != "" {
		h.entries[h.index] = current
	} else if direction < 0 {
		i = h.index
	}
	for ; i >= 0 && i < len(h.entries); i += direction {
		target := h.entries[i]
		if target != current && restore(target) {
			h.revision++
			h.index = i
			return
		}
	}
}

type navigationView struct {
	path    string
	groupID int
	// Tab changes arrive after the pane has rebound to a different cursor.
	cursor *cursor.Cursor
}

func (v navigationView) location() editorLocation {
	if v.cursor == nil {
		return editorLocation{}
	}
	return editorLocation{v.path, v.groupID, v.cursor.Line, v.cursor.Col}
}

func (a *App) navigationView() navigationView {
	g := a.EditorGroup
	if g == nil || !g.IsActiveEditableFile(g.ActiveFilePath()) || g.IsInlineDiffActive() || g.MergeEditor() != nil {
		return navigationView{}
	}
	return navigationView{g.ActiveFilePath(), g.GroupID, g.Editor.Cursor}
}

func (a *App) resetNavigationHistory() {
	a.history = navigationHistory{}
	a.activeView = a.navigationView()
}

func (a *App) trackEditorChange() {
	from := a.activeView.location()
	a.activeView = a.navigationView()
	if !a.navigating {
		a.history.record(from, a.activeView.location())
	}
}

// Opening a file and placing the cursor can trigger several tab and cursor
// callbacks. Only the endpoints of the whole jump belong in history.
func (a *App) beginEditorJump() func() {
	from := a.navigationView().location()
	previous := a.navigating
	a.navigating = true
	return func() {
		a.navigating = previous
		if !previous {
			a.activeView = a.navigationView()
			a.history.record(from, a.activeView.location())
		}
	}
}

func (a *App) recordCursorJump(g *ui.EditorGroupWidget, line, col int) {
	if a.navigating || a.EditorGroup != g {
		return
	}
	to := a.navigationView().location()
	if to.path != "" {
		from := to
		from.line, from.col = line, col
		a.history.record(from, to)
	}
}

func (a *App) renameHistoryPath(oldPath, newPath string) {
	a.activeView = a.navigationView()
	if oldPath == "" || oldPath == newPath {
		return
	}
	prefix := oldPath + string(filepath.Separator)
	for i, entry := range a.history.entries {
		if entry.path == oldPath {
			a.history.entries[i].path = newPath
		} else if tail, ok := strings.CutPrefix(entry.path, prefix); ok {
			a.history.entries[i].path = filepath.Join(newPath, tail)
		}
	}
}

func (a *App) NavigateBack()    { a.navigateHistory(-1) }
func (a *App) NavigateForward() { a.navigateHistory(1) }

func (a *App) navigateHistory(direction int) {
	if a.navigating || a.EditorGroup == nil {
		return
	}
	a.completion.flushAccepted()
	a.navigating = true
	defer func() { a.navigating = false }()
	a.history.step(direction, a.navigationView().location(), a.restoreLocation)
}

func (a *App) restoreLocation(target editorLocation) bool {
	group := a.EditorGroup
	for _, g := range a.editorGroups() {
		if g.GroupID == target.groupID {
			group = g
			break
		}
		if g.BufferForPath(target.path) != nil {
			group = g
		}
	}
	if group == a.EditorGroup && group.IsActiveEditableFile(target.path) {
		line, col := group.ActiveBuffer().ClampPosition(target.line, target.col)
		if curLine, curCol := group.ActiveCursor(); curLine == line && curCol == col {
			return false
		}
	}
	if group.IsInlineDiffPath(target.path) || (a.editorBufferForPath(target.path) == nil && !ui.CanReopenTextFile(target.path)) {
		return false
	}
	if err := group.OpenFileForNavigation(target.path); err != nil || group.ActiveBuffer() == nil {
		return false
	}
	a.activateEditorGroup(group)
	group.CollapseMultiCursor()
	group.Editor.Selection.Clear()
	group.GoToLineCol(target.line+1, target.col+1)
	a.Root.SetFocus(group)
	return true
}
