package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func TestLSPExcludedPathIsSilent(t *testing.T) {
	h := newTestHarness(t, 100, 24)
	defer h.stop()

	// Applied without a manager, so no server restart is left pending.
	h.app.LspManager = nil
	settings := *h.app.Settings
	settings.LSP = config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"yaml-language-server": {Command: []string{"yaml-language-server-not-installed"}, Languages: map[string]string{".yaml": "yaml"}, Ignore: []string{"charts/**"}},
	}}
	h.app.ApplySettings(settings)
	m := lsp.NewManager(&h.app.Settings.LSP)
	t.Cleanup(m.Shutdown)
	m.Excludes = func(server, path string) bool {
		return settings.LSP.LSPExcluded(server, path, h.dir)
	}
	h.app.LspManager = m

	// The toast is closed by its lifetime task before the harness can redraw
	// it, so the intent of the notification is asserted through LspNotified.
	charts := filepath.Join(h.dir, "charts")
	requireNoError(t, os.MkdirAll(charts, 0o755))
	excluded := filepath.Join(charts, "values.yaml")
	requireNoError(t, os.WriteFile(excluded, []byte("a: 1\n"), 0o644))
	h.openFile(excluded)
	h.app.NotifyLSPOpen(excluded, "YAML", []string{"a: 1"})
	h.redraw()
	h.assertNotContains("Code assistance is available")
	h.assertNotContains("could not be found")
	if _, ok := h.app.LspNotified["available:yaml"]; ok {
		t.Fatal("excluded file suggested a language tool")
	}
	if _, ok := h.app.LspNotified["missing:yaml-language-server"]; ok {
		t.Fatal("excluded file looked up the server binary")
	}

	// The same server for a file outside the ignore pattern: the configured
	// server is reached and its missing binary is reported.
	other := filepath.Join(h.dir, "other.yaml")
	requireNoError(t, os.WriteFile(other, []byte("a: 1\n"), 0o644))
	h.openFile(other)
	h.app.NotifyLSPOpen(other, "YAML", []string{"a: 1"})
	h.redraw()
	if _, ok := h.app.LspNotified["missing:yaml-language-server"]; !ok {
		t.Fatal("unexcluded file never reached the configured server")
	}
}
