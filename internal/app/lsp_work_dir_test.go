package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
)

func lspWorkDirApp(t *testing.T, markers []string) (*App, string, string) {
	t.Helper()
	workspaceDir := t.TempDir()
	project := filepath.Join(workspaceDir, "project")
	src := filepath.Join(project, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "App.csproj"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{
		Settings:  &config.Settings{},
		Workspace: workspace.New([]string{workspaceDir}),
		LspManager: lsp.NewManager(&config.LSPSettings{
			Servers: map[string]config.LSPServerConfig{
				"csharp": {
					Command:     []string{"roslyn-language-server", "--stdio"},
					Languages:   map[string]string{".cs": "csharp"},
					RootMarkers: markers,
				},
			},
		}),
	}
	return a, workspaceDir, filepath.Join(src, "Program.cs")
}

func TestLSPWorkDirUsesRootMarkers(t *testing.T) {
	a, workspaceDir, file := lspWorkDirApp(t, []string{"*.csproj"})

	if got := a.lspWorkDirFor(file, "csharp"); got != filepath.Join(workspaceDir, "project") {
		t.Errorf("workDir = %q, want project root", got)
	}
}

func TestLSPWorkDirFallsBackWithoutRootMarkers(t *testing.T) {
	a, workspaceDir, file := lspWorkDirApp(t, nil)

	if got := a.lspWorkDirFor(file, "csharp"); got != workspaceDir {
		t.Errorf("workDir = %q, want workspace folder %q", got, workspaceDir)
	}
}

func TestLSPWorkDirSeesNewMarkerWithoutWatcher(t *testing.T) {
	a, workspaceDir, file := lspWorkDirApp(t, []string{"*.csproj"})
	project := filepath.Join(workspaceDir, "project")
	if err := os.Remove(filepath.Join(project, "App.csproj")); err != nil {
		t.Fatal(err)
	}
	if got := a.lspWorkDirFor(file, "csharp"); got != workspaceDir {
		t.Fatalf("workDir = %q, want fallback %q", got, workspaceDir)
	}

	if err := os.WriteFile(filepath.Join(project, "App.csproj"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.lspWorkDirFor(file, "csharp"); got != project {
		t.Fatalf("workDir = %q, want the newly created project root %q", got, project)
	}
}

func TestLSPWorkDirSeparatesProjectRoots(t *testing.T) {
	workspaceDir := t.TempDir()
	var files []string
	for _, name := range []string{"one", "two"} {
		project := filepath.Join(workspaceDir, name)
		src := filepath.Join(project, "src")
		if err := os.MkdirAll(src, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, "App.sln"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, filepath.Join(src, "Program.cs"))
	}
	a := &App{
		Settings:  &config.Settings{},
		Workspace: workspace.New([]string{workspaceDir}),
		LspManager: lsp.NewManager(&config.LSPSettings{
			Servers: map[string]config.LSPServerConfig{
				"csharp": {
					Command:     []string{"roslyn-language-server", "--stdio"},
					Languages:   map[string]string{".cs": "csharp"},
					RootMarkers: []string{"*.sln"},
				},
			},
		}),
	}

	for i, name := range []string{"one", "two"} {
		want := filepath.Join(workspaceDir, name)
		if got := a.lspWorkDirFor(files[i], "csharp"); got != want {
			t.Errorf("workDir for %s = %q, want its own project root %q", files[i], got, want)
		}
	}
}

func TestLSPDocumentKeepsRootItWasOpenedOn(t *testing.T) {
	t.Setenv(fakePullServerEnv, "intrafile")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := buildTestApp(t, config.DefaultSettings())
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{exe}, Languages: map[string]string{".go": "go"}, RootMarkers: []string{"go.mod"}},
	}})
	t.Cleanup(a.LspManager.Shutdown)

	project := filepath.Join(t.TempDir(), "project")
	src := filepath.Join(project, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "go.mod"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, "a.go")
	if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.NotifyLSPOpen(path, "go", []string{"package a", ""})
	if got := a.lspWorkDirFor(path, "go"); got != project {
		t.Fatalf("workDir = %q, want the root it was opened on %q", got, project)
	}

	// A nearer marker appears: the open document must stay on the client that
	// received its didOpen rather than move to the new root's client.
	if err := os.WriteFile(filepath.Join(src, "go.mod"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.lspWorkDirFor(path, "go"); got != project {
		t.Fatalf("open document moved to %q after a nearer marker appeared, want %q", got, project)
	}

	// Closing it releases the pin, so the next open resolves the nearer root.
	a.NotifyLSPClose(path, "go")
	if got := a.lspWorkDirFor(path, "go"); got != src {
		t.Fatalf("workDir after close = %q, want the nearer root %q", got, src)
	}
}

func TestNotifyLSPCloseReleasesPinWhileLSPDisabled(t *testing.T) {
	a, workspaceDir, file := lspWorkDirApp(t, []string{"*.csproj"})
	disabled := false
	a.Settings.LSP.Enabled = &disabled
	setTestLSPDocument(a, file, "csharp", &lspDocument{root: filepath.Join(workspaceDir, "project")})

	a.NotifyLSPClose(file, "csharp")

	if d := a.lspDocs.target(file, "csharp"); d.doc != nil {
		t.Errorf("pin = %q after close with LSP disabled, want released", d.root)
	}
}

func TestLSPRestartRerootsOpenDocuments(t *testing.T) {
	t.Setenv(fakePullServerEnv, "intrafile")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := buildTestApp(t, config.DefaultSettings())
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{exe}, Languages: map[string]string{".go": "go"}, RootMarkers: []string{"go.mod"}},
	}})
	sim := term.NewSimScreen()
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	a.Screen = term.NewTcellScreenFrom(sim)
	t.Cleanup(func() {
		a.LspManager.Shutdown()
		a.CloseTasks()
		a.Repository.Close()
		a.EditorGroup.CloseAllTabs()
		sim.Fini()
	})

	project := filepath.Join(t.TempDir(), "project")
	src := filepath.Join(project, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "go.mod"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, "a.go")
	if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.NotifyLSPOpen(path, "go", []string{"package a", ""})
	if got := a.lspWorkDirFor(path, "go"); got != project {
		t.Fatalf("workDir = %q, want %q", got, project)
	}

	// The marker appears without a watcher event; an explicit restart is the
	// documented way to re-root already open documents.
	if err := os.WriteFile(filepath.Join(src, "go.mod"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a.handleLSPServerStopped(&LSPServerStopped{Server: "go", WorkDir: project})
	reopened := a.lspDocs.target(path, "go").sent
	select {
	case <-reopened:
	case <-time.After(5 * time.Second):
		t.Fatal("document never reopened")
	}

	if got := a.lspWorkDirFor(path, "go"); got != src {
		t.Fatalf("workDir after restart = %q, want the nearer root %q", got, src)
	}
	if client := a.LspManager.ReadyClient("go", src); client == nil {
		t.Fatal("reopened document has no client for its new root")
	}
}

func TestLSPWorkDirFollowsRootMarkerSettings(t *testing.T) {
	workspaceDir := t.TempDir()
	project := filepath.Join(workspaceDir, "project")
	src := filepath.Join(project, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "App.csproj"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(src, "Program.cs")

	settings := config.DefaultSettings()
	settings.LSP.Servers = map[string]config.LSPServerConfig{
		"csharp": {
			Command:     []string{"roslyn-language-server", "--stdio"},
			Languages:   map[string]string{".cs": "csharp"},
			RootMarkers: []string{"*.csproj"},
		},
	}
	a := buildTestApp(t, settings)
	a.Workspace = workspace.New([]string{workspaceDir})
	a.LspManager = lsp.NewManager(&a.Settings.LSP)
	a.ApplySettings(settings)

	if got := a.lspWorkDirForServer(file, "csharp"); got != project {
		t.Fatalf("workDir = %q, want project root %q", got, project)
	}

	changed := settings
	changed.LSP.Servers = map[string]config.LSPServerConfig{
		"csharp": {
			Command:   []string{"roslyn-language-server", "--stdio"},
			Languages: map[string]string{".cs": "csharp"},
		},
	}
	a.ApplySettings(changed)

	if got := a.lspWorkDirForServer(file, "csharp"); got != workspaceDir {
		t.Fatalf("workDir = %q, want workspace folder %q after markers were removed", got, workspaceDir)
	}
}

func TestLSPBuiltInProjectRoots(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "project")
	file := filepath.Join(project, "src", "main.py")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "pyproject.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "tsconfig.json"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		command string
		markers []string
		want    string
	}{
		{"pyright-langserver", nil, project},
		{"typescript-language-server", nil, project},
		{"svelteserver.cmd", nil, project},
		{"pyright-langserver", []string{}, dir},
		{"pyright-langserver", []string{"custom.marker"}, dir},
		{"other-server", nil, dir},
	} {
		a := &App{Workspace: workspace.New(nil), LspManager: lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
			"custom": {Command: []string{tt.command, "--stdio"}, RootMarkers: tt.markers},
		}})}
		if got := a.resolveLSPRoot(file, "custom", dir); got != tt.want {
			t.Errorf("%s markers %v: root = %q, want %q", tt.command, tt.markers, got, tt.want)
		}
	}
}

