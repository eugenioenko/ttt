package app

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/ui"
)

func TestRenameEditorTerminalEntry(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	g := buildTestApp(t, config.DefaultSettings()).EditorGroup
	entry := &TerminalTab{ID: "term-1", Label: "bash"}
	key := editorTerminalKey(entry.ID)
	g.OpenPluginTab(key, "bash", &ui.BaseWidget{})

	if renameEditorTerminalEntry(entry, g, "   ") {
		t.Fatal("expected blank rename to be ignored")
	}
	if entry.Label != "bash" || g.PluginTabTitle(key) != "bash" {
		t.Fatalf("expected title to remain bash, got label=%q tab=%q", entry.Label, g.PluginTabTitle(key))
	}

	if !renameEditorTerminalEntry(entry, g, "  build server  ") {
		t.Fatal("expected valid rename to succeed")
	}
	if entry.Label != "build server" {
		t.Fatalf("expected trimmed label %q, got %q", "build server", entry.Label)
	}
	if got := g.PluginTabTitle(key); got != "build server" {
		t.Fatalf("expected tab title %q, got %q", "build server", got)
	}
}
