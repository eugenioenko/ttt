package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func multiDiagnosticApp(t *testing.T) (*App, string, string) {
	t.Helper()
	t.Setenv(fakePullServerEnv, "intrafile")
	exe, err := os.Executable()
	requireNoError(t, err)
	a := buildTestApp(t, config.DefaultSettings())
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	requireNoError(t, os.Mkdir(src, 0o755))
	requireNoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), nil, 0o644))
	langs := map[string]string{".go": "go"}
	a.Settings.LSP.Servers = map[string]config.LSPServerConfig{
		"go":   {Command: []string{exe}, Languages: langs, RootMarkers: []string{"go.mod"}},
		"lint": {Command: []string{exe}, Languages: langs, Order: 1},
	}
	a.LspManager = lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(a.LspManager.Shutdown)
	t.Cleanup(a.CloseTasks)
	open := func(name string) string {
		path := filepath.Join(src, name)
		requireNoError(t, os.WriteFile(path, []byte("package a"), 0o644))
		requireNoError(t, a.EditorGroup.OpenFile(path))
		requireNoError(t, a.EditorGroup.OpenFile(path))
		a.NotifyLSPOpen(path, "go", []string{"package a"})
		return path
	}
	background := open("b.go")
	return a, open("a.go"), background
}

func TestMultiLSPDiagnosticPull(t *testing.T) {
	a, active, background := multiDiagnosticApp(t)
	drain := queueTaskDelivery(t, a)
	check := func(server, path, want string) {
		t.Helper()
		got := a.EditorGroup.DiagnosticsForSource(lspPullDiagnosticsSource(server), path)
		if len(got) != 1 || got[0].Message != want {
			t.Fatalf("%s diagnostics for %s = %v, want %s", server, path, got, want)
		}
	}
	a.ScheduleDiagnosticPull(true)
	drain()
	for _, server := range []string{"go", "lint"} {
		check(server, active, "a.go#1")
		check(server, background, "b.go#1")
	}
	if len(a.Problems.Items) != 4 || len(a.EditorGroup.Editor.Diagnostics) != 2 {
		t.Fatalf("problems = %v, active = %v", a.Problems.Items, a.EditorGroup.Editor.Diagnostics)
	}
	a.pulls.refresh("lint")
	drain()
	check("lint", active, "a.go#2")
	check("lint", background, "b.go#2")
	check("go", active, "a.go#1")
	check("go", background, "b.go#1")
	a.NotifyLSPChange(active, "go", []string{"package b"})
	a.ScheduleDiagnosticPull(true)
	drain()
	check("lint", active, "a.go#3")
	check("go", active, "a.go#2")
	check("go", background, "b.go#1")
	check("lint", background, "b.go#2")
}

func TestMultiLSPDiagnosticSources(t *testing.T) {
	a, path, _ := multiDiagnosticApp(t)
	a.ScheduleDiagnosticPull(true)
	primary := a.lspDocs.target(path, "go")
	lint := a.lspDocs.target(path, "lint")
	push := func(d lspDocumentTarget, message string) {
		res := &DiagnosticsResult{Server: d.Server, Path: path, Root: d.root, doc: d.doc, Version: &d.version}
		if message != "" {
			res.Diagnostics = []lsp.Diagnostic{{Message: message}}
		}
		a.applyLSPDiagnostics(res)
	}
	push(primary, "compile error")
	push(lint, "lint warning")
	a.EditorGroup.SetDiagnosticsSource("plugin:test", path, []ui.Diagnostic{{Message: "plugin"}})
	check := func(n int) {
		t.Helper()
		if got := a.EditorGroup.Editor.Diagnostics; len(got) != n {
			t.Fatalf("active diagnostics = %v, want %d", got, n)
		}
	}
	check(5)
	push(lint, "")
	check(4)
	push(lint, "lint warning")
	a.LspManager.Stop("lint")
	a.handleLSPRootStopped(&LSPRootStopped{Server: "lint", Root: lint.root})
	check(3)
	if got := a.EditorGroup.DiagnosticsForSource(lspDiagnosticsSource("go"), path); len(got) != 1 || got[0].Message != "compile error" {
		t.Fatalf("lost primary diagnostics: %v", got)
	}
	a.NotifyLSPClose(path, "go")
	check(1)
	if got := a.EditorGroup.Editor.Diagnostics[0].Message; got != "plugin" {
		t.Fatalf("remaining diagnostic = %q", got)
	}
}

