package app

import (
	"os"
	"path/filepath"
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

func TestSemanticTokensRefreshAllColorsEveryDocument(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "b.go", "a.go")
	a.semanticTokens.RefreshAll()
	for _, path := range paths {
		if _, ok := a.semanticTokens.applied[path]; !ok {
			t.Errorf("no tokens requested for %s", path)
		}
	}
}

func TestSemanticTokensServerRefreshColorsEveryDocument(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "b.go", "a.go")
	a.semanticTokens.RefreshAll()
	key, ok := a.semanticTokens.applied[paths[0]]
	if !ok {
		t.Fatal("semantic tokens were not applied")
	}
	a.semanticTokens.ClearAll()
	a.semanticTokens.Refresh(key.server)
	for _, path := range paths {
		if _, ok := a.semanticTokens.applied[path]; !ok {
			t.Errorf("server refresh skipped %s", path)
		}
	}
}

func TestSemanticTokensRefreshKeepsOtherServersActiveRequest(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	a.semanticTokens.Refresh("other-server")
	if _, ok := a.semanticTokens.applied[paths[0]]; !ok {
		t.Fatal("the active document's request was cancelled without replacement")
	}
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
