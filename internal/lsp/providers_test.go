package lsp

import (
	"slices"
	"testing"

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
		if got := m.ownsEdit(tc.server, tc.edit); got != tc.want {
			t.Errorf("ownsEdit(%s, %v) = %v, want %v", tc.server, tc.edit, got, tc.want)
		}
	}
	if m.ownsDocument("tailwind", "/w/app.tsx") || !m.ownsDocument("typescript", "/w/app.tsx") {
		t.Error("only the first server by order should own app.tsx")
	}
}
