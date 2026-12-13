package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/lsp"
)

func TestMultiLSPDocumentRoots(t *testing.T) {
	timers := fakeIdleTimers(t)
	exe, err := os.Executable()
	requireNoError(t, err)
	a := buildTestApp(t, config.DefaultSettings())
	project := t.TempDir()
	src := filepath.Join(project, "src")
	path := filepath.Join(src, "a.go")
	requireNoError(t, os.Mkdir(src, 0o755))
	requireNoError(t, os.WriteFile(path, []byte("s"), 0o644))
	requireNoError(t, os.WriteFile(filepath.Join(project, "go.mod"), nil, 0o644))
	requireNoError(t, os.WriteFile(filepath.Join(src, ".index"), nil, 0o644))
	requireNoError(t, a.EditorGroup.OpenFile(path))
	moveCursor(a, 0, 1)
	langs := map[string]string{".go": "go"}
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go":    {Command: []string{exe, "fake-completion:primary"}, Languages: langs, RootMarkers: []string{"go.mod"}},
		"index": {Command: []string{exe, "fake-completion:index"}, Languages: langs, RootMarkers: []string{".index"}, Order: 1},
	}})
	t.Cleanup(a.LspManager.Shutdown)
	t.Cleanup(a.CloseTasks)
	drain := queueTaskDelivery(t, a)
	check := func(primaryRoot, indexRoot string) {
		t.Helper()
		a.NotifyLSPChange(path, "go", []string{"s"})
		a.RequestCompletions(path, "go", 0, 1, "")
		drain()
		seen := make(map[*lsp.Client]bool)
		for _, item := range a.LspCompletionItems {
			seen[item.client] = true
		}
		for server, root := range map[string]string{"go": primaryRoot, "index": indexRoot} {
			if client := a.LspManager.ReadyClient(server, root); client == nil || !seen[client] {
				t.Fatalf("%s did not provide completions from %s", server, root)
			}
		}
		a.CloseAutocomplete()
	}

	a.NotifyLSPOpen(path, "go", []string{""})
	check(project, src)
	requireNoError(t, os.WriteFile(filepath.Join(src, "go.mod"), nil, 0o644))
	requireNoError(t, os.Rename(filepath.Join(src, ".index"), filepath.Join(project, ".index")))
	check(project, src)
	a.NotifyLSPClose(path, "go")
	if len(*timers) != 2 {
		t.Fatalf("idle timers = %d, want one per root", len(*timers))
	}
	a.NotifyLSPOpen(path, "go", []string{""})
	check(src, project)
}
