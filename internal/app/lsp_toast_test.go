package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func lspToastApp(t *testing.T) *App {
	t.Helper()
	a := prepareListenTestApp(t)
	a.initTaskDelivery(a.Screen)
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.LspManager = lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(a.CloseTasks)
	t.Cleanup(a.LspManager.Shutdown)
	return a
}

func renderLSPToast(a *App, width int) string {
	a.Root.SetSize(width, 24)
	grid := make([][]term.Cell, 24)
	var text strings.Builder
	for y := range grid {
		grid[y] = make([]term.Cell, width)
	}
	a.Root.Render(grid)
	for _, row := range grid {
		for _, cell := range row {
			text.WriteRune(cell.Ch)
		}
		text.WriteByte('\n')
	}
	return text.String()
}

func clickLSPToast(a *App, x, y int) {
	a.Root.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	a.Root.HandleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
}

func lspToastButton(a *App, index int) widgets.Rect {
	return a.Root.Toast.Content.(*widgets.VStackWidget).Children[1].(*widgets.WrapStackWidget).Children[index].GetRect()
}

func TestLSPToastIndependentOptOut(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "availability", true: "missing"}[missing], func(t *testing.T) {
			a := lspToastApp(t)
			a.showLSPToast("Test notice", "go", missing)
			for _, width := range []int{80, 30} {
				screen := renderLSPToast(a, width)
				if !strings.Contains(screen, i18n.Text("lsp.donTShowAgain")) || !strings.Contains(screen, i18n.Text("command.languageTools")) {
					t.Fatalf("actions missing at width %d:\n%s", width, screen)
				}
			}
			before := a.Root.Focused
			button := lspToastButton(a, 0)
			if a.Root.PointerShapeAt(button.X, button.Y) != term.PointerHand {
				t.Fatal("button has no hand pointer")
			}
			clickLSPToast(a, button.X, button.Y)
			saved, err := config.ReadSettingsFile(a.settingsFile)
			if err != nil {
				t.Fatal(err)
			}
			if saved.LSP.ShouldNotifyAvailability() != missing || saved.LSP.ShouldNotifyMissingServer() == missing {
				t.Fatal("opt-out did not save only its own setting")
			}
			if a.Root.Toast != nil || a.Root.Focused != before || a.Root.HasOverlay() {
				t.Fatal("opt-out changed focus or left toast open")
			}
		})
	}
}

func TestLSPToastDismissAndOpenLanguageTools(t *testing.T) {
	a := lspToastApp(t)
	path := filepath.Join(t.TempDir(), "main.go")
	requireNoError(t, os.WriteFile(path, []byte("package main\n"), 0600))
	requireNoError(t, a.EditorGroup.OpenFile(path))
	a.NotifyLSPOpen(path, "go", nil)
	renderLSPToast(a, 80)
	if a.Root.Toast == nil {
		t.Fatal("no catalog suggestion")
	}
	box := a.Root.Toast.GetRect()
	clickLSPToast(a, box.X+box.W-3, box.Y+1)
	if a.Root.Toast != nil || !a.Settings.LSP.ShouldNotifyAvailability() {
		t.Fatal("X changed preference or did not dismiss")
	}
	a.NotifyLSPOpen(path, "go", nil)
	if a.Root.Toast != nil {
		t.Fatal("repeated suggestion in same session")
	}
	a.showLSPToast("Test notice", "go", false)
	other := filepath.Join(t.TempDir(), "other.py")
	requireNoError(t, os.WriteFile(other, []byte("print('hello')"), 0600))
	requireNoError(t, a.EditorGroup.OpenFile(other))
	renderLSPToast(a, 80)
	button := lspToastButton(a, 1)
	clickLSPToast(a, button.X, button.Y)
	if a.Root.Toast != nil || a.languageTools == nil {
		t.Fatal("action did not open Language Tools")
	}
	selected := a.languageTools.view.table.SelectedIndex()
	if selected < 0 || a.languageTools.view.tools[selected].Key != "go" {
		t.Fatal("did not select Go tools")
	}
}

