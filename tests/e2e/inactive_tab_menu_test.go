package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func TestInactiveSplitTabContextMenuTargetsClickedTab(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()

	left := h.app.EditorGroup
	h.openFile(filepath.Join(h.dir, "alpha.txt"))
	h.exec("editor.split")
	right := h.app.EditorGroup
	h.openFile(filepath.Join(h.dir, "beta.txt"))
	h.app.Root.SetFocus(left)
	h.redraw()

	r := right.TabBar.GetRect()
	h.rightClick(r.X+4, r.Y+1)
	menu, ok := h.app.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
	if !ok {
		t.Fatal("right-click did not open a menu for the inactive group's tab")
	}
	menu.Selected = slices.IndexFunc(menu.Items, func(item ui.ContextMenuItem) bool {
		return item.Command == "tab.pin"
	})
	if menu.Selected < 0 {
		t.Fatal("tab menu did not contain the Pin command")
	}
	h.pressKey(tcell.KeyEnter, tcell.ModNone)

	if !right.IsActiveTabPinned() || left.IsActiveTabPinned() || h.app.Root.Focused != right {
		t.Fatal("menu did not pin and focus the tab in the clicked group")
	}
}

func TestTabMenuPathActionsFollowClickedSplit(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()

	left := h.app.EditorGroup
	path := filepath.Join(h.dir, "alpha.txt")
	preview := filepath.Join(h.dir, "preview.bin")
	if err := os.WriteFile(preview, []byte{0, 1, 2}, 0600); err != nil {
		t.Fatal(err)
	}
	h.openFile(path)
	h.exec("editor.split")
	right := h.app.EditorGroup

	for _, tc := range []struct {
		name     string
		open     func()
		wantPath bool
	}{
		{"file", func() { h.openFile(path) }, true},
		{"file preview", func() { h.openFile(preview) }, true},
		{"untitled", right.NewFile, false},
		{"terminal", func() {
			right.OpenPluginTab("terminal:test", "Terminal", ui.NewTerminalTabWidget(ui.NewTerminalWidget(nil, nil)))
		}, false},
		{"plugin", func() {
			right.OpenPluginTab(filepath.Join(h.dir, "plugin"), "Plugin", widgets.NewInputWidget(widgets.InputConfig{}))
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.app.Root.SetFocus(right)
			tc.open()
			right.CloseOtherTabs()
			h.app.Root.SetFocus(left)
			h.redraw()

			r := right.TabBar.GetRect()
			h.rightClick(r.X+4, r.Y+1)
			menu := focusedContextMenu(t, h)
			if h.app.EditorGroup != right {
				t.Fatal("menu did not activate the clicked split")
			}
			for _, cmd := range []string{"file.copyAbsolutePath", "file.copyRelativePath", "explorer.revealActiveFile"} {
				_, found := findMenuCommand(menu.Items, cmd)
				if found != tc.wantPath {
					t.Errorf("menu contains %s = %v, want %v", cmd, found, tc.wantPath)
				}
			}
			for _, cmd := range []string{"tab.close", "tab.pin"} {
				if _, found := findMenuCommand(menu.Items, cmd); !found {
					t.Errorf("menu missing shared action %s", cmd)
				}
			}
			for i, item := range menu.Items {
				if item.IsSep && (i == 0 || i == len(menu.Items)-1 || menu.Items[i-1].IsSep) {
					t.Errorf("unexpected separator at index %d", i)
				}
			}
			menu.OnDismiss()
		})
	}
}

