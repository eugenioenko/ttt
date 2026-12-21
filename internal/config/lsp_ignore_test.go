package config

import "testing"

func TestLSPExcluded(t *testing.T) {
	settings := LSPSettings{
		Ignore: []string{"**/generated/**"},
		Servers: map[string]LSPServerConfig{
			"yaml": {Ignore: []string{"charts/**/*.{yaml,yml}", "/abs/vendored/**", "..dots/**", "["}},
			"go":   {},
		},
	}
	for _, tc := range []struct {
		name, server, path, base string
		want                     bool
	}{
		{"nested match", "yaml", "/w/charts/a/b/values.yml", "/w", true},
		{"double star matches no folders", "yaml", "/w/charts/values.yaml", "/w", true},
		{"other folder", "yaml", "/w/other/values.yaml", "/w", false},
		{"other extension", "yaml", "/w/charts/notes.txt", "/w", false},
		{"relative pattern without a workspace folder", "yaml", "/w/charts/values.yaml", "", false},
		{"relative pattern outside the workspace folder", "yaml", "/outside/charts/values.yaml", "/w", false},
		{"absolute pattern", "yaml", "/abs/vendored/notes.yaml", "/w", true},
		{"folder name starting with two dots", "yaml", "/w/..dots/a.yaml", "/w", true},
		{"global pattern", "go", "/w/x/generated/out.go", "/w", true},
		{"global pattern without a server", "", "/w/generated/out.go", "/w", true},
		{"pattern of another server", "go", "/w/charts/values.yaml", "/w", false},
		{"matching folder above the workspace", "go", "/home/generated/proj/main.go", "/home/generated/proj", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := settings.LSPExcluded(tc.server, tc.path, tc.base); got != tc.want {
				t.Errorf("LSPExcluded(%q, %q, %q) = %v, want %v", tc.server, tc.path, tc.base, got, tc.want)
			}
		})
	}
}
