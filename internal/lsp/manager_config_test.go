package lsp

import (
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
)

func TestManagerUpdateConfigSyncsPersistedServers(t *testing.T) {
	persisted := &config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"a":    {Command: []string{"old-a"}},
		"gone": {Command: []string{"old-gone"}},
	}}
	m := NewManager(persisted)

	// The manager owns a detached copy: later in-place edits to the
	// caller's settings must not leak into the served configuration.
	persisted.Servers["a"] = config.LSPServerConfig{Command: []string{"mutated-a"}}
	persisted.Servers["extra"] = config.LSPServerConfig{Command: []string{"extra"}}
	if got := m.ServerConfig("a").Command; !slices.Equal(got, []string{"old-a"}) {
		t.Fatalf("persisted server a = %v, want the detached copy to keep %v", got, []string{"old-a"})
	}
	if got := m.ServerConfig("extra"); len(got.Command) != 0 {
		t.Fatalf("in-place addition extra resolves to %v, want no server", got.Command)
	}

	updated := &config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"b": {Command: []string{"new-b"}},
	}}
	m.UpdateConfig(updated)

	if got := m.ServerConfig("gone"); len(got.Command) != 0 {
		t.Fatalf("removed server gone still resolves to %v", got.Command)
	}
	if got := m.ServerConfig("a"); len(got.Command) != 0 {
		t.Fatalf("removed server a still resolves to %v", got.Command)
	}
	if got := m.ServerConfig("b").Command; !slices.Equal(got, []string{"new-b"}) {
		t.Fatalf("added server b = %v, want new persisted entry", got)
	}
	configured := m.ConfiguredServers()
	if slices.Contains(configured, "gone") || slices.Contains(configured, "a") || !slices.Contains(configured, "b") {
		t.Fatalf("ConfiguredServers = %v, want only b", configured)
	}
	// UpdateConfig also detaches: later caller mutations stay invisible.
	updated.Servers["b"] = config.LSPServerConfig{Command: []string{"mutated-b"}}
	if got := m.ServerConfig("b").Command; !slices.Equal(got, []string{"new-b"}) {
		t.Fatalf("server b after caller mutation = %v, want %v", got, []string{"new-b"})
	}
}

func TestManagerSharedRootDuringConfigUpdate(t *testing.T) {
	root := t.TempDir()
	cfg := &config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{"gopls"}},
	}}
	m := NewManager(cfg)
	m.SetFolders([]string{root})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 100 {
			m.UpdateConfig(cfg)
		}
	}()
	for range 100 {
		if got := m.SharedRoot("go", root); got != root {
			t.Errorf("SharedRoot = %q, want %q", got, root)
			break
		}
	}
	<-done
}
