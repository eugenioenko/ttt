package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/config/langtools"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func withoutTokenTheme(t *testing.T) {
	previous := highlight.CurrentTokenTheme()
	highlight.SetTokenTheme(nil)
	t.Cleanup(func() { highlight.SetTokenTheme(previous) })
}

func semanticTokensApp(t *testing.T, names ...string) (*App, []string) {
	t.Helper()
	settings := config.DefaultSettings()
	settings.LSP.SemanticTokens = boolPtr(true)
	return fakePullServersAppWithSettings(t, settings, false, names...)
}

func TestSemanticTokensColorTheOpenDocument(t *testing.T) {
	withoutTokenTheme(t)
	a, _ := semanticTokensApp(t, "a.go")
	a.semanticTokens.Schedule(true)

	overlay := a.EditorGroup.Editor.DiffOverlay
	if overlay == nil {
		t.Fatal("semantic tokens were not applied")
	}
	spans := overlay.FgSpans[0]
	if len(spans) != 1 || spans[0].Start != 8 || spans[0].End != 9 || spans[0].Style != term.StyleSyntaxNamespace {
		t.Fatalf("foreground spans = %+v, want only the namespace", spans)
	}
	if len(overlay.Spans) != 0 {
		t.Errorf("semantic tokens tinted lines: %+v", overlay.Spans)
	}
}

func TestSemanticTokensClearRemovesSpans(t *testing.T) {
	a, paths := semanticTokensApp(t, "a.go")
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
	a, paths := semanticTokensApp(t, "a.go")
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

func requireSemanticSpans(t *testing.T, a *App, want term.Style, paths ...string) {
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
		if last := spans[len(spans)-1]; last.Start != 8 || last.End != 9 || last.Style != want {
			t.Fatalf("missing style %v for %s: %+v", want, path, spans)
		}
	}
}

func TestSemanticTokensReturnAfterInlineDiff(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := semanticTokensApp(t, "a.go")
	repo := &baselineRepository{testSCMRepository: testSCMRepository{root: filepath.Dir(paths[0])}}
	a.Repository.Close()
	a.Repository = NewRepositoryState(NewChangesPanelWithProvider(&testSCMProvider{repo: repo}, repo.Root()), []string{repo.Root()})
	t.Cleanup(a.Repository.Close)
	a.SyncRepositoryBranch()
	a.semanticTokens.Schedule(true)
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
	a.ToggleInlineDiff()
	if !a.EditorGroup.IsInlineDiffActive() {
		t.Fatal("inline diff did not open")
	}
	a.ToggleInlineDiff()
	if a.EditorGroup.IsInlineDiffActive() {
		t.Fatal("inline diff did not close")
	}
	requireSemanticSpans(t, a, term.StyleSyntaxVariable, paths...)
}

func TestSemanticTokensRefreshAllColorsEveryDocument(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := semanticTokensApp(t, "b.go", "a.go")
	a.semanticTokens.RefreshAll()
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
}

func TestSemanticTokensServerRefreshColorsEveryDocument(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := semanticTokensApp(t, "b.go", "a.go")
	a.semanticTokens.Refresh("go")
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
}

func TestSemanticTokensServerRefreshCoalescesAndKeepsColors(t *testing.T) {
	withoutTokenTheme(t)
	logPath := filepath.Join(t.TempDir(), "semantic.log")
	t.Setenv(fakeSemanticLogEnv, logPath)
	a, paths := semanticTokensApp(t, "b.go", "c.ts", "a.go")
	a.semanticTokens.RefreshAll()
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
	requireNoError(t, os.Truncate(logPath, 0))
	drain := queueTaskDelivery(t, a)
	for range 5000 {
		a.semanticTokens.Refresh("go")
	}
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
	drain()
	requireSemanticSpans(t, a, term.StyleSyntaxVariable, paths[0], paths[2])
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths[1])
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
	a, paths := semanticTokensApp(t, "a.go")
	drain := queueTaskDelivery(t, a)
	a.semanticTokens.Schedule(false)
	a.semanticTokens.Refresh("other-server")
	drain()
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
}

func TestSemanticTokensUseReloadedText(t *testing.T) {
	withoutTokenTheme(t)
	logPath := filepath.Join(t.TempDir(), "sync.jsonl")
	t.Setenv(fakePullSyncLogEnv, logPath)
	a, paths := semanticTokensApp(t, "a.go")
	path := paths[0]
	for i, text := range []string{"package b", "package c"} {
		requireNoError(t, os.WriteFile(path, []byte(text), 0600))
		if i == 0 {
			requireNoError(t, a.EditorGroup.OpenFile(path))
		} else if !a.EditorGroup.ReloadFile(path) {
			t.Fatal("reload failed")
		}
		data, err := os.ReadFile(logPath)
		requireNoError(t, err)
		if !strings.Contains(string(data), text) || a.semanticTokens.applied[path].version != i+2 {
			t.Fatalf("tokens applied before syncing %q: %s", text, data)
		}
	}
}

