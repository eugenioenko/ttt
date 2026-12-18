package app

import (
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

func (a *App) NavigateToSearchMatch(path string, line, col int) {
	if strings.HasSuffix(path, " (diff)") {
		before, beforeOK := a.currentNavPosition()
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
			return
		}
		if dv := a.EditorGroup.ActiveDiffWidget(); dv != nil {
			if dv.Loading {
				// Coordinates are not readable yet; activating the tab is
				// all this selection can honestly do — recording the
				// zero values would fabricate a destination.
				a.Root.SetFocus(a.EditorGroup)
				return
			}
			row := line - 1
			landed := false
			// The stored row indexes the unexpanded search projection.
			// Resolve it to its source line first so a gap expanded
			// since the search cannot shift the landing row.
			lefts, rights, leftNums, rightNums := dv.CompactSearchLines()
			if row >= 0 && row < len(lefts) {
				sideRight, paneCol, _ := diffSearchPaneTarget(lefts[row], rights[row], col)
				num := leftNums[row]
				if sideRight {
					num = rightNums[row]
				}
				if num > 0 {
					if _, ok := dv.ScrollToSourceLine(num, sideRight); ok {
						placeDiffCursorCol(dv, paneCol)
						landed = true
					}
				}
			}
			if !landed {
				sideRight, paneCol, changed := false, col, false
				if curLefts, curRights := dv.LeftLines(), dv.RightLines(); row >= 0 && row < len(curLefts) && row < len(curRights) {
					sideRight, paneCol, changed = diffSearchPaneTarget(curLefts[row], curRights[row], col)
				}
				if changed {
					dv.ScrollToLineOnSide(row, sideRight)
				} else {
					dv.ScrollToLine(row)
				}
				placeDiffCursorCol(dv, paneCol)
			}
			dv.ApplySearchHighlight(a.Search.Input.Text(), a.Search.Options)
			landedRow, landedRight := dv.CursorRowSide()
			landedSrcLine, _ := dv.CursorSourceLine()
			a.recordDiffNavigationJump(before, beforeOK, path, landedRow, landedRight, landedSrcLine, diffCursorCol(dv))
		}
		a.Root.SetFocus(a.EditorGroup)
		return
	}
	before, beforeOK := a.currentNavPosition()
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
	a.recordNavigationJump(before, beforeOK)
	a.Root.SetFocus(a.EditorGroup)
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
