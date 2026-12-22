package main

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
)

func TestSyntheticCSharpServersPreservesUserFastnav(t *testing.T) {
	persisted := map[string]config.LSPServerConfig{
		"fastnav": {Command: []string{"user-fastnav"}, Languages: map[string]string{".go": "go"}},
		"roslyn":  {Command: []string{"user-roslyn"}},
	}
	synthetic := syntheticCSharpServers(persisted, "/abs/ttt")
	if _, ok := synthetic["fastnav"]; ok {
		t.Fatal("user fastnav entry must not be replaced by the bundled default")
	}
	// The roslyn candidate may be present (when discoverable); the merge
	// in the manager keeps the user's entry ahead of it either way.
	if srv, ok := synthetic["roslyn"]; ok && len(srv.Command) == 0 {
		t.Fatal("synthetic roslyn candidate has no command")
	}
}

func TestSyntheticCSharpServersAddsBundledFastnavWhenAbsent(t *testing.T) {
	synthetic := syntheticCSharpServers(nil, "/abs/ttt")
	fastnav, ok := synthetic["fastnav"]
	if !ok {
		t.Fatal("bundled fastnav missing when user has none configured")
	}
	if len(fastnav.Command) != 3 || fastnav.Command[0] != "/abs/ttt" || fastnav.Command[1] != fastNavServerMode || fastnav.Command[2] == "" {
		t.Fatalf("bundled fastnav command = %v", fastnav.Command)
	}
	if fastnav.Languages[".cs"] != "csharp" {
		t.Fatalf("bundled fastnav languages = %v", fastnav.Languages)
	}
}
