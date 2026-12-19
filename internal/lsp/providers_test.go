package lsp

import (
	"slices"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
)

func TestProviders(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"typescript": {Languages: map[string]string{".tsx": "typescriptreact", ".ts": "typescript"}},
		"tailwind":   {Languages: map[string]string{".tsx": "typescriptreact", ".css": "css"}, Order: 1},
		"eslint":     {Languages: map[string]string{".tsx": "jsx"}, Order: 1},
		"go":         {},
	}})
	for _, tc := range []struct {
		path, lang string
		want       []Provider
	}{
		{"app.TSX", "TSX", []Provider{{"typescript", "typescriptreact"}, {"eslint", "jsx"}, {"tailwind", "typescriptreact"}}},
		{"app.ts", "TypeScript", []Provider{{"typescript", "typescript"}}},
		{"site.css", "CSS", []Provider{{"tailwind", "css"}}},
		{"main.go", "Go", []Provider{{"go", "go"}}},
		{"notes.txt", "Text", nil},
	} {
		if got := m.Providers(tc.path, tc.lang); !slices.Equal(got, tc.want) {
			t.Errorf("providers for %s = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestExcludedFilesHaveNoProviders(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"yaml": {Languages: map[string]string{".yaml": "yaml"}},
	}})
	m.Excludes = func(server, path string) bool {
		return path == "/w/charts/values.yaml"
	}
	if got := m.Providers("/w/charts/values.yaml", "YAML"); len(got) != 0 {
		t.Fatalf("excluded providers = %v", got)
	}
	if _, _, ok := m.ResolveLanguage("/w/other/values.yaml", "YAML"); !ok {
		t.Fatal("unexcluded file should resolve")
	}
	if m.ExcludesAny("/w/other/values.yaml") || !m.ExcludesAny("/w/charts/values.yaml") {
		t.Fatal("ExcludesAny is wrong")
	}
	// An excluded file must not be owned, so a server's workspace edits
	// must not be applied to it.
	if m.ownsDocument("yaml", "/w/charts/values.yaml") {
		t.Fatal("an excluded file is not owned by its server")
	}
}

func TestExcludedFilesRejectDiagnostics(t *testing.T) {
	m := fakeServerManager(t, "ok")
	t.Cleanup(m.Shutdown)
	cfg := m.config.Servers["fake"]
	cfg.Languages = map[string]string{".yaml": "yaml"}
	m.config.Servers["fake"] = cfg
	m.Excludes = func(server, path string) bool {
		return path == "/w/charts/values.yaml" || path == "/w/generated/noext"
	}
	var paths []string
	m.OnDiagnostics = func(server, root string, client *Client, params PublishDiagnosticsParams) {
		paths = append(paths, params.URI)
	}
	c, err := m.ClientForLanguage("fake", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/w/charts/values.yaml", "/w/generated/noext", "/w/other/values.yaml", "/w/README"} {
		c.OnDiagnostics(PublishDiagnosticsParams{URI: FileURI(path)})
	}
	// /w/README has no configured extension: workspace diagnostics for it
	// stay accepted, unlike the explicitly excluded files.
	if !slices.Equal(paths, []string{FileURI("/w/other/values.yaml"), FileURI("/w/README")}) {
		t.Fatalf("accepted diagnostics for %v", paths)
	}
}

func TestExcludesAnyEvaluatesGlobalPatternsWithoutServers(t *testing.T) {
	settings := config.LSPSettings{
		Ignore:  []string{"charts/**"},
		Servers: map[string]config.LSPServerConfig{},
	}
	m := NewManager(&settings)
	m.Excludes = func(server, path string) bool { return settings.LSPExcluded(server, path, "/w") }
	if !m.ExcludesAny("/w/charts/values.yaml") {
		t.Fatal("global exclusion must apply with no servers configured")
	}
	if m.ExcludesAny("/w/other/values.yaml") {
		t.Fatal("unmatched file must not be excluded")
	}
}

func TestFallbackExclusionsUseRequestingServer(t *testing.T) {
	settings := config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"yaml": {Ignore: []string{"charts/**"}},
		"go":   {},
	}}
	m := NewManager(&settings)
	m.Excludes = func(server, path string) bool { return settings.LSPExcluded(server, path, "/w") }
	if !m.ownsDocument("go", "/w/charts/README") {
		t.Fatal("yaml's ignore must not remove go's ownership of an unrelated file")
	}
	if m.ownsDocument("yaml", "/w/charts/README") {
		t.Fatal("yaml must not own a file it ignores")
	}
	if !m.acceptsDiagnostics("go", "/w/charts/README") {
		t.Fatal("yaml's ignore must not reject go's diagnostics")
	}
	if m.acceptsDiagnostics("yaml", "/w/charts/README") {
		t.Fatal("yaml must not publish diagnostics for an ignored file")
	}
}

func TestProvidersWithEqualOrderSortByKey(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"typescript": {Languages: map[string]string{".tsx": "typescriptreact"}},
		"tailwind":   {Languages: map[string]string{".tsx": "typescriptreact"}},
	}})
	for range 20 {
		if server, _, _ := m.ResolveLanguage("app.tsx", "TSX"); server != "tailwind" {
			t.Fatalf("owner = %q, want tailwind", server)
		}
	}
}

