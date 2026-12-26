package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/render"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
)

func sessionTestApp(t *testing.T, dir string, enabled bool, files ...FileTarget) *App {
	t.Helper()
	cfg := config.AppConfig{Settings: config.DefaultSettings(), Theme: config.DefaultTheme(), Keybindings: config.DefaultKeybindings()}
	cfg.Settings.Editor.RestoreTabs = enabled
	borders := BuildBorderSet(cfg.Theme.Borders)
	a := BuildAppFromConfig(&cfg, &borders, workspace.New([]string{dir}), files)
	a.Reg = command.NewRegistry()
	running := true
	a.Running = &running
	RegisterCommands(a)
	a.Root.SetSize(120, 32)
	var renderer render.Renderer
	a.Root.Render(renderer.NextFrame(120, 32))
	t.Cleanup(a.CloseTasks)
	return a
}

func TestEditorSessionRestoresTabsPositionsAndPins(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte(strings.Repeat("hello world\n", 100)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := sessionTestApp(t, dir, true)
	if err := a.EditorGroup.OpenFile(first); err != nil {
		t.Fatal(err)
	}
	a.EditorGroup.TogglePinTab()
	a.EditorGroup.GoToLineCol(50, 4)
	a.EditorGroup.Editor.Viewport.TopLine = 45
	if err := a.EditorGroup.OpenFile(second); err != nil {
		t.Fatal(err)
	}
	a.EditorGroup.SwitchToTabByPath(first)
	a.forceQuit()
	restored := sessionTestApp(t, dir, true)
	g := restored.EditorGroup
	if g.TabCount() != 2 || g.ActiveFilePath() != first || !g.IsActiveTabPinned() {
		t.Fatal("tabs, active file, or pin were not restored")
	}
	if line, col := g.ActiveCursor(); line != 49 || col != 3 || g.Editor.Viewport.TopLine != 45 {
		t.Fatalf("restored cursor %d:%d, scroll %d", line, col, g.Editor.Viewport.TopLine)
	}
	if len(restored.history.entries) != 0 {
		t.Fatalf("restoring tabs populated navigation history: %+v", restored.history.entries)
	}
	if disabled := sessionTestApp(t, dir, false); disabled.EditorGroup.TabCount() != 1 || disabled.EditorGroup.ActiveFilePath() != "untitled" {
		t.Fatal("disabled setting restored tabs")
	}
	if explicit := sessionTestApp(t, dir, true, FileTarget{Path: second}); explicit.EditorGroup.TabCount() != 1 || explicit.EditorGroup.ActiveFilePath() != second {
		t.Fatal("saved session overrode explicit file arguments")
	}
	if other := sessionTestApp(t, t.TempDir(), true); other.EditorGroup.TabCount() != 1 || other.EditorGroup.ActiveFilePath() != "untitled" {
		t.Fatal("another workspace inherited saved tabs")
	}
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	cleaned := sessionTestApp(t, dir, true)
	if tabs, err := config.LoadEditorSession(cleaned.sessionWorkspaceKey); err != nil || len(tabs) != 1 {
		t.Fatalf("missing file was not cleaned: %+v, %v", tabs, err)
	}
	cleaned.ClearEditorSessions()
	s := *cleaned.Settings
	s.Editor.WordWrap = true
	cleaned.ApplySettings(s)
	cleaned.forceQuit()
	if tabs, err := config.LoadEditorSession(cleaned.sessionWorkspaceKey); err != nil || len(tabs) != 0 || cleaned.EditorGroup.ActiveFilePath() != first {
		t.Fatal("clear closed open tabs or recreated the session on exit")
	}
}

func TestExplicitFilesPreserveSavedEditorSession(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	dir := t.TempDir()
	left, right, explicit := filepath.Join(dir, "left.txt"), filepath.Join(dir, "right.txt"), filepath.Join(dir, "explicit.txt")
	for _, path := range []string{left, right, explicit} {
		if err := os.WriteFile(path, []byte("content\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	saved := sessionTestApp(t, dir, true)
	if err := saved.EditorGroup.OpenFile(left); err != nil {
		t.Fatal(err)
	}
	saved.SplitEditor()
	if err := saved.EditorGroup.OpenFile(right); err != nil {
		t.Fatal(err)
	}
	saved.forceQuit()

	oneOff := sessionTestApp(t, dir, true, FileTarget{Path: explicit})
	if groups := oneOff.editorGroups(); len(groups) != 1 || groups[0].ActiveFilePath() != explicit {
		t.Fatal("explicit launch did not open only the requested file")
	}
	oneOff.forceQuit()

	restored := sessionTestApp(t, dir, true)
	groups := restored.editorGroups()
	if len(groups) != 2 || groups[0].ActiveFilePath() != left || groups[1].ActiveFilePath() != right {
		t.Fatalf("the next launch restored %d group(s), want the original two groups and tabs", len(groups))
	}
	if restored.EditorGroup != groups[1] {
		t.Fatal("the next launch did not restore the focused group")
	}
}

func TestEditorSessionCollectsMountedGroupsAndPrefersActiveView(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.txt")
	if err := os.WriteFile(path, []byte("hello world\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a := sessionTestApp(t, dir, true)
	first := a.EditorGroup
	if err := first.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	first.TogglePinTab()
	second := ui.NewEditorGroupWidget(a.Borders, 4, true, "relative")
	if err := second.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	second.GoToLineCol(1, 5)
	a.EditorGroup = second
	a.ContentSplit.Top = widgets.NewHStackWidget(first, second)
	a.persistEditorSession()
	tabs, err := config.LoadEditorSession(a.sessionWorkspaceKey)
	if err != nil || len(tabs) != 1 || !tabs[0].Active || !tabs[0].Pinned || tabs[0].Col != 4 {
		t.Fatalf("mounted group snapshot = %+v, %v", tabs, err)
	}
}

func TestEditorSessionRestoresRelativeSaveAsPaths(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	dir := t.TempDir()
	t.Chdir(dir)
	a := sessionTestApp(t, dir, true)
	a.EditorGroup.NewFileFromText("draft")
	if !a.EditorGroup.SaveAs("relative.txt") {
		t.Fatal("relative Save As failed")
	}
	a.persistEditorSession()
	abs := filepath.Join(dir, "relative.txt")
	tabs, err := config.LoadEditorSession(a.sessionWorkspaceKey)
	if err != nil || len(tabs) != 1 || tabs[0].Path != abs {
		t.Fatalf("saved relative path = %+v, %v", tabs, err)
	}
	if restored := sessionTestApp(t, dir, true); restored.EditorGroup.ActiveFilePath() != abs {
		t.Fatal("relative Save As was not restored")
	}
}

func TestDisabledRestoreTabsRetainsSavedSession(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	dir := t.TempDir()
	saved, temporary := filepath.Join(dir, "saved.txt"), filepath.Join(dir, "temporary.txt")
	for _, path := range []string{saved, temporary} {
		if err := os.WriteFile(path, []byte("content\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	enabled := sessionTestApp(t, dir, true)
	if err := enabled.EditorGroup.OpenFile(saved); err != nil {
		t.Fatal(err)
	}
	enabled.forceQuit()

	disabled := sessionTestApp(t, dir, false)
	if got := disabled.EditorGroup.ActiveFilePath(); got != "untitled" {
		t.Fatalf("disabled restore opened %q, want untitled", got)
	}
	if err := disabled.EditorGroup.OpenFile(temporary); err != nil {
		t.Fatal(err)
	}
	disabled.forceQuit()

	reEnabled := sessionTestApp(t, dir, true)
	if got := reEnabled.EditorGroup.ActiveFilePath(); got != saved {
		t.Errorf("re-enabled restore opened %q, want %q", got, saved)
	}
}
