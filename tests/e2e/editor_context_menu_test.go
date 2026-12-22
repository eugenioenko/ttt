package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestEditorContextMenuCursor(t *testing.T) {
	for _, tc := range []struct {
		name              string
		selectHelper      bool
		row, x            int
		wantLine, wantCol int
		wantSelection     string
	}{
		{"another word", false, 1, 2, 1, 2, ""},
		{"past end of line", false, 1, 20, 1, 7, ""},
		{"inside selection", true, 0, 2, 0, 6, "helper"},
		{"outside selection", true, 1, 2, 1, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness(t, 120, 30)
			defer h.stop()
			pasteText(h, pasteKeys("helper()\nother()"))
			group := h.app.EditorGroup
			editor := group.Editor
			group.PlaceCursor(1, 7)
			if tc.selectHelper {
				editor.Selection.Start(0, 0)
			}
			h.redraw()

			check := func() {
				t.Helper()
				if line, col := group.ActiveCursor(); line != tc.wantLine || col != tc.wantCol {
					t.Errorf("cursor = (%d, %d), want (%d, %d)", line, col, tc.wantLine, tc.wantCol)
				}
				if got := group.SelectedText(); got != tc.wantSelection || editor.Selection.Active != (tc.wantSelection != "") {
					t.Errorf("selection = %q (active=%t), want %q", got, editor.Selection.Active, tc.wantSelection)
				}
			}
			r := editor.GetRect()
			h.rightClick(r.X+editor.GutterWidth()+tc.x, r.Y+tc.row)
			focusedContextMenu(t, h)
			check()
			h.pressKey(tcell.KeyEscape, tcell.ModNone)
			check()
		})
	}
}

func TestEditorContextMenuPasteAtClickedWord(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()
	pasteText(h, pasteKeys("helper()\nother()"))
	h.app.EditorGroup.PlaceCursor(1, 2)
	h.app.EditorGroup.AddCursor(0, 4)
	clipboard.DisableSystem()
	clipboard.Set("new_")
	editor := h.app.EditorGroup.Editor
	r := editor.GetRect()
	h.rightClick(r.X+editor.GutterWidth(), r.Y+1)
	runEditorContextCommand(t, h, "editor.paste")
	if got := editorText(h); got != "helper()\nnew_other()" {
		t.Fatalf("text after Paste = %q", got)
	}
}

func TestEditorContextMenuCutSecondarySelection(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()
	clipboard.DisableSystem()
	pasteText(h, pasteKeys("b1\nb2\nb3"))
	g := h.app.EditorGroup
	g.PlaceCursor(1, 2)
	g.Editor.Selection.Start(0, 0)
	h.exec("multicursor.selectNext")
	h.exec("multicursor.selectNext")
	if n := g.MultiCursorCount(); n != 3 {
		t.Fatalf("got %d cursors, want 3", n)
	}
	r := g.Editor.GetRect()
	h.rightClick(r.X+g.Editor.GutterWidth(), r.Y+2)
	runEditorContextCommand(t, h, "editor.cut")
	if got := editorText(h); got != "1\n2\n3" {
		t.Fatalf("text after Cut = %q", got)
	}
}

func TestEditorContextMenuNavigationHistory(t *testing.T) {
	h := newTestHarness(t, 120, 40)
	defer h.stop()
	path := filepath.Join(h.dir, "history.txt")
	requireNoError(t, os.WriteFile(path, []byte(strings.Repeat("hello\n", 20)), 0600))
	h.openFile(path)
	h.redraw()
	g := h.app.EditorGroup
	r := g.Editor.GetRect()
	x := r.X + g.Editor.GutterWidth()
	h.click(x+2, r.Y+3)
	h.rightClick(x, r.Y+13)
	focusedContextMenu(t, h)
	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	h.pressKey(tcell.KeyLeft, tcell.ModAlt)
	if line, col := g.ActiveCursor(); line != 3 || col != 2 {
		t.Fatalf("Back after right-click landed at (%d, %d), want (3, 2)", line, col)
	}
}

func runEditorContextCommand(t *testing.T, h *testHarness, command string) {
	t.Helper()
	menu := focusedContextMenu(t, h)
	menu.Selected = slices.IndexFunc(menu.Items, func(item ui.ContextMenuItem) bool {
		return item.Command == command
	})
	if menu.Selected < 0 {
		t.Fatalf("editor context menu did not contain %s", command)
	}
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
}
