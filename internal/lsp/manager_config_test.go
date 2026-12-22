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
	m.SetSyntheticServers(map[string]config.LSPServerConfig{
		"fastnav": {Command: []string{"bundled-fastnav"}},
		"a":       {Command: []string{"bundled-a"}},
	})

	if got := m.ServerConfig("a").Command; !slices.Equal(got, []string{"old-a"}) {
		t.Fatalf("persisted server a = %v, want the user's entry to win over synthetic", got)
	}
	if got := m.ServerConfig("fastnav").Command; !slices.Equal(got, []string{"bundled-fastnav"}) {
		t.Fatalf("synthetic fastnav = %v, want bundled entry", got)
	}

	updated := &config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"b": {Command: []string{"new-b"}},
	}}
	m.UpdateConfig(updated)

	if got := m.ServerConfig("gone"); len(got.Command) != 0 {
		t.Fatalf("removed server gone still resolves to %v", got.Command)
	}
	if got := m.ServerConfig("a").Command; !slices.Equal(got, []string{"bundled-a"}) {
		t.Fatalf("server a without a persisted entry = %v, want synthetic fallback", got)
	}
	if got := m.ServerConfig("b").Command; !slices.Equal(got, []string{"new-b"}) {
		t.Fatalf("added server b = %v, want new persisted entry", got)
	}
	if got := m.ServerConfig("fastnav").Command; !slices.Equal(got, []string{"bundled-fastnav"}) {
		t.Fatalf("synthetic fastnav after update = %v, want bundled entry retained", got)
	}
	configured := m.ConfiguredServers()
	if slices.Contains(configured, "gone") || !slices.Contains(configured, "b") || !slices.Contains(configured, "fastnav") {
		t.Fatalf("ConfiguredServers = %v, want b and fastnav without gone", configured)
	}
	// The persisted settings object must not gain synthetic entries.
	if _, ok := updated.Servers["fastnav"]; ok {
		t.Fatal("synthetic fastnav leaked into persisted settings")
	}
}
