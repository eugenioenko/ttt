package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
)

func TestLSPRootMatrix(t *testing.T) {
	languages := []struct{ name, command, marker string }{
		{"typescript", "typescript-language-server", "tsconfig.json"},
		{"go", "gopls", "go.mod"},
		{"python", "pyright-langserver", "pyproject.toml"},
		{"rust", "rust-analyzer", "Cargo.toml"},
	}
	// Projects: mono/a, mono/b and other. loose has no marker.
	type roots []string
	tests := []struct {
		name           string
		folders, files []string
		shared         roots
		perFolder      roots
		markers        roots
	}{
		{"files from two projects", nil, []string{"mono/a/src", "mono/b/src"},
			roots{"mono/a", "mono/a"}, roots{"mono/a", "mono/b"}, roots{"mono/a", "mono/b"}},
		{"files from unrelated projects", nil, []string{"mono/a/src", "other"},
			roots{"mono/a", "mono/a"}, roots{"mono/a", "other"}, roots{"mono/a", "other"}},
		{"files from one project", nil, []string{"mono/a/src", "mono/a"},
			roots{"mono/a", "mono/a"}, roots{"mono/a", "mono/a"}, roots{"mono/a", "mono/a"}},
		{"files with and without a project", nil, []string{"loose", "mono/a/src"},
			roots{"loose", "loose"}, roots{"loose", "mono/a"}, roots{"loose", "mono/a"}},
		{"files without a project", nil, []string{"loose", "loose/sub"},
			roots{"loose", "loose"}, roots{"loose", "loose/sub"}, roots{"loose", "loose/sub"}},
		{"file without a project", nil, []string{"loose"},
			roots{"loose"}, roots{"loose"}, roots{"loose"}},
		{"one project", []string{"mono/a"}, []string{"mono/a", "mono/a/src"},
			roots{"mono/a", "mono/a"}, roots{"mono/a", "mono/a"}, roots{"mono/a", "mono/a"}},
		{"folder inside a project", []string{"mono/a/src"}, []string{"mono/a/src"},
			roots{"mono/a/src"}, roots{"mono/a/src"}, roots{"mono/a"}},
		{"monorepo", []string{"mono"}, []string{"mono/a/src", "mono/b/src"},
			roots{"mono", "mono"}, roots{"mono", "mono"}, roots{"mono/a", "mono/b"}},
		{"projects side by side", []string{"mono/a", "mono/b"}, []string{"mono/a/src", "mono/b/src"},
			roots{"mono/a", "mono/a"}, roots{"mono/a", "mono/b"}, roots{"mono/a", "mono/b"}},
		{"projects side by side, second viewed first", []string{"mono/a", "mono/b"}, []string{"mono/b/src", "mono/a/src"},
			roots{"mono/a", "mono/a"}, roots{"mono/b", "mono/a"}, roots{"mono/b", "mono/a"}},
		{"monorepo and an unrelated project", []string{"mono", "other"}, []string{"mono/a/src", "mono/b/src", "other"},
			roots{"mono", "mono", "mono"}, roots{"mono", "mono", "other"}, roots{"mono/a", "mono/b", "other"}},
		{"nested folders", []string{"mono", "mono/a"}, []string{"mono/a/src", "mono/b/src"},
			roots{"mono", "mono"}, roots{"mono/a", "mono"}, roots{"mono/a", "mono/b"}},
		{"file from a project outside the folder", []string{"mono/a"}, []string{"mono/a/src", "other"},
			roots{"mono/a", "mono/a"}, roots{"mono/a", "mono/a"}, roots{"mono/a", "other"}},
		{"loose file outside the folders", []string{"mono/a", "mono/b"}, []string{"loose"},
			roots{"mono/a"}, roots{"mono/a"}, roots{"mono/a"}},
	}
	for _, lang := range languages {
		dir := t.TempDir()
		for _, d := range []string{"mono/a/src", "mono/b/src", "other", "loose/sub"} {
			requireNoError(t, os.MkdirAll(filepath.Join(dir, d), 0o755))
		}
		for _, d := range []string{"mono/a", "mono/b", "other"} {
			requireNoError(t, os.WriteFile(filepath.Join(dir, d, lang.marker), nil, 0o644))
		}
		for _, tt := range tests {
			// "rootMarkers": [] only turns off the lookup for files without a folder.
			noLookup := tt.shared
			if len(tt.folders) == 0 {
				noLookup = slices.Repeat(roots{tt.files[0]}, len(tt.files))
			}
			for _, mode := range []struct {
				name    string
				share   *bool
				markers []string
				want    roots
			}{
				{"default", nil, nil, tt.shared},
				{"share on", boolPtr(true), nil, tt.shared},
				{"share off", boolPtr(false), nil, tt.perFolder},
				{"rootMarkers", nil, []string{lang.marker}, tt.markers},
				{"rootMarkers, share off", boolPtr(false), []string{lang.marker}, tt.markers},
				{"empty rootMarkers", nil, []string{}, noLookup},
			} {
				t.Run(lang.name+"/"+tt.name+"/"+mode.name, func(t *testing.T) {
					var folders []string
					for _, f := range tt.folders {
						folders = append(folders, filepath.Join(dir, f))
					}
					a := &App{
						Workspace: workspace.New(folders),
						LspManager: lsp.NewManager(&config.LSPSettings{
							ShareServers: mode.share,
							Servers: map[string]config.LSPServerConfig{
								lang.name: {Command: []string{lang.command}, RootMarkers: mode.markers},
							},
						}),
					}
					var got roots
					for _, f := range tt.files {
						root, err := filepath.Rel(dir, a.lspWorkDirForServer(filepath.Join(dir, f, "file"), lang.name))
						requireNoError(t, err)
						got = append(got, filepath.ToSlash(root))
					}
					if !slices.Equal(got, mode.want) {
						t.Errorf("roots = %v, want %v", got, mode.want)
					}
				})
			}
		}
	}
}

func TestLSPRootPrefersGoWork(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for _, module := range []string{a, b} {
		requireNoError(t, os.Mkdir(module, 0o755))
		requireNoError(t, os.WriteFile(filepath.Join(module, "go.mod"), nil, 0o644))
	}
	requireNoError(t, os.WriteFile(filepath.Join(dir, "go.work"), nil, 0o644))
	for _, tt := range []struct {
		name    string
		folders []string
		markers []string
		want    string
	}{
		{"no folder", nil, nil, dir},
		{"side by side with rootMarkers", []string{a, b}, []string{"go.work", "go.mod"}, dir},
		{"side by side", []string{a, b}, nil, a},
	} {
		app := &App{
			Workspace: workspace.New(tt.folders),
			LspManager: lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
				"go": {Command: []string{"gopls"}, RootMarkers: tt.markers},
			}}),
		}
		for _, module := range []string{a, b} {
			if got := app.lspWorkDirForServer(filepath.Join(module, "x.go"), "go"); got != tt.want {
				t.Errorf("%s: %s root = %q, want %q", tt.name, module, got, tt.want)
			}
		}
	}
}

func TestRoslynKeepsOneServerPerFolder(t *testing.T) {
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one"), filepath.Join(dir, "two")
	a := &App{
		Workspace: workspace.New([]string{one, two}),
		LspManager: lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
			"csharp": {Command: []string{"roslyn-language-server", "--stdio"}},
		}}),
	}
	for _, folder := range []string{one, two} {
		if got := a.lspWorkDirForServer(filepath.Join(folder, "Program.cs"), "csharp"); got != folder {
			t.Errorf("root = %q, want %q", got, folder)
		}
	}
}
