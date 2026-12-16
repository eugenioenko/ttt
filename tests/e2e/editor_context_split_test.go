package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestEditorContextMenuTargetsClickedGroup(t *testing.T) {
	for _, split := range []string{"editor.split", "editor.splitDown"} {
		t.Run(split, func(t *testing.T) {
			h := newTestHarness(t, 140, 38)
			defer h.stop()
			first := h.app.EditorGroup
			h.typeText("first group")
			h.exec(split)
			second := h.app.EditorGroup
			h.typeText("second group")
			h.app.Root.SetFocus(first)
			h.redraw()

			r := second.ContentRect()
			h.rightClick(r.X+8, r.Y+3)
			menu, ok := h.app.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
			if !ok {
				t.Fatal("right-clicking the editor did not open a context menu")
			}
			menu.Selected = slices.IndexFunc(menu.Items, func(item ui.ContextMenuItem) bool {
				return item.Command == "editor.selectAll"
			})
			if menu.Selected < 0 {
				t.Fatal("editor context menu did not contain Select All")
			}
			h.pressKey(tcell.KeyEnter, tcell.ModNone)

			if got := second.SelectedText(); got != "second group" {
				t.Errorf("selection in the clicked group = %q, want second group", got)
			}
			if got := first.SelectedText(); got != "" {
				t.Errorf("selection in the previously active group = %q, want empty", got)
			}
			if h.app.Root.Focused != second {
				t.Error("focus did not return to the clicked editor")
			}
		})
	}
}

func TestEditorContextMenuLSPActionsFollowClickedGroupFile(t *testing.T) {
	h := newTestHarness(t, 140, 38)
	defer h.stop()
	h.app.Settings.LSP.Servers = map[string]config.LSPServerConfig{
		"go": {
			Command:   []string{"missing-go-language-server"},
			Languages: map[string]string{".go": "go"},
		},
	}
	h.app.LspManager = lsp.NewManager(&h.app.Settings.LSP)
	goFile := filepath.Join(h.dir, "main.go")
	requireNoError(t, os.WriteFile(goFile, []byte("package main\n"), 0o644))

	first := h.app.EditorGroup
	h.openFile(goFile)
	h.exec("editor.split")
	second := h.app.EditorGroup
	h.openFile(filepath.Join(h.dir, "alpha.txt"))
	h.redraw()

	hasLSP := func(group *ui.EditorGroupWidget) bool {
		h.t.Helper()
		r := group.ContentRect()
		h.rightClick(r.X+8, r.Y+3)
		menu, ok := h.app.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
		if !ok {
			h.t.Fatal("right-clicking the editor did not open a context menu")
		}
		defer h.pressKey(tcell.KeyEscape, tcell.ModNone)
		return slices.ContainsFunc(menu.Items, func(item ui.ContextMenuItem) bool {
			return item.Command == "editor.goToDefinition"
		})
	}

	h.app.Root.SetFocus(first)
	h.redraw()
	if hasLSP(second) {
		t.Error("right-clicking the text file group showed LSP actions")
	}
	h.app.Root.SetFocus(second)
	h.redraw()
	if !hasLSP(first) {
		t.Error("right-clicking the Go file group hid LSP actions")
	}
}