func TestOwnership(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"typescript": {Languages: map[string]string{".tsx": "typescriptreact"}},
		"tailwind":   {Languages: map[string]string{".tsx": "typescriptreact", ".css": "css"}, Order: 1},
	}})
	tsx, css := FileURI("/w/app.tsx"), FileURI("/w/site.css")
	doc := func(uri string) DocumentChange {
		return DocumentChange{TextDocument: VersionedTextDocumentIdentifier{URI: uri}}
	}
	for _, tc := range []struct {
		server string
		edit   WorkspaceEdit
		want   bool
	}{
		{"typescript", WorkspaceEdit{Changes: map[string][]TextEdit{tsx: nil}}, true},
		{"tailwind", WorkspaceEdit{Changes: map[string][]TextEdit{tsx: nil}}, false},
		{"tailwind", WorkspaceEdit{Changes: map[string][]TextEdit{css: nil}}, true},
		{"tailwind", WorkspaceEdit{DocumentChanges: []DocumentChange{doc(css), doc(tsx)}}, false},
		{"typescript", WorkspaceEdit{DocumentChanges: []DocumentChange{doc(tsx)}, Changes: map[string][]TextEdit{css: nil}}, true},
	} {
		if got := m.OwnsEdit(tc.server, tc.edit); got != tc.want {
			t.Errorf("OwnsEdit(%s, %v) = %v, want %v", tc.server, tc.edit, got, tc.want)
		}
	}
	if m.ownsDocument("tailwind", "/w/app.tsx") || !m.ownsDocument("typescript", "/w/app.tsx") {
		t.Error("only the first server by order should own app.tsx")
	}
}

func TestAdditionalServerCanPublishDiagnostics(t *testing.T) {
	m := fakeServerManager(t, "ok")
	t.Cleanup(m.Shutdown)
	cfg := m.config.Servers["fake"]
	cfg.Languages = map[string]string{".tsx": "typescriptreact"}
	cfg.Order = 1
	m.config.Servers["fake"] = cfg
	m.config.Servers["typescript"] = config.LSPServerConfig{Languages: map[string]string{".tsx": "typescriptreact", ".ts": "typescript"}}
	var paths []string
	m.OnDiagnostics = func(server, root string, client *Client, params PublishDiagnosticsParams) {
		paths = append(paths, params.URI)
	}
	c, err := m.ClientForLanguage("fake", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/w/app.tsx", "/w/app.ts", "/w/config.txt"} {
		c.OnDiagnostics(PublishDiagnosticsParams{URI: FileURI(path)})
	}
	if !slices.Equal(paths, []string{FileURI("/w/app.tsx"), FileURI("/w/config.txt")}) {
		t.Fatalf("accepted diagnostics for %v", paths)
	}
}

func TestFailureReportsOnlyTheExitedRoot(t *testing.T) {
	m := fakeServerManager(t, "ok")
	t.Cleanup(m.Shutdown)
	failed := make(chan string, 2)
	m.OnRootFailed = func(server, root string) { failed <- root }
	dir := t.TempDir()
	c, err := m.ClientForLanguage("fake", dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ClientForLanguage("fake", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := c.notify("exit", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-failed:
		if got != dir || m.State("fake") != ServerReady {
			t.Fatalf("failed root = %s, state = %v", got, m.State("fake"))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing root failure notification while another client was ready")
	}
}

func TestRootFailureAfterStartupDiagnostics(t *testing.T) {
	m := fakeServerManager(t, "publish-and-exit")
	t.Cleanup(m.Shutdown)
	dir := t.TempDir()
	published := make(chan *Client, 1)
	m.OnDiagnostics = func(server, root string, client *Client, _ PublishDiagnosticsParams) {
		if m.IsCurrentClient(server, root, client) {
			published <- client
		}
	}
	var failed []string
	m.OnRootFailed = func(server, root string) { failed = append(failed, root) }
	if _, err := m.ClientForLanguage("fake", dir); err == nil {
		t.Fatal("initialization unexpectedly succeeded")
	}
	if !slices.Equal(failed, []string{dir}) {
		t.Fatalf("failed roots = %v, want only %s", failed, dir)
	}
	select {
	case client := <-published:
		if m.IsCurrentClient("fake", dir, client) {
			t.Fatal("failed client still accepts diagnostics")
		}
	default:
		t.Fatal("missing diagnostics during initialization")
	}
}

func TestProvidersKeepKeyMatchedServerBesideExtensionServers(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"java":  {},
		"ctags": {Languages: map[string]string{".java": "java"}, Order: 1},
	}})
	want := []Provider{{"java", "java"}, {"ctags", "java"}}
	if got := m.Providers("/w/App.java", "Java"); !slices.Equal(got, want) {
		t.Fatalf("providers = %v, want %v", got, want)
	}
	if server, _, _ := m.ResolveLanguage("/w/App.java", "Java"); server != "java" {
		t.Errorf("owner = %q, want java", server)
	}
}

func TestServerMessagesSeeKeyMatchedServer(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"java":  {},
		"ctags": {Languages: map[string]string{".java": "java"}, Order: 1},
	}})
	m.LanguageOf = func(string) string { return "Java" }
	unopened := "/w/Other.java"
	if !m.ownsDocument("java", unopened) || m.ownsDocument("ctags", unopened) {
		t.Error("java should own a file it never opened, ahead of ctags")
	}
	if !m.acceptsDiagnostics("java", unopened) || !m.acceptsDiagnostics("ctags", unopened) {
		t.Error("both servers should publish diagnostics for the file")
	}
}

func TestServerMessagesFollowTheDocumentLanguage(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"c":   {},
		"c++": {},
	}})
	m.LanguageOf = func(string) string { return "C" }
	m.Providers("/w/x.h", "C++")
	if !m.ownsDocument("c++", "/w/x.h") || m.ownsDocument("c", "/w/x.h") {
		t.Error("the language the file was opened with should decide its owner")
	}
	m.Providers("/w/x.h", "")
	if !m.ownsDocument("c", "/w/x.h") || m.ownsDocument("c++", "/w/x.h") {
		t.Error("a file that lost its language should fall back to its file name")
	}
}
