package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/highlight"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/term"
)

func withoutTokenTheme(t *testing.T) {
	previous := highlight.CurrentTokenTheme()
	highlight.SetTokenTheme(nil)
	t.Cleanup(func() { highlight.SetTokenTheme(previous) })
}

func TestSemanticTokensColorTheOpenDocument(t *testing.T) {
	withoutTokenTheme(t)
	a, _ := fakePullServersApp(t, false, "a.go")
	a.semanticTokens.Schedule(true)

	overlay := a.EditorGroup.Editor.DiffOverlay
	if overlay == nil {
		t.Fatal("semantic tokens were not applied")
	}
	spans := overlay.FgSpans[0]
	if len(spans) != 2 {
		t.Fatalf("foreground spans = %+v, want 2", spans)
	}
	if spans[0].Start != 0 || spans[0].End != 7 || spans[0].Style != term.StyleSyntaxKeyword {
		t.Errorf("keyword span = %+v", spans[0])
	}
	if spans[1].Start != 8 || spans[1].End != 9 || spans[1].Style != term.StyleSyntaxNamespace {
		t.Errorf("namespace span = %+v", spans[1])
	}
	if len(overlay.Spans) != 0 {
		t.Errorf("semantic tokens tinted lines: %+v", overlay.Spans)
	}
}

func TestSemanticTokensClearRemovesSpans(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	a.semanticTokens.Schedule(true)
	if a.EditorGroup.Editor.DiffOverlay == nil {
		t.Fatal("semantic tokens were not applied")
	}
	a.semanticTokens.Clear(paths[0])
	if got := a.EditorGroup.Editor.DiffOverlay; got != nil {
		t.Fatalf("overlay after clearing = %+v", got)
	}
}

func TestSemanticTokensClearRootIsScoped(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	a.semanticTokens.Schedule(true)
	key, ok := a.semanticTokens.applied[paths[0]]
	if !ok || a.EditorGroup.Editor.DiffOverlay == nil {
		t.Fatal("semantic tokens were not applied")
	}
	a.semanticTokens.ClearRoot(key.server, filepath.Join(key.root, "other"))
	if a.EditorGroup.Editor.DiffOverlay == nil {
		t.Fatal("another root's tokens were cleared")
	}
	a.semanticTokens.ClearRoot(key.server, key.root)
	if a.EditorGroup.Editor.DiffOverlay == nil {
		t.Fatal("the current client's tokens were cleared")
	}
	// A stop from a client the manager no longer runs must not clear the
	// tokens its replacement published.
	key.client = &lsp.Client{}
	a.semanticTokens.applied[paths[0]] = key
	a.semanticTokens.ClearRoot(key.server, key.root)
	if a.EditorGroup.Editor.DiffOverlay != nil {
		t.Fatal("stopped root's tokens were kept")
	}
}

func requireSemanticSpans(t *testing.T, a *App, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if a.EditorGroup.ActiveFilePath() != path && !a.EditorGroup.SwitchToTabByPath(path) {
			t.Fatalf("no tab for %s", path)
		}
		overlay := a.EditorGroup.Editor.DiffOverlay
		if overlay == nil || len(overlay.FgSpans[0]) == 0 {
			t.Fatalf("no semantic colors for %s", path)
		}
		spans := overlay.FgSpans[0]
		if last := spans[len(spans)-1]; last.Start != 8 || last.End != 9 || last.Style != term.StyleSyntaxNamespace {
			t.Fatalf("missing namespace for %s: %+v", path, spans)
		}
	}
}

func TestSemanticTokensReturnAfterInlineDiff(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := fakePullServersApp(t, false, "a.go")
	repo := &baselineRepository{testSCMRepository: testSCMRepository{root: filepath.Dir(paths[0])}}
	a.Repository.Close()
	a.Repository = NewRepositoryState(NewChangesPanelWithProvider(&testSCMProvider{repo: repo}, repo.Root()), []string{repo.Root()})
	t.Cleanup(a.Repository.Close)
	a.SyncRepositoryBranch()
	a.semanticTokens.Schedule(true)
	requireSemanticSpans(t, a, paths...)
	a.ToggleInlineDiff()
	if !a.EditorGroup.IsInlineDiffActive() {
		t.Fatal("inline diff did not open")
	}
	a.ToggleInlineDiff()
	if a.EditorGroup.IsInlineDiffActive() {
		t.Fatal("inline diff did not close")
	}
	requireSemanticSpans(t, a, paths...)
}

func TestSemanticTokensRefreshAllColorsEveryDocument(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := fakePullServersApp(t, false, "b.go", "a.go")
	a.semanticTokens.RefreshAll()
	requireSemanticSpans(t, a, paths...)
}

func TestSemanticTokensServerRefreshColorsEveryDocument(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := fakePullServersApp(t, false, "b.go", "a.go")
	a.semanticTokens.Refresh("go")
	requireSemanticSpans(t, a, paths...)
}

func TestSemanticTokensServerRefreshCoalescesAndKeepsColors(t *testing.T) {
	withoutTokenTheme(t)
	logPath := filepath.Join(t.TempDir(), "semantic.log")
	t.Setenv(fakeSemanticLogEnv, logPath)
	a, paths := fakePullServersApp(t, false, "b.go", "c.ts", "a.go")
	a.semanticTokens.RefreshAll()
	requireSemanticSpans(t, a, paths...)
	requireNoError(t, os.Truncate(logPath, 0))
	drain := queueTaskDelivery(t, a)
	for range 5000 {
		a.semanticTokens.Refresh("go")
	}
	requireSemanticSpans(t, a, paths...)
	drain()
	requireSemanticSpans(t, a, paths...)
	data, err := os.ReadFile(logPath)
	requireNoError(t, err)
	got := strings.Fields(string(data))
	slices.Sort(got)
	if !slices.Equal(got, []string{"a.go", "b.go"}) {
		t.Fatalf("full requests after refresh burst = %v", got)
	}
}

func TestSemanticTokensRefreshKeepsOtherServersActiveRequest(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := fakePullServersApp(t, false, "a.go")
	drain := queueTaskDelivery(t, a)
	a.semanticTokens.Schedule(false)
	a.semanticTokens.Refresh("other-server")
	drain()
	requireSemanticSpans(t, a, paths...)
}

func TestSemanticTokensDisabledDoNotRequest(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "semantic.log")
	t.Setenv(fakeSemanticLogEnv, logPath)
	a, _ := fakePullServersApp(t, false, "a.go")
	disabled := false
	a.Settings.LSP.SemanticTokens = &disabled
	a.semanticTokens.Schedule(true)
	if data, err := os.ReadFile(logPath); err == nil && len(data) > 0 {
		t.Fatalf("disabled semantic tokens requested: %s", data)
	}
}

func TestSemanticTokenDecorationsDropDefaultStyles(t *testing.T) {
	withoutTokenTheme(t)
	decos := semanticTokenDecorations([]lsp.SemanticToken{
		{Line: 0, Start: 0, Length: 3, Type: "keyword"},
		// A type the theme does not color keeps the grammar's style.
		{Line: 0, Start: 4, Length: 2, Type: "unknownType"},
		{Line: 1, Start: 0, Length: 0, Type: "keyword"},
	})
	if len(decos) != 1 {
		t.Fatalf("decorations = %+v, want 1", decos)
	}
	d := decos[0]
	if d.StartLine != 0 || d.StartCol != 0 || d.EndLine != 0 || d.EndCol != 3 ||
		!d.Text || !d.Foreground || d.Style != term.StyleSyntaxKeyword {
		t.Errorf("decoration = %+v", d)
	}
}
