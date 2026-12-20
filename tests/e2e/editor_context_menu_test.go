package e2e

import (
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/clipboard"
	"github.com/eugenioenko/ttt/internal/ui"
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
	clipboard.DisableSystem()
	clipboard.Set("new_")
	editor := h.app.EditorGroup.Editor
	r := editor.GetRect()
	h.rightClick(r.X+editor.GutterWidth(), r.Y+1)
	menu := focusedContextMenu(t, h)
	menu.Selected = slices.IndexFunc(menu.Items, func(item ui.ContextMenuItem) bool {
		return item.Command == "editor.paste"
	})
	if menu.Selected < 0 {
		t.Fatal("editor context menu did not contain Paste")
	}
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	if got := editorText(h); got != "helper()\nnew_other()" {
		t.Fatalf("text after Paste = %q", got)
	}
}
