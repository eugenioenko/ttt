package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/internal/command"
	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/ui"
)

var lspMenuCommandIDs = []string{
	"editor.goToDefinition", "editor.goToTypeDefinition", "editor.goToImplementation",
	"editor.findReferences", "editor.rename", "editor.codeActions",
	"editor.formatDocument", "editor.formatSelection",
}

func menuCommands(items []ui.ContextMenuItem) []string {
	var out []string
	for _, item := range items {
		if !item.IsSep {
			out = append(out, item.Command)
		}
	}
	return out
}

func assertCleanSeparators(t *testing.T, items []ui.ContextMenuItem) {
	t.Helper()
	for i, item := range items {
		if !item.IsSep {
			continue
		}
		if i == 0 || i == len(items)-1 || items[i-1].IsSep {
			t.Fatalf("separator at %d is leading, trailing or duplicated in %+v", i, items)
		}
	}
}

func openMenuForFile(t *testing.T, a *App, name string) []ui.ContextMenuItem {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	requireNoError(t, a.EditorGroup.OpenFile(path))
	openEditorContextMenu(a, 0, 0)
	menu, ok := a.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
	if !ok {
		t.Fatal("right-clicking the editor did not open a context menu")
	}
	return menu.Items
}

func lspMenuTestApp(t *testing.T) *App {
	t.Helper()
	s := config.DefaultSettings()
	s.LSP.Servers = map[string]config.LSPServerConfig{
		"go": {
			Command:   []string{"missing-go-language-server"},
			Languages: map[string]string{".go": "go"},
		},
	}
	a := buildTestApp(t, s)
	a.LspManager = lsp.NewManager(&a.Settings.LSP)
	a.Reg = command.NewRegistry()
	RegisterCommands(a)
	initMenuText()
	t.Cleanup(func() { a.CloseTasks(); a.EditorGroup.CloseAllTabs() })
	return a
}

func TestEditorContextMenuHidesLSPActionsWithoutServer(t *testing.T) {
	a := lspMenuTestApp(t)
	items := openMenuForFile(t, a, "notes.txt")
	got := menuCommands(items)
	for _, id := range lspMenuCommandIDs {
		if slices.Contains(got, id) {
			t.Errorf("menu for a file without a server still has %s", id)
		}
	}
	for _, id := range []string{"editor.undo", "editor.cut", "editor.selectAll", "search.find", "editor.goToLine"} {
		if !slices.Contains(got, id) {
			t.Errorf("menu for a file without a server lost %s", id)
		}
	}
	assertCleanSeparators(t, items)
}

func TestEditorContextMenuExternalFormatterAvailability(t *testing.T) {
	for _, tc := range []struct {
		name       string
		formatters map[string]string
		wantGo     bool
		wantText   bool
	}{
		{name: "none"},
		{name: "another extension", formatters: map[string]string{"js": "missing-formatter"}},
		{name: "empty commands", formatters: map[string]string{"go": "", "txt": ""}},
		{name: "with LSP", formatters: map[string]string{"go": "missing-formatter"}, wantGo: true},
		{name: "without LSP", formatters: map[string]string{"txt": "missing-formatter"}, wantText: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := lspMenuTestApp(t)
			a.Settings.Formatters = tc.formatters
			for _, file := range []struct {
				name string
				want bool
			}{
				{"main.go", tc.wantGo},
				{"notes.txt", tc.wantText},
				{"README", false},
			} {
				items := openMenuForFile(t, a, file.name)
				if got := slices.Contains(menuCommands(items), "editor.formatExternal"); got != file.want {
					t.Errorf("%s: external formatter visible = %v, want %v", file.name, got, file.want)
				}
				assertCleanSeparators(t, items)
				a.Root.PopOverlay()
				a.restoreMenuFocus()
			}
		})
	}
}

func TestEditorContextMenuKeepsLSPActionsWhenServerIsNotRunning(t *testing.T) {
	a := lspMenuTestApp(t)

	items := openMenuForFile(t, a, "main.go")
	got := menuCommands(items)
	for _, id := range lspMenuCommandIDs {
		if !slices.Contains(got, id) {
			t.Errorf("menu for a file with a server is missing %s before startup", id)
		}
	}
	if state := a.LspManager.State("go"); state != lsp.ServerStopped {
		t.Fatalf("opening the menu changed the server state to %v", state)
	}
	assertCleanSeparators(t, items)

	if _, err := a.LspManager.ClientForLanguage("go", t.TempDir()); err == nil {
		t.Fatal("expected the missing server binary to fail to start")
	}
	if state := a.LspManager.State("go"); state != lsp.ServerFailed {
		t.Fatalf("server state = %v, want failed", state)
	}
	a.Root.PopOverlay()
	a.restoreMenuFocus()
	openEditorContextMenu(a, 0, 0)
	menu := a.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
	got = menuCommands(menu.Items)
	for _, id := range lspMenuCommandIDs {
		if !slices.Contains(got, id) {
			t.Errorf("menu is missing %s after the server failed", id)
		}
	}
}

func TestEditorContextMenuItemsKeepsEveryItemWithServerAndFormatter(t *testing.T) {
	initMenuText()
	if got := editorContextMenuItems(true, true); len(got) != len(editorContextMenu) {
		t.Fatalf("with a server and formatter got %d items, want %d", len(got), len(editorContextMenu))
	}
}