func TestSemanticTokensRefreshLetsRunningRequestFinish(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := semanticTokensApp(t, "a.go")
	a.semanticTokens.Schedule(true)
	task := a.semanticTokens.requests[paths[0]]
	queue := make(chan func(), 4)
	task.SetPost(func(fn func()) error { queue <- fn; return nil })
	defer task.Stop()
	deliver := func() func() {
		t.Helper()
		select {
		case fn := <-queue:
			return fn
		case <-time.After(5 * time.Second):
			t.Fatal("token request did not finish")
			return nil
		}
	}
	a.semanticTokens.Refresh("go")
	first := deliver()
	a.semanticTokens.Refresh("go")
	a.semanticTokens.Refresh("go")
	first()
	requireSemanticSpans(t, a, term.StyleSyntaxVariable, paths...)
	deliver()()
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
	if task.Pending() {
		t.Fatal("more than one follow-up queued")
	}
}

func TestSemanticTokensDisableAfterStartupWithOptIn(t *testing.T) {
	withoutTokenTheme(t)
	a, paths := semanticTokensApp(t, "a.go")
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.semanticTokens.Schedule(true)
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
	a.ToggleLSPSemanticTokens()
	if a.EditorGroup.Editor.DiffOverlay != nil {
		t.Fatal("disabling a saved opt-in left semantic colors on screen")
	}
}

func TestSemanticTokensOptInAcrossOpenFiles(t *testing.T) {
	withoutTokenTheme(t)
	dir := t.TempDir()
	logPath := filepath.Join(dir, "semantic.log")
	t.Setenv(fakeSemanticLogEnv, logPath)
	requireNoError(t, os.WriteFile(logPath, nil, 0600))
	a, paths := fakePullServersApp(t, false, "b.go", "a.go")
	a.settingsFile = filepath.Join(dir, "settings.json")
	requireNoRequests := func() {
		t.Helper()
		a.semanticTokens.Schedule(true)
		a.semanticTokens.RefreshAll()
		a.semanticTokens.Refresh("go")
		data, err := os.ReadFile(logPath)
		requireNoError(t, err)
		if len(data) > 0 {
			t.Fatalf("disabled semantic tokens requested: %s", data)
		}
	}

	requireNoRequests()
	a.ToggleLSPSemanticTokens()
	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)

	requireNoError(t, os.Truncate(logPath, 0))
	a.ToggleLSPSemanticTokens()
	for _, path := range paths {
		if !a.EditorGroup.SwitchToTabByPath(path) || a.EditorGroup.Editor.DiffOverlay != nil {
			t.Fatalf("expected tab without semantic colors for %s", path)
		}
	}
	requireNoRequests()
}

func TestSemanticTokenDecorationsDropDefaultStyles(t *testing.T) {
	withoutTokenTheme(t)
	decos := semanticTokenDecorations(nil, []lsp.SemanticToken{
		{Line: 0, Start: 0, Length: 3, Type: "function"},
		// A type the theme does not color keeps the grammar's style.
		{Line: 0, Start: 4, Length: 2, Type: "unknownType"},
		{Line: 1, Start: 0, Length: 0, Type: "function"},
	}, nil)
	if len(decos) != 1 {
		t.Fatalf("decorations = %+v, want 1", decos)
	}
	d := decos[0]
	if d.StartLine != 0 || d.StartCol != 0 || d.EndLine != 0 || d.EndCol != 3 ||
		!d.Text || !d.Foreground || d.Style != term.StyleSyntaxFunction {
		t.Errorf("decoration = %+v", d)
	}
}

func TestSemanticTokenDecorationsRespectGrammarAndModifiers(t *testing.T) {
	withoutTokenTheme(t)
	theme := config.DefaultTheme()
	theme.Default.Fg = "#abb2bf"
	theme.TokenColors = []config.TokenColor{
		{Scope: config.TokenScopes{"variable"}, Settings: config.TokenSettings{Foreground: "#e06c75"}},
		{Scope: config.TokenScopes{"variable.other.constant"}, Settings: config.TokenSettings{Foreground: "#e5c07b"}},
		{Scope: config.TokenScopes{"support.function"}, Settings: config.TokenSettings{Foreground: "#56b6c2"}},
		{Scope: config.TokenScopes{"entity.name.function", "keyword", "string", "keyword.operator"}, Settings: config.TokenSettings{Foreground: "#c678dd"}},
		{Scope: config.TokenScopes{"entity.name.type"}, Settings: config.TokenSettings{Foreground: theme.Default.Fg}},
	}
	screen := term.NewTcellScreenFrom(nil)
	ApplyThemeStyles(screen, theme)
	decos := semanticTokenDecorations(screen, []lsp.SemanticToken{
		{Length: 1, Type: "variable"},
		{Start: 1, Length: 1, Type: "variable", Readonly: true},
		{Start: 2, Length: 1, Type: "variable", DefaultLibrary: true},
		{Start: 3, Length: 1, Type: "function", DefaultLibrary: true},
		{Start: 4, Length: 1, Type: "function"},
		{Start: 5, Length: 1, Type: "type"},
		{Start: 6, Length: 1, Type: "keyword"},
		{Start: 7, Length: 1, Type: "string"},
		{Start: 8, Length: 1, Type: "operator"},
	}, nil)
	want := map[int]string{0: "#E06C75", 1: "#E5C07B", 3: "#56B6C2", 4: "#C678DD"}
	if len(decos) != len(want) {
		t.Fatalf("decorations = %+v, want colors at %v", decos, want)
	}
	styles := screen.GetStyleMap()
	for _, d := range decos {
		if got := styles[d.Style].GetForeground().CSS(); got != want[d.StartCol] {
			t.Errorf("column %d = %s, want %s", d.StartCol, got, want[d.StartCol])
		}
	}
}

