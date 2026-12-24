package app

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/workspace"

	"github.com/gdamore/tcell/v3"
)

// fakeIdleTimers replaces lspAfterFunc so a test decides when idle periods end.
func fakeIdleTimers(t *testing.T) *[]func() {
	t.Helper()
	var timers []func()
	previous := lspAfterFunc
	lspAfterFunc = func(_ time.Duration, f func()) { timers = append(timers, f) }
	t.Cleanup(func() { lspAfterFunc = previous })
	return &timers
}

func idleRootApp(t *testing.T) (*App, *term.SimScreen, string, []string) {
	t.Helper()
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
		sim.Fini()
	})

	project := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "go.mod"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, name := range []string{"a.go", "b.go"} {
		path := filepath.Join(project, name)
		if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		requireNoError(t, a.EditorGroup.OpenFile(path))
		a.NotifyLSPOpen(path, "go", []string{"package a", ""})
		waitDocumentSent(t, a, path)
		paths = append(paths, path)
	}
	return a, sim, project, paths
}

func waitRootStopped(t *testing.T, sim *term.SimScreen) *LSPRootStopped {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-sim.EventQ():
			if interrupt, ok := ev.(*tcell.EventInterrupt); ok {
				if stopped, ok := interrupt.Data().(*LSPRootStopped); ok {
					return stopped
				}
			}
		case <-deadline:
			t.Fatal("idle root server never stopped")
			return nil
		}
	}
}

func TestIdleStopUsesFiveMinuteDefault(t *testing.T) {
	var got time.Duration
	previous := lspAfterFunc
	lspAfterFunc = func(d time.Duration, _ func()) { got = d }
	t.Cleanup(func() { lspAfterFunc = previous })

	a := &App{}
	a.scheduleLSPIdleStop("go", "/project")
	if got != 5*time.Minute {
		t.Fatalf("idle stop scheduled after %v, want the 5m default", got)
	}
}

func TestPerServerIdleTimeoutOverridesDefault(t *testing.T) {
	a := &App{LspManager: lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go":     {IdleTimeout: 600_000},
		"zero":   {IdleTimeout: 0},
		"neg":    {IdleTimeout: -1},
		"broken": {IdleTimeout: 250},
	}})}
	t.Cleanup(func() { a.LspManager.Shutdown() })

	if got := a.lspIdleTimeoutFor("go"); got != 10*time.Minute {
		t.Fatalf("configured idleTimeout = %v, want 10m", got)
	}
	if got := a.lspIdleTimeoutFor("broken"); got != 250*time.Millisecond {
		t.Fatalf("sub-second idleTimeout = %v, want 250ms", got)
	}
	for _, server := range []string{"zero", "neg", "missing"} {
		if got := a.lspIdleTimeoutFor(server); got != lspIdleTimeout {
			t.Fatalf("idleTimeout for %q = %v, want default %v", server, got, lspIdleTimeout)
		}
	}
	if strconv.IntSize == 64 {
		var overflowMS int64 = (1<<63-1)/int64(time.Millisecond) + 1
		huge := &App{LspManager: lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
			"go": {IdleTimeout: int(overflowMS)},
		}})}
		t.Cleanup(func() { huge.LspManager.Shutdown() })
		if got := huge.lspIdleTimeoutFor("go"); got != lspIdleTimeout {
			t.Fatalf("overflowing idleTimeout = %v, want default %v", got, lspIdleTimeout)
		}
	}

	var got time.Duration
	previous := lspAfterFunc
	lspAfterFunc = func(d time.Duration, _ func()) { got = d }
	t.Cleanup(func() { lspAfterFunc = previous })
	a.scheduleLSPIdleStop("go", "/project")
	if got != 10*time.Minute {
		t.Fatalf("idle stop scheduled after %v, want per-server 10m", got)
	}
}

