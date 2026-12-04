package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/config/langtools"
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/gdamore/tcell/v3"
)

// installFakeTools makes PATH hold only the named executables.
func installFakeTools(t *testing.T, names ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		path, body := filepath.Join(dir, name), "#!/bin/sh\nexit 0\n"
		if runtime.GOOS == "windows" {
			path, body = path+".bat", "@exit /b 0\r\n"
		}
		requireNoError(t, os.WriteFile(path, []byte(body), 0o755))
	}
	t.Setenv("PATH", dir)
}

func toolRow(t testing.TB, id string) int {
	t.Helper()
	tools, err := langtools.Tools()
	requireNoError(t, err)
	i := slices.IndexFunc(tools, func(tool langtools.Tool) bool { return tool.ID == id })
	if i < 0 {
		t.Fatalf("no catalog tool %q", id)
	}
	return i
}

func screenLineWith(h *testHarness, text string) string {
	for _, line := range strings.Split(h.screenText(), "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func (h *testHarness) clickText(text string) {
	h.t.Helper()
	for y, line := range strings.Split(h.screenText(), "\n") {
		if strings.Contains(line, text) {
			h.click(displayColumnOf(line, text), y)
			return
		}
	}
	h.t.Fatalf("no %q on screen:\n%s", text, h.screenText())
}

func (h *testHarness) toggleTool(id string) {
	h.t.Helper()
	for range toolRow(h.t, id) {
		h.pressKey(tcell.KeyDown, tcell.ModNone)
	}
	h.pressRune(' ')
	for range toolRow(h.t, id) {
		h.pressKey(tcell.KeyUp, tcell.ModNone)
	}
}

func TestLanguageToolsShowsWhetherCheckedToolsAreInstalled(t *testing.T) {
	installFakeTools(t, "gopls")
	h := newTestHarness(t, 140, 50)
	h.exec("languageTools.show")

	h.toggleTool("gopls")
	h.toggleTool("zls")

	if line := screenLineWith(h, "gopls"); !strings.Contains(line, "Installed") {
		t.Errorf("gopls row should say it is installed: %q", line)
	}
	if line := screenLineWith(h, "zls"); !strings.Contains(line, "Not found") {
		t.Errorf("zls row should say it is missing: %q", line)
	}
	h.assertContains("Not found: 1")
	if got := h.app.Settings.LSP.Servers["go"].Command; !slices.Equal(got, []string{"gopls"}) {
		t.Errorf("checking gopls should save it as the Go server, got %v", got)
	}
	saved, err := config.ReadSettingsFile(filepath.Join(h.dir, "config", "settings.json"))
	requireNoError(t, err)
	if _, ok := saved.LSP.Servers["zig"]; !ok {
		t.Error("a missing tool is still saved so it starts once installed")
	}

	h.toggleTool("zls")
	if _, ok := h.app.Settings.LSP.Servers["zig"]; ok {
		t.Error("unchecking zls should remove it")
	}
	h.assertNotContains("Not found")
}

func TestLanguageToolsAutoDetectKeepsExistingChoices(t *testing.T) {
	installFakeTools(t, "pyright-langserver", "ruff", "gopls", "dlv")
	h := newTestHarness(t, 140, 50)
	h.app.Settings.LSP.Servers["python"] = config.LSPServerConfig{Command: []string{"ruff", "server"}}
	h.exec("languageTools.show")

	h.clickText("Auto-detect")

	if got := h.app.Settings.LSP.Servers["python"].Command[0]; got != "ruff" {
		t.Errorf("auto-detect replaced the configured Python server with %s", got)
	}
	if got := h.app.Settings.LSP.Servers["go"].Command; !slices.Equal(got, []string{"gopls"}) {
		t.Errorf("auto-detect should enable gopls, got %v", got)
	}
	if _, ok := h.app.Settings.Debug.Adapters["go"]; !ok {
		t.Error("auto-detect should enable dlv")
	}
	h.assertContains("Tools enabled: 2")
	if !slices.Contains(h.app.State.LanguageToolsFound, "pyright") {
		t.Errorf("found tools should be cached for the status bar, got %v", h.app.State.LanguageToolsFound)
	}
}

func TestLanguageToolsStatusIconOffersAvailableTools(t *testing.T) {
	installFakeTools(t)
	h := newTestHarness(t, 140, 50)
	h.app.LspManager = lsp.NewManager(&h.app.Settings.LSP)
	main := filepath.Join(h.dir, "main.go")
	requireNoError(t, os.WriteFile(main, []byte("package main\n"), 0o644))
	requireNoError(t, h.app.EditorGroup.OpenFile(main))
	h.app.SyncLanguageSegment()
	h.redraw()
	gear := string(icons.Rune(icons.LanguageTools))
	if status := h.screenRow(49); !strings.Contains(status, gear) || strings.Contains(status, "Available") {
		t.Fatalf("a file with no language server shows the Language Tools icon alone: %q", status)
	}

	h.app.State.LanguageToolsFound = []string{"gopls"}
	h.app.SyncLanguageSegment()
	h.redraw()
	if status := h.screenRow(49); !strings.Contains(status, gear+" Available") {
		t.Fatalf("a cached, unconfigured Go server should show as available: %q", status)
	}
	h.clickText("Available")
	if !h.app.EditorGroup.SwitchToTabByPath("language-tools") {
		t.Fatal("clicking the icon should open the Languages tab")
	}

	h.pressRune(' ')
	requireNoError(t, h.app.EditorGroup.OpenFile(main))
	h.app.SyncLanguageSegment()
	h.redraw()
	if status := h.screenRow(49); strings.Contains(status, "Available") || strings.Contains(status, gear) {
		t.Errorf("the tab opens on gopls for main.go; once checked the server's own status replaces the icon: %q", status)
	}
}

func TestSettingsLanguageToolsApplyKeepsChangesMadeElsewhere(t *testing.T) {
	installFakeTools(t)
	h := newTestHarness(t, 140, 50)
	h.exec("settings.openUI")

	tools, _ := langtools.Tools()
	gopls := tools[toolRow(t, "gopls")]
	langtools.Enable(h.app.Settings, gopls)
	h.app.SaveAndApplySettings()

	h.clickText("Apply")
	if !langtools.Enabled(h.app.Settings, gopls) {
		t.Fatal("applying an untouched Language Tools pane reverted a change made elsewhere")
	}
}
