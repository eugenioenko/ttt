package config

import "testing"

func TestLSPGlobMatch(t *testing.T) {
	for _, tc := range []struct {
		pattern, path string
		want          bool
	}{
		{"charts/**", "charts/values.yaml", true},
		{"charts/**", "charts/base/templates/deploy.yaml", true},
		{"charts/**", "charts", false},
		{"**/templates/*.yaml", "charts/base/templates/deploy.yaml", true},
		{"**/templates/*.yaml", "templates/deploy.yaml", true},
		{"**/templates/*.yaml", "charts/templates/notes.txt", false},
		{"**/templates/*.yaml", "charts/templates/a/b.yaml", false},
		{"*.md", "README.md", true},
		{"*.md", "docs/README.md", false},
		{"?.go", "a.go", true},
		{"?.go", "ab.go", false},
		{"**/vendor/**", "src/vendor/x/main.go", true},
		{"**/vendor/**", "src/vendored/main.go", false},
		{"vendor/**", "vendor/a/b.go", true},
		{"/charts/**", "charts/values.yaml", true},
		{"", "a/b", false},
		{"charts/**", "", false},
		{"charts/*/values.yaml", "charts/base/values.yaml", true},
		{"charts/*/values.yaml", "charts/base/sub/values.yaml", false},
	} {
		if got := GlobMatch(tc.pattern, tc.path); got != tc.want {
			t.Errorf("GlobMatch(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

func TestLSPExcludedMatchesDotDotNames(t *testing.T) {
	settings := LSPSettings{Ignore: []string{"..generated/**"}}
	if !settings.LSPExcluded("", "/w/..generated/out.go", "/w") {
		t.Fatal("a name starting with two dots must still match relative to the base")
	}
	if settings.LSPExcluded("", "/outside/out.go", "/w") {
		t.Fatal("a path outside the base must not be matched")
	}
}

func TestLSPExcluded(t *testing.T) {
	settings := LSPSettings{
		Ignore: []string{"**/generated/**"},
		Servers: map[string]LSPServerConfig{
			"yaml": {Ignore: []string{"charts/**", "/abs/vendored/**"}},
			"go":   {},
		},
	}
	for _, tc := range []struct {
		server, path, base string
		want               bool
	}{
		{"yaml", "/w/charts/values.yaml", "/w", true},
		{"yaml", "/w/other/values.yaml", "/w", false},
		{"yaml", "/w/charts/values.yaml", "", false},     // relative pattern without a base never matches the absolute path
		{"yaml", "/abs/vendored/notes.yaml", "/w", true}, // absolute pattern
		{"yaml", "/w/generated/out.yaml", "/w", true},    // global pattern
		{"go", "/w/generated/out.go", "/w", true},        // global pattern applies to every server
		{"go", "/w/charts/values.yaml", "/w", false},     // per-server pattern is scoped to its server
		{"yaml", "/outside/charts/values.yaml", "/w", false},
	} {
		if got := settings.LSPExcluded(tc.server, tc.path, tc.base); got != tc.want {
			t.Errorf("LSPExcluded(%q, %q, %q) = %v, want %v", tc.server, tc.path, tc.base, got, tc.want)
		}
	}
}