func TestSemanticTokenDecorationsKeepFontStylesAtTheDefaultColor(t *testing.T) {
	tokens := []lsp.SemanticToken{
		{Length: 1, Type: "parameter"},
		{Start: 1, Length: 1, Type: "variable"},
	}
	plain := "#abb2bf"
	italic := "italic"
	named := config.DefaultTheme()
	named.TokenColors = nil
	named.Default.Fg = plain
	named.Syntax.Variable = config.StyleDef{Fg: plain}
	named.Syntax.Parameter = config.StyleDef{Fg: plain, Italic: true}
	withRule := func(settings config.TokenSettings) config.ThemeConfig {
		theme := config.DefaultTheme()
		theme.Default.Fg = plain
		theme.TokenColors = []config.TokenColor{{Scope: config.TokenScopes{"variable.parameter"}, Settings: settings}}
		return theme
	}
	for _, test := range []struct {
		name  string
		theme config.ThemeConfig
		want  int
	}{
		{"named style", named, 1},
		{"token color", withRule(config.TokenSettings{Foreground: plain, FontStyle: &italic}), 1},
		{"font style only", withRule(config.TokenSettings{FontStyle: &italic}), 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			withoutTokenTheme(t)
			screen := term.NewTcellScreenFrom(nil)
			ApplyThemeStyles(screen, test.theme)
			decos := semanticTokenDecorations(screen, tokens, nil)
			if len(decos) != test.want {
				t.Fatalf("decorations = %+v, want %d", decos, test.want)
			}
			if test.want == 1 && (decos[0].StartCol != 0 || !screen.GetStyleMap()[decos[0].Style].HasItalic()) {
				t.Errorf("decoration = %+v, want an italic parameter", decos[0])
			}
		})
	}
}

func TestSemanticTokenDecorationsUseServerMapping(t *testing.T) {
	withoutTokenTheme(t)
	kinds := map[string]highlight.SemanticTokenKind{
		"const":     {Type: "variable", Readonly: true},
		"namespace": {},
	}
	decos := semanticTokenDecorations(nil, []lsp.SemanticToken{
		{Length: 1, Type: "const"},
		{Start: 1, Length: 1, Type: "namespace"},
		{Start: 2, Length: 1, Type: "function"},
	}, kinds)
	if len(decos) != 2 || decos[0].Style != term.StyleSyntaxReadonlyVariable || decos[1].Style != term.StyleSyntaxFunction {
		t.Fatalf("decorations = %+v, want a mapped constant and a function", decos)
	}
}

func TestSemanticTokenMappingFromServerSettings(t *testing.T) {
	withoutTokenTheme(t)
	t.Setenv(fakePullCapabilitiesEnv, `{"semanticTokensProvider":{"legend":{"tokenTypes":["keyword","module","module","lifetime"]},"full":true}}`)
	settings := config.DefaultSettings()
	settings.LSP.SemanticTokens = boolPtr(true)
	settings.LSP.Servers["go"] = config.LSPServerConfig{SemanticTokenTypes: map[string]string{"module": "namespace"}}
	a, paths := fakePullServersAppWithSettings(t, settings, false, "a.go")
	a.Output = ui.NewOutputWidget()
	a.semanticTokens.Schedule(true)
	a.semanticTokens.Schedule(true)

	requireSemanticSpans(t, a, term.StyleSyntaxNamespace, paths...)
	var notices []string
	for _, line := range a.Output.Lines {
		if strings.Contains(line.Message, "semantic token types") {
			notices = append(notices, line.PluginName+" "+line.Message)
		}
	}
	if want := []string{"lsp:go semantic token types without a mapping: lifetime"}; !slices.Equal(notices, want) {
		t.Errorf("notices = %q, want %q", notices, want)
	}
}

func TestCatalogSemanticTokenTypesAreValid(t *testing.T) {
	tools, err := langtools.Tools()
	requireNoError(t, err)
	mapped := 0
	for _, tool := range tools {
		for name, target := range tool.SemanticTokenTypes {
			mapped++
			if highlight.IsSemanticTokenType(name) {
				t.Errorf("%s remaps the standard type %q", tool.ID, name)
			}
			if _, ok := highlight.ParseSemanticTokenKind(target); !ok {
				t.Errorf("%s maps %q to the invalid %q", tool.ID, name, target)
			}
		}
	}
	if mapped == 0 {
		t.Error("the catalog maps no semantic token types")
	}
}
