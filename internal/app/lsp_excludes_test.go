package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/lsp"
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
	m.Excludes = func(server, path string) bool {
		base := ""
		if f := a.Workspace.FolderForFile(path); f != nil {
			base = f.Path
		}
		return a.Settings.LSP.LSPExcluded(server, path, base)
	}
	return a, logPath
}

func TestExcludedFileSkipsLSPAndToast(t *testing.T) {
	a, logPath := excludedLSPApp(t)
	dir := t.TempDir()
	a.Workspace.AddFolder(dir)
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
