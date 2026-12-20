package config

import "testing"

func TestGoToWorkspaceSymbolHasNoDefaultKeybinding(t *testing.T) {
	for _, b := range DefaultKeybindings() {
		if b.Command == "editor.goToWorkspaceSymbol" {
			t.Errorf("editor.goToWorkspaceSymbol must stay command-palette only, got binding %q", b.Key)
		}
	}
}
