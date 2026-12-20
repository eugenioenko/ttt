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

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/ui"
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
	a.publishLSPExclusions(a.Settings.LSP)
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
	a.publishLSPExclusions(a.Settings.LSP)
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
	a.publishLSPExclusions(a.Settings.LSP)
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
	a.publishLSPExclusions(a.Settings.LSP)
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
			Command:              []string{exe},
			Languages:            map[string]string{".yaml": "yaml"},
			InlayHintsByLanguage: map[string]bool{"yaml": true},
		},
	}}
	m := lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(m.Shutdown)
	a.LspManager = m
	m.Excludes = a.lspExcluded
	dir := t.TempDir()
	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions(a.Settings.LSP)
	a.appliedSettings = *a.Settings
	a.appliedSettings.LSP.Servers = maps.Clone(a.Settings.LSP.Servers)
	a.appliedSettings.LSP.Ignore = slices.Clone(a.Settings.LSP.Ignore)
	return a, dir, logPath
}

func TestApplySettingsReconcilesGlobalIgnore(t *testing.T) {
	a, dir, logPath := globalIgnoreLSPApp(t)
	inlayLog := filepath.Join(t.TempDir(), "inlay.log")
	t.Setenv(fakeInlayLogEnv, inlayLog)
	path := filepath.Join(dir, "charts", "values.yaml")
	requireNoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	requireNoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o644))
	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.NotifyLSPOpen(path, "YAML", []string{"a: 1"})
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "values.yaml", 1)

	excluded := *a.Settings
	excluded.LSP.Ignore = []string{"charts/**"}
	excluded.LSP.Servers = maps.Clone(a.Settings.LSP.Servers)
	a.ApplySettings(excluded)
	waitFakeSyncCount(t, logPath, "textDocument/didClose", "values.yaml", 1)
	if _, _, ok := a.lspResolve(path, "YAML"); ok {
		t.Fatal("excluded file still resolves to a server")
	}

	included := *a.Settings
	included.LSP.Ignore = nil
	included.LSP.Servers = maps.Clone(a.Settings.LSP.Servers)
	a.ApplySettings(included)
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "values.yaml", 2)
	waitInlayHintRequest(t, inlayLog, "values.yaml")
	if _, _, ok := a.lspResolve(path, "YAML"); !ok {
		t.Fatal("file did not resolve again after the exclusion was removed")
	}
}

func waitInlayHintRequest(t *testing.T, logPath, name string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if inlayHintRequests(t, logPath)[name] > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no inlay hint request for %s; got %v", name, inlayHintRequests(t, logPath))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWorkspaceFolderChangeReconcilesExclusions(t *testing.T) {
	t.Setenv(fakePullServerEnv, "intrafile")
	logPath := filepath.Join(t.TempDir(), "sync.jsonl")
	t.Setenv(fakePullSyncLogEnv, logPath)
	a := prepareListenTestApp(t)
	a.initTaskDelivery(a.Screen)
	t.Cleanup(a.CloseTasks)
	exe, err := os.Executable()
	requireNoError(t, err)
	a.Settings.LSP = config.LSPSettings{
		Ignore: []string{"charts/**"},
		Servers: map[string]config.LSPServerConfig{
			"yaml": {Command: []string{exe}, Languages: map[string]string{".yaml": "yaml"}},
		},
	}
	m := lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(m.Shutdown)
	a.LspManager = m
	m.Excludes = a.lspExcluded

	dir := t.TempDir()
	path := filepath.Join(dir, "charts", "values.yaml")
	requireNoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	requireNoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o644))
	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.publishLSPExclusions(a.Settings.LSP)
	a.NotifyLSPOpen(path, "YAML", []string{"a: 1"})
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "values.yaml", 1)

	// Adding the containing folder makes the relative ignore pattern match.
	a.inlayHints.byFile[path] = inlayHintCache{}
	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions(a.Settings.LSP)
	waitFakeSyncCount(t, logPath, "textDocument/didClose", "values.yaml", 1)
	if _, ok := a.inlayHints.byFile[path]; ok {
		t.Fatal("excluded document kept cached inlay hints")
	}

	// Removing the folder makes it eligible again, so it reopens.
	a.Workspace.RemoveFolder(dir)
	a.publishLSPExclusions(a.Settings.LSP)
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "values.yaml", 2)
}

func TestNestedWorkspaceFolderChangeReconcilesExclusions(t *testing.T) {
	a, logPath := excludedLSPApp(t)
	a.Settings.LSP.Ignore = []string{"charts/**"}
	a.Settings.LSP.Servers["yaml"] = config.LSPServerConfig{
		Command:   a.Settings.LSP.Servers["yaml"].Command,
		Languages: map[string]string{".yaml": "yaml"},
	}
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	excluded := filepath.Join(sub, "charts", "a.yaml")
	kept := filepath.Join(sub, "kept.yaml")
	requireNoError(t, os.MkdirAll(filepath.Dir(excluded), 0o755))
	for _, path := range []string{excluded, kept} {
		requireNoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o644))
	}
	a.EditorGroup.PreviewTabs = false
	a.Workspace.AddFolder(root)
	a.publishLSPExclusions(a.Settings.LSP)
	for _, path := range []string{excluded, kept} {
		requireNoError(t, a.EditorGroup.OpenFile(path))
		a.NotifyLSPOpen(path, "YAML", []string{"a: 1"})
	}
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "a.yaml", 1)
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "kept.yaml", 1)

	a.Workspace.AddFolder(sub)
	a.publishLSPExclusions(a.Settings.LSP)
	waitFakeSyncCount(t, logPath, "textDocument/didClose", "a.yaml", 1)

	a.Workspace.RemoveFolder(sub)
	a.publishLSPExclusions(a.Settings.LSP)
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "a.yaml", 2)

	for _, e := range fakeSyncEntries(t, logPath) {
		if strings.HasSuffix(e.URI, "kept.yaml") && e.Method != "textDocument/didOpen" {
			t.Fatalf("unchanged document got %s", e.Method)
		}
	}
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "kept.yaml", 1)
}