func TestMultiLSPDiagnosticsRejectStaleResults(t *testing.T) {
	a, path, _ := multiDiagnosticApp(t)
	a.ScheduleDiagnosticPull(true)
	old := a.lspDocs.target(path, "lint")
	a.NotifyLSPClose(path, "go")
	a.NotifyLSPOpen(path, "go", []string{"package a"})
	fresh := a.lspDocs.target(path, "lint")
	diags := []lsp.Diagnostic{{Message: "stale"}}
	a.applyLSPDiagnostics(&DiagnosticsResult{Server: "lint", Path: path, Root: old.root, doc: old.doc, Diagnostics: diags})
	if a.pulls.set("lint", old.pullKey(), pulledDiagnostics{replace: true, root: old.root, diags: diags}) {
		t.Fatal("applied a pull from a previous open")
	}
	a.NotifyLSPChange(path, "go", []string{"package b"})
	if a.pulls.set("lint", fresh.pullKey(), pulledDiagnostics{replace: true, root: fresh.root, diags: diags}) {
		t.Fatal("applied a pull from a previous version")
	}
	a.applyLSPDiagnostics(&DiagnosticsResult{Server: "lint", Path: path, Root: fresh.root, doc: fresh.doc, Version: &fresh.version, Diagnostics: diags})
	if got := a.EditorGroup.Editor.Diagnostics; len(got) != 0 {
		t.Fatalf("applied stale diagnostics: %v", got)
	}
	a.ScheduleDiagnosticPull(true)
	if got := a.EditorGroup.Editor.Diagnostics; len(got) != 2 {
		t.Fatalf("missing new diagnostics: %v", got)
	}
}

func TestDelayedWorkspaceDiagnosticsAfterProviderStop(t *testing.T) {
	a, active, _ := multiDiagnosticApp(t)
	a.ScheduleDiagnosticPull(true)
	root := a.lspDocs.target(active, "lint").root
	path := filepath.Join(root, "unopened.go")
	report := &DiagnosticsResult{
		Server: "lint", Root: root, Path: path, client: a.LspManager.ReadyClient("lint", root),
		Diagnostics: []lsp.Diagnostic{{Message: "workspace warning"}},
	}
	source := lspDiagnosticsSource("lint")
	a.applyLSPDiagnostics(report)
	if len(a.EditorGroup.DiagnosticsForSource(source, path)) != 1 {
		t.Fatal("live provider's workspace diagnostics missing")
	}
	a.LspManager.Stop("lint")
	a.handleLSPRootStopped(&LSPRootStopped{Server: "lint", Root: root})
	replacement, err := a.LspManager.ClientForLanguage("lint", root)
	requireNoError(t, err)
	a.applyLSPDiagnostics(report)
	if got := a.EditorGroup.DiagnosticsForSource(source, path); len(got) != 0 {
		t.Fatalf("delayed diagnostics from replaced client applied: %v", got)
	}

	report.client = replacement
	a.applyLSPDiagnostics(report)
	target := a.lspDocs.target(active, "lint")
	if !a.pulls.set("lint", target.pullKey(), pulledDiagnostics{
		client: replacement, root: root, replace: true, diags: report.Diagnostics,
	}) {
		t.Fatal("missing pull from replacement")
	}
	a.handleLSPRootStopped(&LSPRootStopped{Server: "lint", Root: root})
	if len(a.EditorGroup.DiagnosticsForSource(source, path)) != 1 ||
		len(a.EditorGroup.DiagnosticsForSource(lspPullDiagnosticsSource("lint"), active)) != 1 {
		t.Fatal("delayed cleanup cleared replacement diagnostics")
	}
}

func TestMultiLSPStopCancelsOnlyItsOwnPulls(t *testing.T) {
	a, active, background := multiDiagnosticApp(t)
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.initTaskDelivery(term.NewTcellScreenFrom(sim))
	next := func() func() { return syncFailureEvent(t, sim).(*taskDelivery).run }
	a.ScheduleDiagnosticPull(true)
	a.pulls.pullOpenDocuments("lint", active, true)
	first, second, third := next(), next(), next()
	a.pulls.stopServer("lint")
	first()
	second()
	third()
	next()()
	for _, path := range []string{active, background} {
		if got := a.EditorGroup.DiagnosticsForSource(lspPullDiagnosticsSource("lint"), path); len(got) != 0 {
			t.Fatalf("stopped server published diagnostics for %s: %v", path, got)
		}
		if got := a.EditorGroup.DiagnosticsForSource(lspPullDiagnosticsSource("go"), path); len(got) != 1 || got[0].Message != filepath.Base(path)+"#1" {
			t.Fatalf("other server lost diagnostics for %s: %v", path, got)
		}
	}
}

func TestEnablingLSPPullsDiagnostics(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	a, active, background := multiDiagnosticApp(t)
	drain := queueTaskDelivery(t, a)
	count := func(path string) int {
		return len(a.EditorGroup.DiagnosticsForSource(lspPullDiagnosticsSource("lint"), path))
	}
	a.ScheduleDiagnosticPull(true)
	drain()
	a.ToggleLSP()
	drain()
	if count(active) != 0 || count(background) != 0 {
		t.Fatal("diagnostics remain after disabling LSP")
	}
	a.ToggleLSP()
	drain()
	if count(active) != 1 || count(background) != 1 {
		t.Fatalf("diagnostics after enabling LSP: active %d, background %d, want 1 each", count(active), count(background))
	}
}