func TestLSPToastEligibility(t *testing.T) {
	for _, tc := range []struct {
		name, path       string
		disabled, optOut bool
	}{
		{name: "unknown", path: "file.unknown-language"},
		{name: "disabled", path: "file.go", disabled: true},
		{name: "opted out", path: "file.go", optOut: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := lspToastApp(t)
			no := false
			if tc.disabled {
				a.Settings.LSP.Enabled = &no
			}
			if tc.optOut {
				a.Settings.LSP.NotifyAvailability = &no
			}
			a.NotifyLSPOpen(tc.path, "", nil)
			if a.Root.Toast != nil {
				t.Fatal("unexpected suggestion")
			}
		})
	}
}

func TestLSPToastMissingAndReinstalledBinary(t *testing.T) {
	a := lspToastApp(t)
	no := false
	a.Settings.LSP.NotifyAvailability = &no
	executable := filepath.Join(t.TempDir(), "server.exe")
	a.Settings.LSP.Servers["go"] = config.LSPServerConfig{Command: []string{executable}, Languages: map[string]string{".go": "go"}}
	a.LspManager.UpdateConfig(&a.Settings.LSP)
	a.NotifyLSPOpen("file.go", "go", nil)
	if a.Root.Toast == nil {
		t.Fatal("missing configured server did not warn independently")
	}
	a.closeToast("")
	a.NotifyLSPOpen("other.go", "go", nil)
	if a.Root.Toast != nil {
		t.Fatal("missing notice repeated")
	}
	requireNoError(t, os.WriteFile(executable, nil, 0700))
	if !a.lspBinaryAvailable("go", []string{executable}) {
		t.Fatal("installed executable not found")
	}
	requireNoError(t, os.Remove(executable))
	a.NotifyLSPOpen("third.go", "go", nil)
	if a.Root.Toast == nil {
		t.Fatal("removing the binary after recovery did not warn")
	}
	a.closeToast("")
	delete(a.LspNotified, "missing:go")
	a.Settings.LSP.NotifyMissingServer = &no
	a.NotifyLSPOpen("fourth.go", "go", nil)
	if a.Root.Toast != nil {
		t.Fatal("missing-server opt-out ignored")
	}
}

func TestPluginCannotDismissCoreToast(t *testing.T) {
	a := lspToastApp(t)
	p := &plugin.Plugin{Name: "other"}
	a.wirePluginToasts(p)
	a.showLSPToast("Test notice", "go", false)
	current := a.Root.Toast
	p.CloseToast()
	if a.Root.Toast != current {
		t.Fatal("plugin dismissed core toast")
	}
}

func TestLSPToastCustomServerPreservesLanguageToolsSelection(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new tab", true: "existing tab"}[existing], func(t *testing.T) {
			a := lspToastApp(t)
			expected := 0
			if existing {
				a.openLSPLanguageTools("go")
				expected = a.languageTools.view.table.SelectedIndex()
			}
			dir := t.TempDir()
			goFile, pythonFile := filepath.Join(dir, "main.go"), filepath.Join(dir, "other.py")
			requireNoError(t, os.WriteFile(goFile, []byte("package main\n"), 0600))
			requireNoError(t, os.WriteFile(pythonFile, []byte("print('hello')\n"), 0600))
			a.Settings.LSP.Servers["custom-go"] = config.LSPServerConfig{
				Command: []string{filepath.Join(dir, "missing-server")}, Languages: map[string]string{".go": "go"},
			}
			a.LspManager.UpdateConfig(&a.Settings.LSP)
			requireNoError(t, a.EditorGroup.OpenFile(goFile))
			a.NotifyLSPOpen(goFile, "go", nil)
			if a.Root.Toast == nil {
				t.Fatal("no missing-server toast")
			}
			requireNoError(t, a.EditorGroup.OpenFile(pythonFile))
			renderLSPToast(a, 80)
			button := lspToastButton(a, 1)
			clickLSPToast(a, button.X, button.Y)
			if a.Root.Toast != nil || a.languageTools == nil {
				t.Fatal("toast action did not open Language Tools")
			}
			if got := a.languageTools.view.table.SelectedIndex(); got != expected {
				t.Fatalf("custom server changed selection to %s; index = %d, want %d", a.languageTools.view.tools[got].Key, got, expected)
			}
		})
	}
}
