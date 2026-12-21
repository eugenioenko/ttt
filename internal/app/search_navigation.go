package app

import (
	"os"
	"strings"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/ui"
)

func (a *App) DiffSearchSources() []ui.DiffSearchSource {
	seen := map[string]bool{}
	var sources []ui.DiffSearchSource
	for _, group := range append([]*ui.EditorGroupWidget{a.EditorGroup}, a.editorGroups()...) {
		for _, source := range group.DiffTabSources() {
			if !seen[source.TabName] {
				seen[source.TabName] = true
				sources = append(sources, source)
			}
		}
	}
	for _, g := range a.Changes.Groups() {
		if !g.IsPR {
			continue
		}
		for path, diffText := range g.PRDiffs {
			tabName := path + " (diff)"
			if seen[tabName] {
				continue
			}
			sources = append(sources, ui.DiffSearchSource{TabName: tabName, IconPath: path, Lines: ui.DiffCombinedLines(diff.Parse(diffText))})
		}
	}
	return sources
}

// diffSearchPaneTarget translates a search match column in a combined diff
// line (left text, one separator space, right text) into the projection
// side and pane-relative rune column the cursor must land on. Unchanged
// rows have identical sides and keep the direct column.
func diffSearchPaneTarget(left, right string, col int) (sideRight bool, paneCol int, changed bool) {
	if left == right {
		return false, max(col, 0), false
	}
	if leftRunes := len([]rune(left)); col <= leftRunes {
		return false, max(col, 0), true
	} else {
		return true, max(col-leftRunes-1, 0), true
	}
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

func isDiffTabPath(path string) bool {
	return strings.HasSuffix(path, " (diff)") || strings.HasSuffix(path, " (staged)")
}

// isRegularFile reports whether path names a file on disk.
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// hasFileTab reports whether any editor group has an editable tab for path.
func (a *App) hasFileTab(path string) bool {
	for _, group := range a.editorGroups() {
		if group.HasFileTab(path) {
			return true
		}
	}
	return false
}

func (a *App) NavigateToSearchMatch(path string, line, col int) {
	// Take the diff path only when a diff source exists for this name.
	// Anything else, such as a real file named like a diff tab, opens as a
	// file inside the navigation jump below.
	if isDiffTabPath(path) {
		if (a.hasDiffTab(path) || a.hasPRDiff(path)) && a.navigateToDiffSearchMatch(path, line, col) {
			return
		}
		if !isRegularFile(path) && !a.hasFileTab(path) {
			return
		}
	}
	defer a.beginEditorJump()()
	if err := a.EditorGroup.OpenFile(path); err != nil {
		return
	}
	a.EditorGroup.SearchPane().Selection.Clear()
	a.EditorGroup.GoToLine(line)
	if a.EditorGroup.IsEditorActive() {
		text := a.EditorGroup.Editor.Buf.Lines[a.EditorGroup.Editor.Cursor.Line]
		runeCol := utf8.RuneCountInString(text[:min(col, len(text))])
		a.EditorGroup.GoToLineCol(line, runeCol+1)
	}
	if a.Search.Input.Text() != "" {
		matches, _ := ui.FindInLines(a.EditorGroup.Editor.Buf.Lines, a.Search.Input.Text(), a.Search.Options)
		a.EditorGroup.SetSearch(a.Search.Input.Text(), a.Search.Options, matches)
	}
	a.Root.SetFocus(a.EditorGroup)
}

// navigateToDiffSearchMatch lands a search result on a diff tab. It reports
// false when no diff tab or PR diff matches the path.
func (a *App) navigateToDiffSearchMatch(path string, line, col int) bool {
	activated := a.switchToDiffTab(path)
	if !activated {
		filePath := strings.TrimSuffix(path, " (diff)")
		for _, g := range a.Changes.Groups() {
			if !g.IsPR {
				continue
			}
			if diffText, ok := g.PRDiffs[filePath]; ok {
				a.EditorGroup.OpenDiff(filePath, diff.Parse(diffText), nil, nil, false)
				activated = a.EditorGroup.ActiveDiffWidget() != nil
				break
			}
		}
	}
	if !activated {
		return false
	}
	// SwitchToTabByPath also matches an ordinary file tab, so a real file
	// named like a diff tab can activate here without a diff widget. Leave
	// that case to the caller, which positions the editor cursor.
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		return false
	}
	if dv.Loading {
		a.Root.SetFocus(a.EditorGroup)
		return true
	}
	row := line - 1
	sideRight, paneCol, changed := false, col, false
	if lefts, rights := dv.LeftLines(), dv.RightLines(); row >= 0 && row < len(lefts) && row < len(rights) {
		sideRight, paneCol, changed = diffSearchPaneTarget(lefts[row], rights[row], col)
	}
	if changed {
		dv.ScrollToLineOnSide(row, sideRight)
	} else {
		dv.ScrollToLine(row)
	}
	placeDiffCursorCol(dv, paneCol)
	dv.ApplySearchHighlight(a.Search.Input.Text(), a.Search.Options)
	a.Root.SetFocus(a.EditorGroup)
	return true
}

// hasDiffTab reports whether any editor group has a diff tab for path.
func (a *App) hasDiffTab(path string) bool {
	for _, group := range a.editorGroups() {
		if group.DiffWidgetByTab(path) != nil {
			return true
		}
	}
	return false
}

// hasPRDiff reports whether a pull request group has a diff for path.
func (a *App) hasPRDiff(path string) bool {
	filePath := strings.TrimSuffix(path, " (diff)")
	for _, g := range a.Changes.Groups() {
		if _, ok := g.PRDiffs[filePath]; ok && g.IsPR {
			return true
		}
	}
	return false
}

func (a *App) switchToDiffTab(path string) bool {
	if a.EditorGroup.SwitchToTabByPath(path) {
		return true
	}
	for _, group := range a.editorGroups() {
		if group.DiffWidgetByTab(path) != nil {
			a.activateEditorGroup(group)
			return group.SwitchToTabByPath(path)
		}
	}
	return false
}
