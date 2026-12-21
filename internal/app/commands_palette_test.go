package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

var paletteHiddenExplorerCommands = []string{
	"explorer.delete",
	"explorer.rename",
	"explorer.duplicate",
	"explorer.open",
	"explorer.reveal",
	"explorer.copyAbsolutePath",
	"explorer.copyRelativePath",
}

var paletteVisibleExplorerCommands = []string{
	"explorer.openInTerminal",
	"explorer.newFile",
	"explorer.newFolder",
	"explorer.expandAll",
	"explorer.collapseAll",
	"explorer.refresh",
	"explorer.revealActiveFile",
}

func explorerCommandApp(t *testing.T) *App {
	t.Helper()
	a := buildTestApp(t, config.DefaultSettings())
	sim := term.NewSimScreen()
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	a.Screen = term.NewTcellScreenFrom(sim)
	t.Cleanup(func() { sim.Fini() })
	t.Cleanup(func() { a.CloseTasks(); a.EditorGroup.CloseAllTabs() })
	a.Reg = command.NewRegistry()
	registerExplorerCommands(a)
	return a
}

func TestShowGroupMenuUsesStableEventIDs(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	a.Reg = command.NewRegistry()
	dir := "/home/user/repo"
	a.ShowGroupMenu(dir, 1, 1)

	for _, tc := range []struct{ internal, eventID string }{
		{"git.pull." + dir, "git.pull"},
		{"git.push." + dir, "git.push"},
		{"git.sync." + dir, "git.sync"},
	} {
		cmd, ok := a.Reg.Get(tc.internal)
		if !ok {
			t.Fatalf("missing dynamic command %q", tc.internal)
		}
		if cmd.EventID != tc.eventID {
			t.Fatalf("%s EventID = %q, want %q", tc.internal, cmd.EventID, tc.eventID)
		}
		payload := a.commandEventPayload(tc.internal, command.ExecutionSourceMenu)
		if payload["id"] != tc.eventID {
			t.Fatalf("%s event id = %q, want %q", tc.internal, payload["id"], tc.eventID)
		}
		for _, value := range payload {
			if strings.Contains(value, dir) {
				t.Fatalf("%s event payload leaked repository path: %v", tc.internal, payload)
			}
		}
	}
}

func TestCommandEventPayloadUsesStableDynamicID(t *testing.T) {
	a := &App{Reg: command.NewRegistry()}
	a.Reg.Register(command.Command{ID: "git.pull./home/user/repo", EventID: "git.pull", Shortcut: "Ctrl+P", Handler: func() {}})

	payload := a.commandEventPayload("git.pull./home/user/repo", command.ExecutionSourceMenu)
	if payload["id"] != "git.pull" {
		t.Fatalf("event id = %q, want git.pull", payload["id"])
	}
	if payload["source"] != "menu" {
		t.Fatalf("event source = %q, want menu", payload["source"])
	}
	if payload["binding"] != "Ctrl+P" {
		t.Fatalf("event binding = %q, want Ctrl+P", payload["binding"])
	}
	for _, value := range payload {
		if strings.Contains(value, "/home/user/repo") {
			t.Fatalf("event payload leaked repository path: %v", payload)
		}
	}
}

func commandIDs(cmds []command.Command) []string {
	ids := make([]string, 0, len(cmds))
	for _, cmd := range cmds {
		ids = append(ids, cmd.ID)
	}
	return ids
}

func TestPaletteHiddenCommandsAreOutOfThePaletteButStillListedAndRunnable(t *testing.T) {
	a := explorerCommandApp(t)

	paletteIDs := commandIDs(paletteCommands(a.Reg))
	// Registry.List() feeds the keybindings editor and the plugin command list.
	listedIDs := commandIDs(a.Reg.List())

	if len(paletteIDs) == 0 {
		t.Fatal("palette list is empty")
	}
	for _, id := range paletteHiddenExplorerCommands {
		if slices.Contains(paletteIDs, id) {
			t.Errorf("%s is offered by the command palette", id)
		}
		if !slices.Contains(listedIDs, id) {
			t.Errorf("%s missing from Registry.List()", id)
		}
		if !a.Reg.Execute(id) {
			t.Errorf("%s is not executable by ID", id)
		}
	}
}

func TestVisibleExplorerCommandsStayInThePalette(t *testing.T) {
	a := explorerCommandApp(t)

	paletteIDs := commandIDs(paletteCommands(a.Reg))
	for _, id := range paletteVisibleExplorerCommands {
		if !slices.Contains(paletteIDs, id) {
			t.Errorf("%s should stay in the command palette", id)
		}
	}
}

func TestExplorerDuplicateRejectsWorkspaceRoot(t *testing.T) {
	for _, source := range []string{"selection", "context menu"} {
		t.Run(source, func(t *testing.T) {
			a := explorerCommandApp(t)
			root := filepath.Join(t.TempDir(), "project")
			if err := os.Mkdir(root, 0o755); err != nil {
				t.Fatal(err)
			}
			a.Explorer.SetRoots([]string{root})
			a.Explorer.Tree.SelectByID(root)
			if selected := a.Explorer.Tree.Selected(); selected == nil || selected.ID != root {
				t.Fatal("workspace root is not selected")
			}
			if source == "context menu" {
				a.ExplorerContextNode = &widgets.TreeNode{ID: root}
			}
			a.Reg.Execute("explorer.duplicate")
			if _, err := os.Stat(root + " copy"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("looking up a duplicate workspace root returned %v, want file not found", err)
			}
			if a.ExplorerContextNode != nil {
				t.Fatal("duplicate kept the context-menu target")
			}
		})
	}
}
