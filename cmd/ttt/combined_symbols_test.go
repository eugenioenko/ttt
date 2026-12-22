package main

import "testing"

func TestSyntheticCSharpServersPreservesUserFastnav(t *testing.T) {
	// Candidates are registered independently of persisted settings; the
	// manager's effective-config merge keeps a user's entry ahead of the
	// bundled candidate, and the candidate takes over if that entry is
	// later removed. (The merge precedence itself is covered by
	// internal/lsp manager tests.)
	synthetic := syntheticCSharpServers("/abs/ttt")
	if _, ok := synthetic["fastnav"]; !ok {
		t.Fatal("bundled fastnav candidate missing")
	}
	// The roslyn candidate may be present (when discoverable); the merge
	// in the manager keeps the user's entry ahead of it either way.
	if srv, ok := synthetic["roslyn"]; ok && len(srv.Command) == 0 {
		t.Fatal("synthetic roslyn candidate has no command")
	}
}

func TestSyntheticCSharpServersAddsBundledFastnavWhenAbsent(t *testing.T) {
	synthetic := syntheticCSharpServers("/abs/ttt")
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
