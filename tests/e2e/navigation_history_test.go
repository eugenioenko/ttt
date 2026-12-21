package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestNavigationHistoryKeysAndMouse(t *testing.T) {
	h := newTestHarness(t, 120, 40)
	path := filepath.Join(h.dir, "history.txt")
	requireNoError(t, os.WriteFile(path, []byte(strings.Repeat("hello\n", 30)), 0600))
	g := h.app.EditorGroup
	requireNoError(t, g.OpenFile(path))
	g.CommitActiveTab()
	h.app.FocusSidebar()
	h.redraw()
	x, y := g.Editor.CursorX, g.Editor.CursorY
	h.click(x, y+3)
	h.click(x, y+13)
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressRune('x')
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if line, col := g.ActiveCursor(); line != 3 || col != 0 {
		t.Fatalf("Alt+Left landed at %d:%d", line, col)
	}
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if line, _ := g.ActiveCursor(); line != 3 {
		t.Fatal("nearby click entered history")
	}
	h.pressKey(tcell.KeyRight, tcell.ModAlt)
	if line, col := g.ActiveCursor(); line != 14 || col != 1 {
		t.Fatalf("Alt+Right landed at %d:%d", line, col)
	}
	h.app.Explorer.OnOpenFile(filepath.Join(h.dir, "beta.txt"))
	h.exec("tab.prev")
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if g.ActiveFileName() != "beta.txt" {
		t.Fatal("tab switch missing from history")
	}
}

func TestNavigationHistoryClickIntoAnotherSplit(t *testing.T) {
	h := newTestHarness(t, 140, 40)
	path := filepath.Join(h.dir, "history.txt")
	requireNoError(t, os.WriteFile(path, []byte(strings.Repeat("hello\n", 30)), 0600))
	left := h.app.EditorGroup
	requireNoError(t, left.OpenFile(path))
	h.app.OpenEditorToSide()
	right := h.app.EditorGroup
	h.redraw()
	h.click(left.Editor.CursorX, left.Editor.CursorY+12)
	if line, _ := left.ActiveCursor(); line != 12 || h.app.EditorGroup != left {
		t.Fatal("click missed the left split")
	}
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if h.app.EditorGroup != right {
		t.Fatal("one click produced two navigation steps")
	}
}

func TestNavigationHistorySidebarKeys(t *testing.T) {
	h := newTestHarness(t, 120, 40)
	a := h.app
	requireNoError(t, a.EditorGroup.OpenFile(filepath.Join(h.dir, "alpha.txt")))
	a.Explorer.OnOpenFile(filepath.Join(h.dir, "beta.txt"))
	a.Root.SetFocus(a.Explorer.Adapter)
	a.Explorer.Search.ShowSearch()
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if a.Root.Focused != a.Explorer.Adapter {
		t.Fatal("Back took focus from the Explorer filter")
	}
	a.Explorer.Search.HideSearch()
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if a.EditorGroup.ActiveFileName() != "alpha.txt" {
		t.Fatal("Explorer swallowed Back")
	}
	h.exec("sidebar.search")
	h.pressKey(tcell.KeyRight, tcell.ModAlt)
	if a.Root.Focused != a.Search {
		t.Fatal("Forward took focus from the search input")
	}
	path := filepath.Join(h.dir, "beta.txt")
	a.Search.ApplyBatch(&ui.SearchBatch{Done: true, Groups: []ui.SearchFileGroup{{
		FilePath: path, RelPath: "beta.txt", Expanded: true,
		Matches: []ui.SearchMatch{{FilePath: path, LineNum: 1, LineText: "b", ColEnd: 1}},
	}}})
	h.redraw()
	for y, row := range strings.Split(h.screenText(), "\n") {
		if x := displayColumnOf(row, "1: b"); x >= 0 {
			h.click(x, y)
			break
		}
	}
	if a.EditorGroup.ActiveFileName() != "beta.txt" || a.Root.Focused != a.Search {
		t.Fatal("expected a clicked match to open beta and keep Search focused")
	}
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if a.EditorGroup.ActiveFileName() != "alpha.txt" {
		t.Fatal("Search results swallowed Back")
	}
	h.exec("sidebar.search")
	h.pressKey(tcell.KeyUp, tcell.ModNone)
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	h.pressKey(tcell.KeyRight, tcell.ModAlt)
	if a.EditorGroup.ActiveFileName() != "beta.txt" {
		t.Fatal("Search swallowed Forward after toggling a file header")
	}
	h.exec("sidebar.outline")
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if a.EditorGroup.ActiveFileName() != "alpha.txt" {
		t.Fatal("Outline swallowed Back")
	}
}

func TestNavigationHistoryFileEdges(t *testing.T) {
	h := newTestHarness(t, 120, 32)
	g := h.app.EditorGroup
	path := filepath.Join(h.dir, "edges.txt")
	requireNoError(t, os.WriteFile(path, []byte("start\nmiddle\nend\n"), 0600))
	requireNoError(t, g.OpenFile(path))
	h.app.FocusEditor()
	g.PlaceCursor(2, 3)
	for _, key := range []tcell.Key{tcell.KeyHome, tcell.KeyEnd} {
		h.pressKey(key, tcell.ModCtrl)
		if line, _ := g.ActiveCursor(); line == 1 {
			t.Fatalf("Ctrl+%v didn't jump", key)
		}
		h.pressKey(tcell.KeyLeft, tcell.ModAlt)
		if line, col := g.ActiveCursor(); line != 1 || col != 2 {
			t.Fatalf("Back after Ctrl+%v landed at %d:%d", key, line, col)
		}
	}
}
