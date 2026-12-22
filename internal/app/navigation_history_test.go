package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestNavigationHistoryLimitAndBranch(t *testing.T) {
	var h navigationHistory
	at := func(line int) editorLocation { return editorLocation{path: "a", line: line} }
	for i := range navigationLimit + 1 {
		h.record(at(i), at(i+1))
	}
	if h.index != navigationLimit || h.entries[0] != at(1) {
		t.Fatal("expected oldest entry to be evicted")
	}
	restore := func(target editorLocation) bool { return target.line == navigationLimit }
	h.step(-1, at(800), restore)
	h.record(at(navigationLimit), at(navigationLimit))
	if h.entries[h.index+1] != at(800) {
		t.Fatal("no-op jump lost the live forward position")
	}
	h.record(at(navigationLimit-1), at(900))
	if h.index != len(h.entries)-1 || h.index != navigationLimit-1 {
		t.Fatal("branch retained forward entries or duplicated the previous location")
	}
}

func historyTestApp(t *testing.T) (*App, string, string) {
	t.Helper()
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })
	dir := t.TempDir()
	first, second := filepath.Join(dir, "one.txt"), filepath.Join(dir, "two.txt")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte(strings.Repeat("é界hello\n", 40)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := sessionTestApp(t, dir, false, FileTarget{Path: first})
	t.Cleanup(func() {
		a.Repository.Close()
		for _, g := range a.editorGroups() {
			g.OnEmpty = nil
			g.CloseAllTabs()
		}
	})
	a.EditorGroup.PlaceCursor(10, 4)
	return a, first, second
}

func checkLocation(t *testing.T, a *App, path string, line, col int) {
	t.Helper()
	gotLine, gotCol := a.EditorGroup.ActiveCursor()
	if gotPath := a.EditorGroup.ActiveFilePath(); gotPath != path || gotLine != line-1 || gotCol != col-1 {
		t.Fatalf("got %s:%d:%d, want %s:%d:%d", gotPath, gotLine+1, gotCol+1, path, line, col)
	}
}

func TestNavigationHistoryJumps(t *testing.T) {
	for name, jump := range map[string]func(*App, string){
		"explorer": func(a *App, path string) { a.Explorer.OnOpenFile(path) },
		"quick open": func(a *App, path string) {
			a.OpenCommandPalette(true)
			a.Root.TopOverlayWidget().(*ui.SelectDialogWidget).OnOpenFile(path)
		},
		"definition": func(a *App, path string) {
			a.jumpToLocation(lsp.Location{URI: FileURI(path), Range: lsp.Range{Start: lsp.Position{Line: 5, Character: 3}}})
		},
		"references and problems": func(a *App, path string) { a.navigateToLocation(path, 8, 0) },
		"search":                  func(a *App, path string) { a.NavigateToSearchMatch(path, 7, 5) },
	} {
		t.Run(name, func(t *testing.T) {
			a, first, second := historyTestApp(t)
			jump(a, second)
			if a.EditorGroup.ActiveFilePath() != second {
				t.Fatal("jump failed")
			}
			a.EditorGroup.PlaceCursor(23, 3)
			a.NavigateBack()
			checkLocation(t, a, first, 10, 4)
			a.EditorGroup.PlaceCursor(9, 2)
			a.NavigateForward()
			checkLocation(t, a, second, 23, 3)
			a.NavigateBack()
			checkLocation(t, a, first, 9, 2)
			a.EditorGroup.GoToLine(5)
			a.NavigateForward()
			checkLocation(t, a, first, 5, 1)
		})
	}
}

func TestNavigationHistorySameFile(t *testing.T) {
	a, first, _ := historyTestApp(t)
	a.NavigateToSearchMatch(first, 12, 5)
	a.Symbols.OnJump(19, 4)
	a.EditorGroup.NavigateSearchMatch(ui.FindMatch{Line: 21, Col: 3}, 0)
	for _, pos := range [][2]int{{20, 5}, {12, 3}, {10, 4}} {
		a.NavigateBack()
		checkLocation(t, a, first, pos[0], pos[1])
	}
	a.NavigateToSearchMatch(t.TempDir(), 1, 0)
	a.NavigateForward()
	checkLocation(t, a, first, 12, 3)
}

