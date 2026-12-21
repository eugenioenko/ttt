package app

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

type fakeSyncEntry struct {
	Method string
	URI    string
}

func fakeSyncEntries(t *testing.T, path string) []fakeSyncEntry {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var entries []fakeSyncEntry
	for line := range strings.SplitSeq(string(data), "\n") {
		if line == "" {
			continue
		}
		var msg struct {
			Method string
			Params struct {
				TextDocument struct {
					URI string
				}
			}
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, fakeSyncEntry{msg.Method, msg.Params.TextDocument.URI})
	}
	return entries
}

// waitFakeSyncURI waits until the fake server has logged a sync message for
// the file, then returns everything logged so far.
func waitFakeSyncURI(t *testing.T, logPath, want string) []fakeSyncEntry {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		entries := fakeSyncEntries(t, logPath)
		for _, e := range entries {
			if strings.Contains(e.URI, want) {
				return entries
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake server never logged a sync for %s; got %v", want, entries)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// excludedLSPApp mirrors the Excludes wiring App.Init does on the real manager.
func excludedLSPApp(t *testing.T) (*App, string) {
	t.Helper()
	t.Setenv(fakePullServerEnv, "intrafile")
	logPath := filepath.Join(t.TempDir(), "sync.jsonl")
	t.Setenv(fakePullSyncLogEnv, logPath)
	a := prepareListenTestApp(t)
	a.initTaskDelivery(a.Screen)
	t.Cleanup(a.CloseTasks)
	exe, err := os.Executable()
	requireNoError(t, err)
	a.Settings.LSP = config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"yaml": {Command: []string{exe}, Languages: map[string]string{".yaml": "yaml"}, Ignore: []string{"charts/**"}},
	}}
	m := lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(m.Shutdown)
	a.LspManager = m
	a.publishLSPExclusions()
	m.Excludes = a.lspExcluded
	return a, logPath
}

func waitFakeSyncCount(t *testing.T, logPath, method, want string, count int) []fakeSyncEntry {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		entries := fakeSyncEntries(t, logPath)
		seen := 0
		for _, e := range entries {
			if e.Method == method && strings.Contains(e.URI, want) {
				seen++
			}
		}
		if seen >= count {
			return entries
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake server logged %s for %s %d times, want %d; got %v", method, want, seen, count, entries)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestExcludedFileSkipsLSPAndToast(t *testing.T) {
	a, logPath := excludedLSPApp(t)
	dir := t.TempDir()
	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions()
	ok := filepath.Join(dir, "ok.yaml")
	excluded := filepath.Join(dir, "charts", "values.yaml")
	py := filepath.Join(dir, "notes.py")
	requireNoError(t, os.MkdirAll(filepath.Dir(excluded), 0o755))
	for _, path := range []string{ok, excluded, py} {
		requireNoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o644))
	}

	requireNoError(t, a.EditorGroup.OpenFile(ok))
	a.NotifyLSPOpen(ok, "YAML", []string{"a: 1"})
	waitFakeSyncURI(t, logPath, "ok.yaml")

	requireNoError(t, a.EditorGroup.OpenFile(excluded))
	a.NotifyLSPOpen(excluded, "YAML", []string{"a: 1"})
	for _, e := range fakeSyncEntries(t, logPath) {
		if strings.Contains(e.URI, "values.yaml") {
			t.Fatalf("excluded file was sent to the LSP: %v", e)
		}
	}
	if a.Root.Toast != nil {
		t.Fatal("excluded file triggered a language-tools toast")
	}

	// A file with no configured server still gets the suggestion toast, so
	// the suppression above is what keeps the excluded file quiet.
	requireNoError(t, a.EditorGroup.OpenFile(py))
	a.NotifyLSPOpen(py, "Python", []string{"print(1)"})
	if a.Root.Toast == nil {
		t.Fatal("expected a language-tools suggestion for notes.py")
	}
}

func TestUnrelatedServerIgnoreDoesNotSuppressSuggestion(t *testing.T) {
	a, _ := excludedLSPApp(t)
	dir := t.TempDir()
	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions()
	path := filepath.Join(dir, "charts", "notes.py")
	requireNoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	requireNoError(t, os.WriteFile(path, []byte("print(1)\n"), 0o644))

	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.NotifyLSPOpen(path, "Python", []string{"print(1)"})
	if a.Root.Toast == nil {
		t.Fatal("an unrelated server's ignore pattern suppressed the suggestion")
	}
}

