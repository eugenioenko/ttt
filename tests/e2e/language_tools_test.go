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
	"github.com/eugenioenko/ttt/internal/core/clipboard"
	"github.com/eugenioenko/ttt/internal/term"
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
	h.clickText("Requires")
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
	h := newTestHarness(t, 140, 65)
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
	h := newTestHarness(t, 140, 65)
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
	h.assertContains("Tools enabled: 3")
	if !slices.Contains(h.app.State.LanguageToolsFound, "pyright") {
		t.Errorf("found tools should be cached for the status bar, got %v", h.app.State.LanguageToolsFound)
	}
}

func TestSettingsLanguageToolsApplyKeepsChangesMadeElsewhere(t *testing.T) {
	installFakeTools(t)
	h := newTestHarness(t, 140, 65)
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

func TestLanguageToolsCopiesADoubleClickedCell(t *testing.T) {
	installFakeTools(t)
	h := newTestHarness(t, 140, 65)
	h.exec("languageTools.show")

	h.clickText("bash-language-server")
	h.clickText("bash-language-server")
	h.pressCtrl(tcell.KeyCtrlC)
	if got := clipboard.Get(); got != "bash-language-server" {
		t.Fatalf("Ctrl+C copied %q, want the double-clicked cell", got)
	}
}

func TestLanguageToolsDragSelectsTextToCopy(t *testing.T) {
	installFakeTools(t)
	h := newTestHarness(t, 140, 65)
	h.exec("languageTools.show")

	var x, y int
	for row, line := range strings.Split(h.screenText(), "\n") {
		if strings.Contains(line, "bash-language-server") {
			x, y = displayColumnOf(line, "bash-language-server"), row
			break
		}
	}
	end := x + len("bash-language-server") - 1
	h.app.Root.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	h.app.Root.HandleEvent(tcell.NewEventMouse(end, y, tcell.Button1, 0))
	h.app.Root.HandleEvent(tcell.NewEventMouse(end, y, tcell.ButtonNone, 0))
	h.redraw()
	h.pressCtrl(tcell.KeyCtrlC)
	if got := clipboard.Get(); got != "bash-language-server" {
		t.Fatalf("Ctrl+C copied %q, want the dragged text", got)
	}
}

func TestLanguageToolsLinksTheInstallPagesOfMissingTools(t *testing.T) {
	installFakeTools(t, "gopls")
	h := newTestHarness(t, 140, 65)
	var opened string
	h.app.EditorGroup.OnOpenURL = func(url string) { opened = url }
	h.exec("languageTools.show")

	h.toggleTool("gopls")
	h.toggleTool("zls")
	h.toggleTool("marksman")

	h.assertContains("Not found: 2")
	tools, _ := langtools.Tools()
	zls, marksman := tools[toolRow(t, "zls")], tools[toolRow(t, "marksman")]
	h.assertContains("zls: " + zls.Docs)
	h.assertContains("marksman: " + marksman.Docs)
	h.assertNotContains("gopls: ")

	h.clickText(zls.Docs)
	if opened != zls.Docs {
		t.Fatalf("clicking the link opened %q, want %q", opened, zls.Docs)
	}

	h.toggleTool("zls")
	h.assertNotContains(zls.Docs)
}

func TestLanguageToolsShowsTheHandOverCheckboxesAndLinks(t *testing.T) {
	installFakeTools(t)
	h := newTestHarness(t, 140, 65)
	h.exec("languageTools.show")
	h.toggleTool("zls")

	tools, _ := langtools.Tools()
	zls := tools[toolRow(t, "zls")]
	checked := 0
	for y, line := range strings.Split(h.screenText(), "\n") {
		if strings.Contains(line, "zls") && strings.Contains(line, "Not found") {
			checked++
			check := displayColumnOf(line, "☑")
			if got := h.app.Root.PointerShapeAt(check, y); got != term.PointerHand {
				t.Errorf("pointer over the checkbox = %q, want the hand", got)
			}
			if got := h.app.Root.PointerShapeAt(displayColumnOf(line, "Not found"), y); got == term.PointerHand {
				t.Error("the status cell is not clickable")
			}
		}
		if strings.Contains(line, zls.Docs) {
			checked++
			if got := h.app.Root.PointerShapeAt(displayColumnOf(line, zls.Docs), y); got != term.PointerHand {
				t.Errorf("pointer over the install link = %q, want the hand", got)
			}
		}
	}
	if checked != 2 {
		t.Fatalf("found %d of the zls row and its link on screen:\n%s", checked, h.screenText())
	}
}

func TestLanguageToolsSearchAndFormatterToggle(t *testing.T) {
	installFakeTools(t, "gofmt")
	h := newTestHarness(t, 120, 30)
	h.exec("languageTools.show")
	for _, r := range "GO FORMATTER" {
		h.pressRune(r)
	}
	h.assertContains("gofmt")
	h.assertNotContains("gopls")
	h.assertNotContains("bash-language-server")
	h.pressKey(tcell.KeyTab, tcell.ModNone)
	h.pressRune(' ')
	h.assertContains("Installed")
	if h.app.Settings.FormatterForExt("go") != "gofmt" || len(h.app.Settings.LSP.Servers) != 0 {
		t.Fatalf("filtered row toggled the wrong tool: %+v", h.app.Settings.Formatters)
	}
	saved, err := config.ReadSettingsFile(filepath.Join(h.dir, "config", "settings.json"))
	requireNoError(t, err)
	if saved.FormatterForExt("go") != "gofmt" {
		t.Fatal("formatter selection was not saved")
	}
	h.clickText("☑")
	if h.app.Settings.FormatterForExt("go") != "" {
		t.Fatal("unchecking a filtered formatter did not remove it")
	}
	h.pressKey(tcell.KeyBacktab, tcell.ModShift)
	h.pressCtrl(tcell.KeyCtrlA)
	for _, r := range "no-such-tool" {
		h.pressRune(r)
	}
	h.assertContains("No matching language tools")
	h.pressKey(tcell.KeyTab, tcell.ModNone)
	h.pressRune(' ')
	if len(h.app.Settings.Formatters) != 0 || len(h.app.Settings.LSP.Servers) != 0 {
		t.Fatal("empty results toggled a tool")
	}
	h.pressKey(tcell.KeyBacktab, tcell.ModShift)
	h.pressCtrl(tcell.KeyCtrlA)
	h.pressKey(tcell.KeyBackspace2, tcell.ModNone)
	h.assertContains("bash-language-server")
}

func TestLanguageToolsAutoDetectFormattersWhileFiltered(t *testing.T) {
	installFakeTools(t, "gofmt", "black", "ruff")
	h := newTestHarness(t, 120, 30)
	h.app.Settings.Formatters = map[string]string{"py": "custom-python -"}
	h.exec("languageTools.show")
	for _, r := range "gofmt" {
		h.pressRune(r)
	}
	h.clickText("Auto-detect")
	if h.app.Settings.FormatterForExt("go") != "gofmt" || h.app.Settings.FormatterForExt("py") != "custom-python -" {
		t.Fatalf("auto-detect did not preserve existing formatter: %v", h.app.Settings.Formatters)
	}
	if got := h.app.Settings.FormatterForExt("pyi"); !strings.HasPrefix(got, "black ") {
		t.Fatalf("auto-detect should scan hidden tools and prefer Black, got %q", got)
	}
	h.assertNotContains("Python")
}

func TestLanguageToolsDetectsLatheInProjectRoot(t *testing.T) {
	h := newTestHarness(t, 160, 65)
	project := filepath.Join(h.dir, "java-project")
	requireNoError(t, os.MkdirAll(filepath.Join(project, ".lathe"), 0755))
	requireNoError(t, os.MkdirAll(filepath.Join(project, "src"), 0755))
	launcher := "lathe-launcher.sh"
	body := "#!/bin/sh\nexit 0\n"
	if runtime.GOOS == "windows" {
		launcher, body = "lathe-launcher.cmd", "@exit /b 0\r\n"
	}
	requireNoError(t, os.WriteFile(filepath.Join(project, ".lathe", launcher), []byte(body), 0755))
	file := filepath.Join(project, "src", "Main.java")
	requireNoError(t, os.WriteFile(file, []byte("class Main {}"), 0644))
	requireNoError(t, h.app.EditorGroup.OpenFile(file))
	h.exec("languageTools.show")
	toggle := func() {
		for y, line := range strings.Split(h.screenText(), "\n") {
			if strings.Contains(line, "Lathe (Maven/Gradle)") {
				glyph := "☐"
				if strings.Contains(line, "☑") {
					glyph = "☑"
				}
				h.click(displayColumnOf(line, glyph), y)
				return
			}
		}
		t.Fatal("Lathe row missing")
	}
	toggle()
	line := screenLineWith(h, "Lathe (Maven/Gradle)")
	if !strings.Contains(line, "Installed") {
		t.Fatalf("project launcher not found: %q", line)
	}
	if strings.Contains(line, "recommended") {
		t.Fatalf("unexpected recommendation: %q", line)
	}
	h.exec("languageTools.show")
	if line := screenLineWith(h, "Lathe (Maven/Gradle)"); !strings.Contains(line, "Installed") {
		t.Fatalf("reopening lost project: %q", line)
	}
	if !h.app.EditorGroup.SwitchToTabByPath(file) {
		t.Fatal("Java document missing")
	}
	h.app.EditorGroup.CloseTab()
	h.exec("languageTools.show")
	if line := screenLineWith(h, "Lathe (Maven/Gradle)"); !strings.Contains(line, "Not found") {
		t.Fatalf("closed document retained launcher context: %q", line)
	}
	requireNoError(t, h.app.EditorGroup.OpenFile(file))
	h.exec("languageTools.show")
	requireNoError(t, os.Remove(filepath.Join(project, ".lathe", launcher)))
	toggle()
	toggle()
	if line := screenLineWith(h, "Lathe (Maven/Gradle)"); !strings.Contains(line, "Not found") {
		t.Fatalf("missing launcher not reported: %q", line)
	}
	h.assertContains("https://github.com/ag-libs/lathe")
}
