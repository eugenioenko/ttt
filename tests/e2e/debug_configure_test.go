package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v3"

	"github.com/eugenioenko/ttt/internal/config/debugadapter"
	"github.com/eugenioenko/ttt/internal/dap"
)

func TestDebugConfigureWithoutAdaptersCreatesNothing(t *testing.T) {
	h := newTestHarness(t, 160, 32)
	defer h.stop()
	h.exec("debug.configure")
	h.assertContains("No debuggers are configured")
	if _, err := os.Stat(filepath.Join(h.dir, ".ttt", "launch.json")); !os.IsNotExist(err) {
		t.Fatalf("launch.json created without adapters: %v", err)
	}
}

func TestDebugConfigurePicksDetectedAdapter(t *testing.T) {
	h := newTestHarness(t, 120, 32)
	defer h.stop()
	h.app.Settings.Debug.Adapters["go"] = debugadapter.Config{
		Languages:      []string{"go"},
		Markers:        []string{"go.mod"},
		Configurations: []map[string]any{{"name": "Launch package", "request": "launch", "program": "${workspaceFolder}"}},
	}
	h.app.Settings.Debug.Adapters["node"] = debugadapter.Config{Languages: []string{"javascript"}}
	if err := os.WriteFile(filepath.Join(h.dir, "go.mod"), []byte("module example\n"), 0644); err != nil {
		t.Fatal(err)
	}
	launch := filepath.Join(h.dir, ".ttt", "launch.json")

	h.exec("debug.configure")
	h.assertContains("Create launch.json")
	h.assertContains("go (detected)")
	h.assertContains("Launch package")
	h.pressKey(tcell.KeyEnter, 0)
	h.assertContains("node")
	h.pressKey(tcell.KeyEscape, 0)
	h.pressKey(tcell.KeyEscape, 0)
	if _, err := os.Stat(launch); !os.IsNotExist(err) {
		t.Fatalf("dismissing the dialog created launch.json: %v", err)
	}

	h.exec("debug.configure")
	h.pressKey(tcell.KeyTab, 0)
	h.pressKey(tcell.KeyEnter, 0)
	targets, err := dap.LoadTargets(h.dir)
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets = %v, %v", targets, err)
	}
	if got := targets[0]; got.Name != "Launch package" || got.Type != "go" {
		t.Errorf("target = %+v", got)
	}
	if h.app.EditorGroup.ActiveFilePath() != launch {
		t.Errorf("active file = %q, want %q", h.app.EditorGroup.ActiveFilePath(), launch)
	}
}

func TestDebugConfigureSwitchingAdapterKeepsEditedFields(t *testing.T) {
	h := newTestHarness(t, 120, 32)
	defer h.stop()
	h.app.Settings.Debug.Adapters["alpha"] = debugadapter.Config{
		Configurations: []map[string]any{{"name": "Alpha", "request": "launch", "program": "alpha.bin", "cwd": "alpha"}},
	}
	h.app.Settings.Debug.Adapters["beta"] = debugadapter.Config{
		Configurations: []map[string]any{{"name": "Beta", "request": "launch", "program": "beta.bin"}},
	}

	h.exec("debug.configure")
	h.assertContains("alpha.bin")
	for range 5 {
		h.pressKey(tcell.KeyTab, 0)
	}
	for range len("alpha") {
		h.pressKey(tcell.KeyBackspace2, 0)
	}
	for _, r := range "work" {
		h.pressRune(r)
	}
	for range 5 {
		h.pressKey(tcell.KeyBacktab, 0)
	}
	h.pressKey(tcell.KeyEnter, 0)
	h.pressKey(tcell.KeyDown, 0)
	h.pressKey(tcell.KeyEnter, 0)
	h.assertContains("beta.bin")
	h.assertNotContains("alpha.bin")

	h.pressKey(tcell.KeyTab, 0)
	h.pressKey(tcell.KeyEnter, 0)
	targets, err := dap.LoadTargets(h.dir)
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets = %v, %v", targets, err)
	}
	got := targets[0]
	if got.Name != "Beta" || got.Type != "beta" || got.Arguments["program"] != "beta.bin" || got.Arguments["cwd"] != "work" {
		t.Errorf("target = %+v", got)
	}
}

