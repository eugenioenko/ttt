package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchUpdatePlainCopyRequiresReinstall(t *testing.T) {
	for _, tc := range []struct {
		name string
		repo string
	}{
		{name: "no recorded repository"},
		{name: "recorded repository", repo: "https://example.invalid/plain-copy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.repo != "" {
				serveRepo(t, tc.repo, "p")
			}
			m, pluginsDir := newTestManager(t)
			dir := writePluginDir(t, pluginsDir, "p")
			m.registry.AddOrUpdate("p", "", tc.repo, "", "1.0.0", PermissionSet{})

			err := m.PrepareUpdate("p").Fetch()
			if err == nil || !strings.Contains(err.Error(), "Uninstall and reinstall") {
				t.Fatalf("Fetch error = %v, want uninstall and reinstall guidance", err)
			}
			if data, err := os.ReadFile(filepath.Join(dir, "main.ttt.lua")); err != nil || string(data) != "-- noop" {
				t.Errorf("installed copy changed after failed update: %q, %v", data, err)
			}
		})
	}
}