func TestMoveTerminalFromInactiveSplitAndBackThroughMenus(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()
	h.app.Settings.Terminal.Shell = "/bin/cat"
	left := h.app.EditorGroup
	h.exec("editor.split")
	right := h.app.EditorGroup

	for _, groups := range [][2]*ui.EditorGroupWidget{{right, left}, {left, right}} {
		source, destination := groups[0], groups[1]
		h.app.Root.SetFocus(source)
		h.exec("terminal.newInEditor")
		if len(h.app.EditorTerminals) != 1 {
			t.Fatal("expected one editor terminal")
		}
		id := h.app.EditorTerminals[0].ID
		key := "terminal:" + id
		t.Cleanup(func() { h.app.CloseTerminal(id) })
		source.CloseOtherTabs()
		source.NewFile()
		h.app.Root.SetFocus(destination)
		h.redraw()

		r := source.TabBar.GetRect()
		h.rightClick(r.X+4, r.Y+1)
		menu := focusedContextMenu(t, h)
		menu.Selected = slices.IndexFunc(menu.Items, func(item ui.ContextMenuItem) bool {
			return item.Command == "terminal.moveToPanel"
		})
		if menu.Selected < 0 {
			t.Fatal("terminal tab menu is missing Move to Sidepanel")
		}
		h.pressKey(tcell.KeyEnter, tcell.ModNone)
		if source.HasPluginTab(key) || !slices.Equal(terminalIDs(h), []string{id}) {
			t.Fatal("Move to Sidepanel did not move the clicked terminal")
		}

		h.app.Root.SetFocus(destination)
		h.app.Root.SetFocus(h.app.TerminalPanel)
		h.app.BottomPanel.Tabs.Config.Actions[1].OnClick(0, 0)
		menu = focusedContextMenu(t, h)
		menu.Selected = slices.IndexFunc(menu.Items, func(item ui.ContextMenuItem) bool {
			return item.Command == "terminal.moveToEditor"
		})
		if menu.Selected < 0 || menu.Selected+1 >= len(menu.Items) || menu.Items[menu.Selected+1].Command != "terminal.close" {
			t.Fatal("Move to Editor must appear immediately above Close Terminal")
		}
		h.pressKey(tcell.KeyEnter, tcell.ModNone)
		if !destination.HasPluginTab(key) || source.HasPluginTab(key) || h.app.Root.Focused != destination {
			t.Fatal("Move to Editor did not move and focus the terminal in the last active split")
		}
		h.app.CloseTerminal(id)
	}
}

func TestRenameTerminalFromInactiveSplitTabMenu(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()
	h.app.Settings.Terminal.Shell = "/bin/cat"
	left := h.app.EditorGroup
	h.openFile(filepath.Join(h.dir, "alpha.txt"))
	h.exec("editor.split")
	right := h.app.EditorGroup
	h.exec("terminal.newInEditor")
	if len(h.app.EditorTerminals) != 1 {
		t.Fatal("expected one editor terminal")
	}
	id := h.app.EditorTerminals[0].ID
	t.Cleanup(func() { h.app.CloseTerminal(id) })
	right.CloseOtherTabs()
	term := h.app.EditorTerminals[0].Term

	tabMenu := func(g *ui.EditorGroupWidget) *ui.ContextMenuWidget {
		t.Helper()
		h.app.Root.SetFocus(left)
		if g == left {
			h.app.Root.SetFocus(right)
		}
		h.redraw()
		r := g.TabBar.GetRect()
		h.rightClick(r.X+4, r.Y+1)
		return focusedContextMenu(t, h)
	}
	openRename := func() *widgets.InputWidget {
		t.Helper()
		menu := tabMenu(right)
		menu.Selected = slices.IndexFunc(menu.Items, func(item ui.ContextMenuItem) bool {
			return item.Command == "terminal.rename"
		})
		if menu.Selected < 0 {
			t.Fatal("terminal tab menu is missing Rename Terminal")
		}
		h.pressKey(tcell.KeyEnter, tcell.ModNone)
		adapter, ok := h.app.Root.TopOverlayWidget().(*ui.WidgetAdapter)
		if !ok {
			t.Fatal("Rename Terminal did not open a dialog")
		}
		return adapter.Inner().(*widgets.DialogWidget).Content.(*widgets.InputWidget)
	}
	title := func() string {
		t.Helper()
		if len(right.TabBar.Tabs) != 1 || right.PluginTabKey(0) != "terminal:"+id {
			t.Fatal("terminal tab left the clicked split")
		}
		return right.TabBar.Tabs[0].Name
	}

	if _, found := findMenuCommand(tabMenu(left).Items, "terminal.rename"); found {
		t.Fatal("file tab menu must not offer Rename Terminal")
	}
	h.pressKey(tcell.KeyEscape, tcell.ModNone)

	input := openRename()
	if input.Text() != "cat" {
		t.Fatalf("rename input = %q, want the current name %q", input.Text(), "cat")
	}
	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	if h.app.Root.HasOverlay() || title() != "cat" {
		t.Fatalf("Escape changed the name to %q", title())
	}

	input = openRename()
	input.SetText("   ")
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	if title() != "cat" {
		t.Fatalf("blank name changed the title to %q", title())
	}

	input = openRename()
	input.SetText("")
	for _, r := range "  build  " {
		h.pressRune(r)
	}
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	if h.app.Root.HasOverlay() || title() != "build" || h.app.EditorGroup != right {
		t.Fatalf("rename set %q in the clicked split, want %q", title(), "build")
	}
	if len(h.app.EditorTerminals) != 1 || h.app.EditorTerminals[0].ID != id || h.app.EditorTerminals[0].Term != term {
		t.Fatal("rename must keep the same terminal session")
	}
	h.assertContains("build")
}