func TestDebugConfigureBlocksCreateAfterFailedPrefill(t *testing.T) {
	h := newTestHarness(t, 120, 32)
	defer h.stop()
	h.app.Settings.Debug.Adapters["broken"] = debugadapter.Config{FileLaunch: map[string]any{"program": "${input:program}"}}
	if err := h.app.EditorGroup.OpenFile(filepath.Join(h.dir, "alpha.txt")); err != nil {
		t.Fatal(err)
	}

	h.exec("debug.configure")
	h.assertContains("unsupported substitution")
	h.assertContains("broken")
	h.pressKey(tcell.KeyTab, 0)
	h.pressKey(tcell.KeyTab, 0)
	h.pressKey(tcell.KeyEnter, 0)
	if _, err := os.Stat(filepath.Join(h.dir, ".ttt", "launch.json")); !os.IsNotExist(err) {
		t.Fatalf("Create wrote launch.json from a failed prefill: %v", err)
	}
}

func TestDebugConfigureKeepsConsoleAcrossAttach(t *testing.T) {
	h := newTestHarness(t, 120, 32)
	defer h.stop()
	h.app.Settings.Debug.Adapters["custom"] = debugadapter.Config{
		Configurations: []map[string]any{{"request": "launch", "console": "nativeConsole"}},
	}

	h.exec("debug.configure")
	for range 7 {
		h.pressKey(tcell.KeyTab, 0)
	}
	h.pressKey(tcell.KeyEnter, 0)
	for range 3 {
		h.pressKey(tcell.KeyDown, 0)
	}
	h.pressKey(tcell.KeyEnter, 0)
	for range 5 {
		h.pressKey(tcell.KeyBacktab, 0)
	}
	h.pressKey(tcell.KeyRight, 0)
	h.pressKey(tcell.KeyEnter, 0)
	h.assertContains("Process ID")
	h.pressKey(tcell.KeyLeft, 0)
	h.pressKey(tcell.KeyEnter, 0)
	h.assertContains("nativeConsole")
	h.pressKey(tcell.KeyBacktab, 0)
	h.pressKey(tcell.KeyEnter, 0)
	targets, err := dap.LoadTargets(h.dir)
	if err != nil || len(targets) != 1 || targets[0].Arguments["console"] != "nativeConsole" {
		t.Fatalf("targets = %+v, %v", targets, err)
	}
}

func TestDebugConfigureFailedLaunchPrefillCanReturnToAttach(t *testing.T) {
	h := newTestHarness(t, 120, 32)
	defer h.stop()
	h.app.Settings.Debug.Adapters["broken"] = debugadapter.Config{
		FileLaunch:     map[string]any{"program": "${input:program}"},
		Configurations: []map[string]any{{"name": "Attach", "request": "attach", "processId": "${command:pickProcess}"}},
	}
	if err := h.app.EditorGroup.OpenFile(filepath.Join(h.dir, "alpha.txt")); err != nil {
		t.Fatal(err)
	}

	h.exec("debug.configure")
	h.assertContains("Process ID")
	h.pressKey(tcell.KeyTab, 0)
	h.pressKey(tcell.KeyTab, 0)
	h.pressKey(tcell.KeyLeft, 0)
	h.pressKey(tcell.KeyEnter, 0)
	h.assertContains("unsupported substitution")
	h.pressKey(tcell.KeyRight, 0)
	h.pressKey(tcell.KeyEnter, 0)
	h.assertNotContains("unsupported substitution")
	h.pressKey(tcell.KeyBacktab, 0)
	h.pressKey(tcell.KeyEnter, 0)
	targets, err := dap.LoadTargets(h.dir)
	if err != nil || len(targets) != 1 || targets[0].Request != "attach" {
		t.Fatalf("targets = %+v, %v", targets, err)
	}
}