func TestBuiltInRootMarkersForExistingCommands(t *testing.T) {
	for _, tt := range []struct {
		command, marker string
	}{
		{"gopls", "go.work"},
		{"rust-analyzer", "Cargo.toml"},
		{"jdtls", "settings.gradle"},
		{"jdtls", "build.gradle.kts"},
		{"kotlin-language-server", "settings.gradle.kts"},
		{"kotlin-language-server", "build.gradle"},
		{"ruff", ".ruff.toml"},
		{"tsc", "tsconfig.json"},
		{"vue-language-server", "package.json"},
		{"phpactor", "composer.json"},
		{"ruby-lsp", "example.gemspec"},
		{"lua-language-server", ".luarc.jsonc"},
		{"dart", "pubspec.yaml"},
		{"elixir-ls", "mix.exs"},
		{"haskell-language-server-wrapper", "example.cabal"},
		{"zls", "build.zig.zon"},
	} {
		t.Run(tt.command+"/"+tt.marker, func(t *testing.T) {
			project := t.TempDir()
			src := filepath.Join(project, "src")
			if err := os.Mkdir(src, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(project, tt.marker), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			a := &App{Workspace: workspace.New(nil), LspManager: lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
				"custom": {Command: []string{tt.command}},
			}})}
			if got := a.resolveLSPRoot(filepath.Join(src, "main"), "custom", src); got != project {
				t.Errorf("root = %q, want %q for %s", got, project, tt.marker)
			}
		})
	}
}

func TestLSPOpenFolderIgnoresBuiltInRootMarkers(t *testing.T) {
	outer := t.TempDir()
	folder := filepath.Join(outer, "repo")
	inside := filepath.Join(folder, "packages", "a", "index.ts")
	outside := filepath.Join(outer, "dependency", "index.ts")
	for _, file := range []string{inside, outside} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(file), "tsconfig.json"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		file    string
		markers []string
		want    string
	}{
		{inside, nil, folder},
		{outside, nil, folder},
		{inside, []string{"tsconfig.json"}, filepath.Dir(inside)},
	} {
		a := &App{
			Workspace: workspace.New([]string{folder}),
			LspManager: lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
				"typescript": {Command: []string{"typescript-language-server", "--stdio"}, RootMarkers: tt.markers},
			}}),
		}
		if got := a.lspWorkDirForServer(tt.file, "typescript"); got != tt.want {
			t.Errorf("%s markers %v: root = %q, want %q", tt.file, tt.markers, got, tt.want)
		}
	}
}
