package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/workspace"
)

func TestMarkdownViewStateSharedAcrossFilesAndRestarts(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	dir := t.TempDir()
	first, second, plain := filepath.Join(dir, "first.md"), filepath.Join(dir, "second.md"), filepath.Join(dir, "plain.txt")
	for _, path := range []string{first, second, plain} {
		if err := os.WriteFile(path, []byte("# Heading\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	start := func(enabled bool, files ...FileTarget) *App {
		cfg := config.AppConfig{Settings: config.DefaultSettings(), Theme: config.DefaultTheme()}
		cfg.Settings.Markdown.RememberViewState = enabled
		borders := BuildBorderSet(cfg.Theme.Borders)
		a := BuildAppFromConfig(&cfg, &borders, workspace.New([]string{dir}), files)
		t.Cleanup(a.CloseTasks)
		return a
	}
	open := func(g *ui.EditorGroupWidget, path string, preview bool) {
		t.Helper()
		if err := g.OpenFile(path); err != nil {
			t.Fatal(err)
		}
		g.CommitActiveTab()
		if g.IsEditorActive() == preview {
			t.Fatalf("%s preview = %v, want %v", path, !g.IsEditorActive(), preview)
		}
	}
	a := start(true)
	open(a.EditorGroup, first, false)
	a.EditorGroup.ToggleMarkdownPreview()
	if !config.LoadState().MarkdownPreview {
		t.Fatal("preview choice was not saved")
	}
	open(a.EditorGroup, second, true)
	open(a.EditorGroup, plain, false)
	a.EditorGroup.SwitchToTabByPath(second)
	a.EditorGroup.ToggleMarkdownPreview()
	a.EditorGroup.SwitchToTabByPath(first)
	if a.EditorGroup.IsEditorActive() {
		t.Fatal("changing the default changed an already-open tab")
	}
	a.EditorGroup.CloseTab()
	open(a.EditorGroup, first, false)
	if config.LoadState().MarkdownPreview {
		t.Fatal("returning to source did not save the source choice")
	}
	a.EditorGroup.ToggleMarkdownPreview()
	restarted := start(true, FileTarget{Path: second})
	if restarted.EditorGroup.IsEditorActive() {
		t.Fatal("explicit startup file did not use the saved preview choice")
	}
	right := restarted.newEditorGroupLike(restarted.EditorGroup)
	if !restarted.EditorGroup.CloneActiveTabTo(right) || right.IsEditorActive() {
		t.Fatal("new split did not use the saved preview choice")
	}
	right.ToggleMarkdownPreview()
	open(restarted.EditorGroup, first, false)
	if config.LoadState().MarkdownPreview {
		t.Fatal("a choice made in another split was not saved")
	}
	restarted.EditorGroup.ToggleMarkdownPreview()
	disabled := start(false, FileTarget{Path: second})
	if !disabled.EditorGroup.IsEditorActive() {
		t.Fatal("disabled option restored preview at startup")
	}
	disabled.EditorGroup.ToggleMarkdownPreview()
	disabled.EditorGroup.ToggleMarkdownPreview()
	if !config.LoadState().MarkdownPreview {
		t.Fatal("disabled option overwrote the remembered choice")
	}
	open(disabled.EditorGroup, first, false)
	s := *disabled.Settings
	s.Markdown.RememberViewState = true
	disabled.ApplySettings(s)
	if !disabled.EditorGroup.IsEditorActive() {
		t.Fatal("enabling the option changed an already-open tab")
	}
	disabled.EditorGroup.CloseTab()
	open(disabled.EditorGroup, first, true)
}
