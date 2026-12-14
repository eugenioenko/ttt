package config

import "testing"

func TestSymbolCommandsHaveNoDefaultKeybindings(t *testing.T) {
	byKey := map[string]string{}
	for _, b := range DefaultKeybindings() {
		switch b.Command {
		case "sidebar.outline", "editor.goToWorkspaceSymbol", "editor.focus":
			t.Errorf("%q must not have a default binding, got %q", b.Command, b.Key)
		}
		byKey[b.Key] = b.Command
	}
	if got := byKey["ctrl+k w"]; got != "" {
		t.Errorf("ctrl+k w = %q, want available for custom bindings", got)
	}
	if got := byKey["ctrl+t"]; got != "terminal.toggle" {
		t.Errorf("ctrl+t = %q, want terminal.toggle unchanged", got)
	}
	if !ForceKeyCommands["terminal.toggle"] {
		t.Error("terminal.toggle must remain a force key")
	}
}