func TestIdleRootServerStopsAfterLastDocumentCloses(t *testing.T) {
	timers := fakeIdleTimers(t)
	a, sim, project, paths := idleRootApp(t)

	a.NotifyLSPClose(paths[0], "go")
	if len(*timers) != 0 {
		t.Fatal("idle stop scheduled while a document of its root was still open")
	}

	a.NotifyLSPClose(paths[1], "go")
	(*timers)[0]()
	stopped := waitRootStopped(t, sim)
	if stopped.Server != "go" || stopped.Root != project {
		t.Fatalf("stopped %+v, want go at %q", stopped, project)
	}
	if a.LspManager.ReadyClient("go", project) != nil {
		t.Fatal("idle server is still registered")
	}
	if a.LspManager.State("go") != lsp.ServerStopped {
		t.Fatalf("state = %v, want stopped", a.LspManager.State("go"))
	}
}

func TestOnlyLatestIdlePeriodStopsServer(t *testing.T) {
	timers := fakeIdleTimers(t)
	a, sim, project, paths := idleRootApp(t)
	client := a.LspManager.ReadyClient("go", project)

	for _, path := range paths {
		a.NotifyLSPClose(path, "go")
	}
	a.NotifyLSPOpen(paths[0], "go", []string{"package a", ""})
	waitDocumentSent(t, a, paths[0])
	a.NotifyLSPClose(paths[0], "go")
	if len(*timers) != 2 {
		t.Fatalf("idle periods = %d, want 2", len(*timers))
	}

	// The first period's timer fires late, after the reopen and close.
	(*timers)[0]()
	if got := a.LspManager.ReadyClient("go", project); got != client {
		t.Fatal("a timer from an earlier idle period stopped the server")
	}

	(*timers)[1]()
	if stopped := waitRootStopped(t, sim); stopped.Root != project {
		t.Fatalf("stopped %+v, want root %q", stopped, project)
	}
}

func TestStoppedRootClearsItsDiagnostics(t *testing.T) {
	a, pulled := missingGoServerApp(t)
	kept := filepath.Join(t.TempDir(), "kept.go")
	cleared := filepath.Join(t.TempDir(), "cleared.go")
	diag := []lsp.Diagnostic{{Message: "unused"}}
	a.applyLSPDiagnostics(&DiagnosticsResult{Server: "go", Path: cleared, Root: "/old", Diagnostics: diag})
	a.applyLSPDiagnostics(&DiagnosticsResult{Server: "go", Path: kept, Root: "/other", Diagnostics: diag})
	setTestLSPDocument(a, pulled, "go", &lspDocument{version: 1, root: "/old"})
	key := a.lspDocs.target(pulled, "go").pullKey()
	if !a.pulls.set("go", key, pulledDiagnostics{diags: diag, replace: true, root: "/old"}) {
		t.Fatal("pulled diagnostics were not applied")
	}

	a.handleLSPRootStopped(&LSPRootStopped{Server: "go", Root: "/old"})

	push, pull := lspDiagnosticsSource("go"), lspPullDiagnosticsSource("go")
	if got := a.EditorGroup.DiagnosticsForSource(push, cleared); len(got) != 0 {
		t.Errorf("stopped root's pushed diagnostics = %v, want cleared", got)
	}
	if got := a.EditorGroup.DiagnosticsForSource(pull, pulled); len(got) != 0 {
		t.Errorf("stopped root's pulled diagnostics = %v, want cleared", got)
	}
	if got := a.EditorGroup.DiagnosticsForSource(push, kept); len(got) != 1 {
		t.Errorf("other root's diagnostics = %v, want kept", got)
	}
}

func TestIdleStopSparesServerReservedForAnOpeningDocument(t *testing.T) {
	timers := fakeIdleTimers(t)
	t.Setenv(fakePullServerEnv, "intrafile")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{Workspace: workspace.New(nil), LspManager: lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{exe}},
	}})}
	t.Cleanup(a.LspManager.Shutdown)
	first, second := t.TempDir(), t.TempDir()
	client, err := a.LspManager.ClientForLanguage("go", a.lspWorkDirForServer(filepath.Join(first, "a.go"), "go"))
	if err != nil {
		t.Fatal(err)
	}
	a.scheduleLSPIdleStop("go", first)

	root := a.lspDocs.reserveRoot(a, lspDocumentKey{path: filepath.Join(second, "b.go"), server: "go"})
	(*timers)[0]()
	if root != first || !a.LspManager.IsCurrentClient("go", first, client) {
		t.Fatalf("root = %q, want the running server at %q", root, first)
	}
}
