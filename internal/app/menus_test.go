package app

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/ui"
)

func TestBuildEditorContextMenuItemsWithoutLSP(t *testing.T) {
	items := buildEditorContextMenuItems(false)
	if len(items) == 0 {
		t.Fatal("expected non-empty menu items")
	}

	var hasExternalFormat, hasUndo bool
	for i, item := range items {
		if lspEditorContextCommands[item.Command] {
			t.Fatalf("unexpected LSP command %q when hasLSP=false", item.Command)
		}
		if item.IsSep {
			if i == 0 || i == len(items)-1 {
				t.Fatalf("unexpected leading or trailing separator at index %d", i)
			}
			if items[i-1].IsSep {
				t.Fatalf("unexpected consecutive separator at index %d", i)
			}
		}
		if item.Command == "editor.formatExternal" {
			hasExternalFormat = true
		}
		if item.Command == "editor.undo" {
			hasUndo = true
		}
	}
	if !hasExternalFormat {
		t.Fatal("expected editor.formatExternal to remain visible without LSP")
	}
	if !hasUndo {
		t.Fatal("expected ordinary editing actions to remain visible without LSP")
	}
}

func TestBuildEditorContextMenuItemsWithLSP(t *testing.T) {
	items := buildEditorContextMenuItems(true)
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if !item.IsSep {
			seen[item.Command] = true
		}
	}
	for cmd := range lspEditorContextCommands {
		if !seen[cmd] {
			t.Fatalf("expected LSP command %q when hasLSP=true", cmd)
		}
	}
	var _ = ui.ContextMenuItem{}
}
