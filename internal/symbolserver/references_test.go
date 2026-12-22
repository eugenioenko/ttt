package symbolserver

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func TestReferencePreviewUsesOpenTextAndExactIdentifier(t *testing.T) {
	requireRipgrep(t)
	root := t.TempDir()
	declaration := filepath.Join(root, "Declaration.cs")
	openUse := filepath.Join(root, "Open.cs")
	closedUse := filepath.Join(root, "Closed.cs")
	for path, text := range map[string]string{
		declaration: "interface IDataContext {}",
		openUse:     "IDataContext OldField;",
		closedUse:   "/* 😀 */ IDataContext Field; IDataContextOther NotAMatch;",
	} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := server{roots: []string{root}, open: map[string]overlay{
		declaration: {text: "interface IDataContext {}"},
		openUse:     {text: "\nIDataContext NewField;"},
	}}
	result, err := references(context.Background(), s.referencesSnapshot(declaration), declaration, lsp.Position{Line: 0, Character: 11}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []lsp.Location{
		{URI: lsp.FileURI(closedUse), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 9}, End: lsp.Position{Line: 0, Character: 21}}},
		{URI: lsp.FileURI(openUse), Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 12}}},
	}
	if got := result.([]lsp.Location); !slices.Equal(got, want) {
		t.Fatalf("references = %+v, want %+v", got, want)
	}
}