func TestGlobalIgnoreSuppressesSuggestionWithoutServers(t *testing.T) {
	a := prepareListenTestApp(t)
	a.initTaskDelivery(a.Screen)
	t.Cleanup(a.CloseTasks)
	a.Settings.LSP = config.LSPSettings{
		Ignore:  []string{"charts/**"},
		Servers: map[string]config.LSPServerConfig{},
	}
	m := lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(m.Shutdown)
	a.LspManager = m
	m.Excludes = a.lspExcluded
	dir := t.TempDir()
	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions()
	path := filepath.Join(dir, "charts", "values.yaml")
	requireNoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	requireNoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o644))

	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.NotifyLSPOpen(path, "YAML", []string{"a: 1"})
	if a.Root.Toast != nil {
		t.Fatal("a global ignore pattern must suppress the suggestion without servers")
	}
}

func globalIgnoreLSPApp(t *testing.T) (*App, string, string) {
	t.Helper()
	t.Setenv(fakePullServerEnv, "intrafile")
	logPath := filepath.Join(t.TempDir(), "sync.jsonl")
	t.Setenv(fakePullSyncLogEnv, logPath)
	a := prepareListenTestApp(t)
	a.initTaskDelivery(a.Screen)
	t.Cleanup(a.CloseTasks)
	exe, err := os.Executable()
	requireNoError(t, err)
	a.Settings.LSP = config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"yaml": {
			Command:   []string{exe},
			Languages: map[string]string{".yaml": "yaml"},
		},
	}}
	m := lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(m.Shutdown)
	a.LspManager = m
	m.Excludes = a.lspExcluded
	dir := t.TempDir()
	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions()
	a.appliedSettings = *a.Settings
	a.appliedSettings.LSP.Servers = maps.Clone(a.Settings.LSP.Servers)
	a.appliedSettings.LSP.Ignore = slices.Clone(a.Settings.LSP.Ignore)
	return a, dir, logPath
}

func TestServerIgnoreSuppressesSuggestionForAnyServerName(t *testing.T) {
	a, _ := excludedLSPApp(t)
	a.Settings.LSP.Servers["custom"] = a.Settings.LSP.Servers["yaml"]
	delete(a.Settings.LSP.Servers, "yaml")
	dir := t.TempDir()
	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions()
	path := filepath.Join(dir, "charts", "values.yaml")
	requireNoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	requireNoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o644))

	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.NotifyLSPOpen(path, "YAML", []string{"a: 1"})
	if a.Root.Toast != nil {
		t.Fatal("a file its own server ignores triggered a language-tools suggestion")
	}
}

func TestApplySettingsRestartsServersWhenGlobalIgnoreChanges(t *testing.T) {
	a, dir, logPath := globalIgnoreLSPApp(t)
	a.EditorGroup.PreviewTabs = false
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	kept, ignored := filepath.Join(dir, "kept.yaml"), filepath.Join(dir, "charts", "values.yaml")
	requireNoError(t, os.MkdirAll(filepath.Dir(ignored), 0o755))
	source := lspDiagnosticsSource("yaml")
	for _, path := range []string{kept, ignored} {
		requireNoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o644))
		requireNoError(t, a.EditorGroup.OpenFile(path))
		a.NotifyLSPOpen(path, "YAML", []string{"a: 1"})
		waitFakeSyncCount(t, logPath, "textDocument/didOpen", filepath.Base(path), 1)
		a.EditorGroup.SetDiagnosticsSource(source, path, []ui.Diagnostic{{Message: "old"}})
	}
	apply := func(patterns []string) {
		t.Helper()
		s := *a.Settings
		s.LSP.Ignore = patterns
		a.ApplySettings(s)
		for {
			switch ev := syncFailureEvent(t, sim).(type) {
			case *LSPServerStopped:
				a.handleLSPServerStopped(ev)
			case *LSPServerRestarted:
				requireNoError(t, ev.Err)
				return
			}
		}
	}

	apply([]string{"charts/**"})
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "kept.yaml", 2)
	if got := a.EditorGroup.DiagnosticsForSource(source, ignored); len(got) != 0 {
		t.Fatalf("diagnostics survived on an ignored file: %v", got)
	}
	opens := 0
	for _, e := range fakeSyncEntries(t, logPath) {
		if e.Method == "textDocument/didOpen" && strings.HasSuffix(e.URI, "values.yaml") {
			opens++
		}
	}
	if opens != 1 {
		t.Fatalf("ignored file was opened %d times, want 1", opens)
	}

	apply(nil)
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "values.yaml", 2)
}

func TestUnrelatedSettingsChangeKeepsServersRunning(t *testing.T) {
	settings := config.DefaultSettings()
	settings.LSP.Ignore = []string{"charts/**"}
	settings.LSP.Servers = map[string]config.LSPServerConfig{"yaml": {Command: []string{"yaml-ls"}, Ignore: []string{"x/**"}}}
	a := buildTestApp(t, settings)
	s := *a.Settings
	s.Editor.LineNumbers = !s.Editor.LineNumbers
	if got := changedLSPServers(a.appliedSettings.LSP, s.LSP); len(got) != 0 {
		t.Fatalf("first settings change would restart %v", got)
	}
}
