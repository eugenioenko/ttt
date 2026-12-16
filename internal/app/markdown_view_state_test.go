package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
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

func TestMarkdownPreviewSourceNavigationAndSessionRestore(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	dir := t.TempDir()
	path := filepath.Join(dir, "readme.md")
	requireNoError(t, os.WriteFile(path, []byte(strings.Repeat("text line\n", 80)), 0600))
	requireNoError(t, config.SaveState(config.State{MarkdownPreview: true}))
	target := FileTarget{Path: path, Line: 40, Col: 3}
	a := sessionTestApp(t, dir, true, target)
	a.ApplyFileTargets([]FileTarget{target})
	if line, col := a.EditorGroup.ActiveCursor(); !a.EditorGroup.IsEditorActive() || line != 39 || col != 2 {
		t.Fatalf("explicit target: source=%v cursor=%d:%d", a.EditorGroup.IsEditorActive(), line, col)
	}
	a.EditorGroup.ToggleMarkdownPreview()
	a.NavigateToSearchMatch(path, 20, 4)
	if line, col := a.EditorGroup.ActiveCursor(); !a.EditorGroup.IsEditorActive() || line != 19 || col != 4 {
		t.Fatalf("search navigation: source=%v cursor=%d:%d", a.EditorGroup.IsEditorActive(), line, col)
	}
	if !config.LoadState().MarkdownPreview {
		t.Fatal("source navigation overwrote the preview default")
	}
	a.persistEditorSession()
	restored := sessionTestApp(t, dir, true)
	if restored.EditorGroup.IsEditorActive() {
		t.Fatal("restoring the session cursor switched preview to source")
	}
	if line, col := restored.EditorGroup.ActiveCursor(); line != 19 || col != 4 {
		t.Fatalf("restored cursor = %d:%d", line, col)
	}
	restored.EditorGroup.CloseTab()
	if !restored.EditorGroup.ReopenClosedTab() || restored.EditorGroup.IsEditorActive() {
		t.Fatal("reopening a closed tab did not retain the preview default")
	}
}

func TestWorkspaceEditsApplyToRestoredMarkdownPreview(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	requireNoError(t, config.SaveState(config.State{MarkdownPreview: true}))
	a, dir := workspaceEditTestApp(t, map[string]string{"main.go": "old\n", "readme.md": "old\n"})
	mainPath, mdPath := filepath.Join(dir, "main.go"), filepath.Join(dir, "readme.md")
	requireNoError(t, a.EditorGroup.OpenFile(mainPath))
	a.EditorGroup.CommitActiveTab()
	count, applied := a.applyWorkspaceEditBatches([]lsp.FileEdits{
		{URI: FileURI(mainPath), Edits: []lsp.TextEdit{utf16Edit(0, 0, 3, "new")}},
		{URI: FileURI(mdPath), Edits: []lsp.TextEdit{utf16Edit(0, 0, 3, "new")}},
	}, false)
	if count != 2 || !applied {
		t.Fatalf("workspace edit result = %d/%v", count, applied)
	}
	for _, path := range []string{mainPath, mdPath} {
		if buf := a.EditorGroup.BufferForPath(path); buf == nil || buf.Lines[0] != "new" {
			t.Fatalf("workspace edit did not update %s", path)
		}
	}
	a.EditorGroup.SwitchToTabByPath(mdPath)
	if a.EditorGroup.IsEditorActive() || !config.LoadState().MarkdownPreview {
		t.Fatal("programmatic edits changed the preview or its remembered default")
	}
	a.EditorGroup.ShowMarkdownSource()
	a.EditorGroup.Undo()
	if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != "old" {
		t.Fatalf("undo = %q, want old", got)
	}
}
