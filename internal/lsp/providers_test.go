package lsp

import (
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
)

func TestProviders(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"typescript": {Languages: map[string]string{".tsx": "typescriptreact", ".ts": "typescript"}, AdditionalLanguages: map[string]string{".tsx": "ignored"}},
		"tailwind":   {AdditionalLanguages: map[string]string{".tsx": "typescriptreact"}},
		"eslint":     {AdditionalLanguages: map[string]string{".tsx": "jsx"}},
		"go":         {},
	}})
	for _, tc := range []struct {
		path, lang string
		want       []Provider
	}{
		{"app.TSX", "TSX", []Provider{{"typescript", "typescriptreact"}, {"eslint", "jsx"}, {"tailwind", "typescriptreact"}}},
		{"app.ts", "TypeScript", []Provider{{"typescript", "typescript"}}},
		{"main.go", "Go", []Provider{{"go", "go"}}},
		{"notes.txt", "Text", nil},
	} {
		if got := m.Providers(tc.path, tc.lang); !slices.Equal(got, tc.want) {
			t.Errorf("providers for %s = %v, want %v", tc.path, got, tc.want)
		}
	}
}
