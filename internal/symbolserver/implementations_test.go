package symbolserver

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/symbolindex"
)

func TestImplementationPreviewFollowsBaseTypesAcrossFiles(t *testing.T) {
	requireRipgrep(t)
	root := t.TempDir()
	for file, text := range map[string]string{
		"Base.cs":      "interface ITarget {}",
		"Derived.cs":   "class Derived\n    : Parent\n{}",
		"Direct.cs":    "class Direct : ITarget {}",
		"Parent.cs":    "class Parent : IChild {}",
		"Sub.cs":       "interface IChild : ITarget {}",
		"Unrelated.cs": "class Unrelated { ITarget field; }",
		"Unsaved.cs":   "class Unsaved : ITarget {}",
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(root, "Base.cs")
	s := server{roots: []string{root}, open: map[string]overlay{
		source: {text: "interface ITarget {}"},
		filepath.Join(root, "Unsaved.cs"): {
			records: symbolindex.ExtractCSharp(filepath.Join(root, "Unsaved.cs"), []byte("class Unsaved {}")),
		},
	}}
	files := func() []string {
		result, err := implementations(context.Background(), s.implementationsSnapshot(source), source, lsp.Position{Character: 11})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, loc := range result.([]lsp.Location) {
			names = append(names, filepath.Base(lsp.URIToPath(loc.URI)))
		}
		return names
	}
	if got := files(); !slices.Equal(got, []string{"Direct.cs"}) {
		t.Fatalf("cold query returned %v, want the direct implementation", got)
	}
	store := symbolindex.NewStore()
	if _, err := symbolindex.Scan(t.Context(), []string{root}, store, nil); err != nil {
		t.Fatal(err)
	}
	cacheDir := t.TempDir()
	if err := store.Save(symbolindex.StorePath(cacheDir, []string{root})); err != nil {
		t.Fatal(err)
	}
	s.implementationIndex.dir = cacheDir
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.refreshImplementations(ctx)
	s.implementationIndex.records = <-s.implementationIndex.updates
	if got, want := files(), []string{"Derived.cs", "Direct.cs", "Parent.cs"}; !slices.Equal(got, want) {
		t.Fatalf("cached query returned %v, want %v", got, want)
	}
}