func TestNavigationHistorySplit(t *testing.T) {
	a, first, second := historyTestApp(t)
	left := a.EditorGroup
	a.SplitEditor()
	right := a.EditorGroup
	a.Explorer.OnOpenFile(first)
	right.PlaceCursor(24, 3)
	a.activateEditorGroup(left)
	a.NavigateBack()
	if a.EditorGroup != right {
		t.Fatal("lost original split")
	}
	checkLocation(t, a, first, 24, 3)
	a.Explorer.OnOpenFile(second)
	a.CloseEditorSplit()
	a.NavigateBack()
	if a.EditorGroup != left || len(a.editorGroups()) != 1 {
		t.Fatal("closed split was recreated")
	}
	checkLocation(t, a, second, 1, 1)
	a.NavigateBack()
	checkLocation(t, a, first, 24, 3)
}

func TestNavigationHistoryClosedFiles(t *testing.T) {
	a, first, second := historyTestApp(t)
	a.EditorGroup.CommitActiveTab()
	a.Explorer.OnOpenFile(second)
	a.EditorGroup.PlaceCursor(23, 3)
	a.EditorGroup.CloseTab()
	a.EditorGroup.ShowTrailingNewline = false
	if err := os.WriteFile(second, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	a.NavigateBack()
	checkLocation(t, a, second, 1, 2)
	a.EditorGroup.GoToLineCol(1, 1)
	a.EditorGroup.CloseTab()
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	a.EditorGroup.PlaceCursor(4, 3)
	a.NavigateBack()
	checkLocation(t, a, first, 10, 4)
	if a.EditorGroup.TabCount() != 1 {
		t.Fatal("missing file opened an empty tab")
	}
}

func TestNavigationHistoryWorkspaceAndSaveAs(t *testing.T) {
	a, first, second := historyTestApp(t)
	a.EditorGroup.GoToLine(30)
	saved := filepath.Join(filepath.Dir(first), "saved.txt")
	a.saveFileAs(saved, nil)
	if err := a.addWorkspaceFolders([]string{t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	a.NavigateBack()
	checkLocation(t, a, saved, 10, 4)
	a.CloseWorkspace()
	a.NavigateForward()
	checkLocation(t, a, saved, 10, 4)
	a.Explorer.OnOpenFile(second)
	a.openFolderPath(t.TempDir())
	a.NavigateBack()
	checkLocation(t, a, second, 1, 1)
}

func TestNavigationHistoryFolderlessWorkspace(t *testing.T) {
	a, first, second := historyTestApp(t)
	a.Workspace.FilePath = filepath.Join(filepath.Dir(first), "project.ttt")
	a.Explorer.OnOpenFile(second)
	a.Workspace.RemoveFolder(filepath.Dir(first))
	a.refreshWorkspaceWidgets()
	a.NavigateBack()
	checkLocation(t, a, first, 10, 4)
	a.CloseWorkspace()
	if a.Workspace.FilePath != "" || len(a.history.entries) != 0 {
		t.Fatal("closing a folderless workspace retained the workspace or its history")
	}
}

func TestNavigationHistoryAfterLeavingInlineDiff(t *testing.T) {
	a, first, second := historyTestApp(t)
	g := a.EditorGroup
	g.CommitActiveTab()
	a.Explorer.OnOpenFile(second)
	if !g.EnableInlineDiff(second, nil) {
		t.Fatal("could not enable inline diff")
	}
	a.NavigateBack()
	checkLocation(t, a, first, 10, 4)
	g.SwitchToTabByPath(second)
	a.ToggleInlineDiff()
	g.PlaceCursor(18, 3)
	g.SwitchToTabByPath(first)
	a.NavigateBack()
	checkLocation(t, a, second, 18, 3)
}

func TestNavigationHistoryFirstSave(t *testing.T) {
	a, first, _ := historyTestApp(t)
	a.EditorGroup.GoToLine(20)
	a.EditorGroup.NewFile()
	saved := filepath.Join(filepath.Dir(first), "new.txt")
	a.saveFileAs(saved, nil)
	a.NavigateBack()
	checkLocation(t, a, first, 20, 1)
	a.NavigateForward()
	checkLocation(t, a, saved, 1, 1)
}

func TestNavigationHistorySaveSnapshot(t *testing.T) {
	for _, shared := range []bool{false, true} {
		a, first, second := historyTestApp(t)
		path := ""
		if shared {
			path = first
		}
		a.EditorGroup.OpenBufferReadOnly("snapshot", path, []string{"snapshot"})
		a.saveFileAs(second, nil)
		if a.EditorGroup.ActiveFilePath() != second {
			t.Fatal("snapshot save failed")
		}
		a.NavigateBack()
		checkLocation(t, a, first, 10, 4)
	}
}

func TestNavigationHistoryTemporaryViews(t *testing.T) {
	a, first, _ := historyTestApp(t)
	g := a.EditorGroup
	g.GoToLine(20)
	g.GoToLine(30)
	a.NavigateBack()
	g.NewFile()
	g.CloseTab()
	a.NavigateForward()
	checkLocation(t, a, first, 30, 1)
}

func TestNavigationHistoryWhileInlineDiffOpen(t *testing.T) {
	a, first, _ := historyTestApp(t)
	g := a.EditorGroup
	g.GoToLine(20)
	g.GoToLine(30)
	if !g.EnableInlineDiff(first, nil) {
		t.Fatal("could not enable diff")
	}
	a.NavigateBack()
	a.NavigateBack()
	a.ToggleInlineDiff()
	a.NavigateBack()
	checkLocation(t, a, first, 20, 1)
}

func TestNavigationHistoryClampedTargets(t *testing.T) {
	a, first, _ := historyTestApp(t)
	g := a.EditorGroup
	g.GoToLine(39)
	g.GoToLine(38)
	g.GoToLine(20)
	g.Editor.ExecCommand(&undo.DeleteSelectionCommand{StartLine: 19, EndLine: len(g.ActiveBuffer().Lines) - 1})
	a.NavigateBack()
	checkLocation(t, a, first, 10, 4)
	a.NavigateForward()
	checkLocation(t, a, first, 20, 1)
}

func TestNavigationHistoryFindPreviews(t *testing.T) {
	for _, command := range []string{"search.find", "search.replace"} {
		t.Run(command, func(t *testing.T) {
			h := newSearchRefreshHarness(t)
			a := h.app
			g := a.EditorGroup
			path := g.ActiveFilePath()
			g.ActiveBuffer().SetText("2\n20\n200\n200\nstart")
			g.PlaceCursor(5, 2)
			h.exec(command)
			for _, r := range "200" {
				h.pressRune(r)
			}
			checkLocation(t, a, path, 3, 1)
			h.exec("search.findNext")
			checkLocation(t, a, path, 4, 1)
			h.pressKey(tcell.KeyEscape, tcell.ModNone)
			a.NavigateBack()
			checkLocation(t, a, path, 3, 1)
			a.NavigateBack()
			checkLocation(t, a, path, 5, 2)
		})
	}
}

func TestNavigationHistoryPreviewAfterBack(t *testing.T) {
	a, first, _ := historyTestApp(t)
	bar := a.newFindBar()
	bar.OnPreview(ui.FindMatch{Line: 14})
	a.EditorGroup.GoToLine(30)
	a.NavigateBack()
	checkLocation(t, a, first, 15, 1)
	bar.OnPreview(ui.FindMatch{Line: 19})
	a.NavigateForward()
	checkLocation(t, a, first, 20, 1)
	a.NavigateBack()
	checkLocation(t, a, first, 15, 1)
}