func TestWorkspaceFolderChangeReconcilesPerServerExclusions(t *testing.T) {
	t.Setenv(fakePullServerEnv, "intrafile")
	logPath := filepath.Join(t.TempDir(), "sync.jsonl")
	t.Setenv(fakePullSyncLogEnv, logPath)
	inlayLog := filepath.Join(t.TempDir(), "inlay.log")
	t.Setenv(fakeInlayLogEnv, inlayLog)
	a := prepareListenTestApp(t)
	a.initTaskDelivery(a.Screen)
	t.Cleanup(a.CloseTasks)
	exe, err := os.Executable()
	requireNoError(t, err)
	a.Settings.LSP = config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"yaml": {
			Command:              []string{exe},
			Languages:            map[string]string{".yaml": "yaml"},
			InlayHintsByLanguage: map[string]bool{"yaml": true},
			Ignore:               []string{"charts/**"},
		},
	}}
	m := lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(m.Shutdown)
	a.LspManager = m
	m.Excludes = a.lspExcluded

	dir := t.TempDir()
	path := filepath.Join(dir, "charts", "values.yaml")
	requireNoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	requireNoError(t, os.WriteFile(path, []byte("a: 1\n"), 0o644))
	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.publishLSPExclusions(a.Settings.LSP)
	a.NotifyLSPOpen(path, "YAML", []string{"a: 1"})
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "values.yaml", 1)

	// State published before the folder made the server exclude the file.
	source := lspDiagnosticsSource("yaml")
	a.EditorGroup.SetDiagnosticsSource(source, path, []ui.Diagnostic{{Message: "stale"}})
	a.recordLSPDiagPublisher(lspDiagKey{"yaml", source, path}, "", nil, true)
	a.inlayHints.byFile[path] = inlayHintCache{server: "yaml"}

	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions(a.Settings.LSP)
	waitFakeSyncCount(t, logPath, "textDocument/didClose", "values.yaml", 1)
	if got := a.EditorGroup.DiagnosticsForSource(source, path); len(got) != 0 {
		t.Fatalf("yaml diagnostics survived exclusion: %v", got)
	}
	if _, ok := a.inlayHints.byFile[path]; ok {
		t.Fatal("yaml inlay hints survived exclusion")
	}

	a.Workspace.RemoveFolder(dir)
	a.publishLSPExclusions(a.Settings.LSP)
	waitFakeSyncCount(t, logPath, "textDocument/didOpen", "values.yaml", 2)
	waitInlayHintRequest(t, inlayLog, "values.yaml")
}

func TestExclusionClearsDiagnosticsForPathWithoutOpenTab(t *testing.T) {
	a, _ := excludedLSPApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "charts", "values.yaml")
	yaml := lspDiagnosticsSource("yaml")
	other := lspDiagnosticsSource("other")
	a.EditorGroup.SetDiagnosticsSource(yaml, path, []ui.Diagnostic{{Message: "workspace"}})
	a.recordLSPDiagPublisher(lspDiagKey{"yaml", yaml, path}, "", nil, true)
	a.EditorGroup.SetDiagnosticsSource(other, path, []ui.Diagnostic{{Message: "kept"}})
	a.recordLSPDiagPublisher(lspDiagKey{"other", other, path}, "", nil, true)

	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions(a.Settings.LSP)

	if got := a.EditorGroup.DiagnosticsForSource(yaml, path); len(got) != 0 {
		t.Fatalf("excluded server diagnostics survived: %v", got)
	}
	if got := a.EditorGroup.DiagnosticsForSource(other, path); len(got) != 1 {
		t.Fatalf("eligible server diagnostics were cleared: %v", got)
	}
}

func TestApplyLSPDiagnosticsRejectsExcludedPath(t *testing.T) {
	a, _ := excludedLSPApp(t)
	dir := t.TempDir()
	a.Workspace.AddFolder(dir)
	a.publishLSPExclusions(a.Settings.LSP)
	path := filepath.Join(dir, "charts", "values.yaml")

	a.applyLSPDiagnostics(&DiagnosticsResult{Server: "yaml", Path: path, Diagnostics: []lsp.Diagnostic{{Message: "late"}}})

	if got := a.EditorGroup.DiagnosticsForSource(lspDiagnosticsSource("yaml"), path); len(got) != 0 {
		t.Fatalf("excluded path stored diagnostics: %v", got)
	}
}
