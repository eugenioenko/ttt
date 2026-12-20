package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
