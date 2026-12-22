package symbolserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func TestDeclarationPreview(t *testing.T) {
	requireRipgrep(t)
	root := t.TempDir()
	path := filepath.Join(root, "Symbols.cs")
	const source = "/* 😀 */ public interface IDataContext {}\n" +
		"class Holder<T> where T : class, IDataContext {}\n" +
		"class DefaultAliasProvider {}\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	s := server{roots: []string{root}, open: make(map[string]overlay)}
	for _, tc := range []struct {
		query string
		want  []symbol
	}{
		{"IdataCon", []symbol{{Name: "IDataContext", Kind: 11, Location: location{
			URI: lsp.FileURI(path), Range: span{Start: position{0, 26}, End: position{0, 38}},
		}}}},
		{"DefaultAlias.*", nil},
		{"  ", nil},
	} {
		result, err := searchSymbols(context.Background(), s.searchSnapshot(), tc.query)
		if err != nil {
			t.Fatal(err)
		}
		got := result.([]symbol)
		if len(got) != len(tc.want) || len(got) > 0 && got[0] != tc.want[0] {
			t.Errorf("%q: got %+v, want %+v", tc.query, got, tc.want)
		}
	}
	s.open[path] = overlay{}
	result, err := searchSymbols(context.Background(), s.searchSnapshot(), "DefaultAlias")
	if err != nil || len(result.([]symbol)) > 0 {
		t.Fatalf("nonmatching overlay did not mask disk: result=%v err=%v", result, err)
	}
}

func TestClosedDeclarationFileSizeBoundary(t *testing.T) {
	requireRipgrep(t)
	const limit = 2 << 20
	for _, tc := range []struct {
		name string
		size int
	}{
		{"below", limit - 1},
		{"at", limit},
		{"above", limit + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "SizeBoundary.cs")
			const decl = "class SizeBoundary {}\n"
			content := decl + strings.Repeat("// pad\n", (tc.size-len(decl))/7)
			content += strings.Repeat(" ", tc.size-len(content))
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			for _, input := range []struct{ name, path string }{{"directory", root}, {"file", path}} {
				t.Run(input.name, func(t *testing.T) {
					s := server{roots: []string{input.path}}
					result, err := searchSymbols(context.Background(), s.searchSnapshot(), "SizeBoundary")
					if err != nil {
						t.Fatal(err)
					}
					hits := result.([]symbol)
					if tc.size > limit {
						if len(hits) != 0 {
							t.Fatalf("closed file of %d bytes returned %d declarations; want zero above %d bytes", tc.size, len(hits), limit)
						}
						return
					}
					if len(hits) != 1 || hits[0].Name != "SizeBoundary" || hits[0].Location.URI != lsp.FileURI(path) ||
						hits[0].Location.Range != (span{position{0, 6}, position{0, 18}}) {
						t.Fatalf("closed file of %d bytes returned %+v; want SizeBoundary at its declaration", tc.size, hits)
					}
				})
			}
		})
	}
}

func TestDeclarationPreviewEdgeCases(t *testing.T) {
	requireRipgrep(t)
	for _, tc := range []struct {
		name   string
		source string
		query  string
		want   []string
		line   int // expected line of first hit when want is non-empty
	}{
		{"escaped identifier", "class @event {}\n", "event", []string{"event"}, 0},
		{"name on next line", "class\nSplitName {}\n", "SplitName", []string{"SplitName"}, 1},
		{"two declarations one line", "class One {} class Other {}\n", "O", []string{"One", "Other"}, 0},
		{"comment ghost", "// class Ghost {}\n", "Ghost", nil, 0},
		{"string ghost", "class Holder { string s = \"class Phantom {}\"; }\n", "Phantom", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "Edge.cs")
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			s := server{roots: []string{root}, open: make(map[string]overlay)}
			result, err := searchSymbols(context.Background(), s.searchSnapshot(), tc.query)
			if err != nil {
				t.Fatal(err)
			}
			got := result.([]symbol)
			if len(got) != len(tc.want) {
				t.Fatalf("got %+v, want names %v", got, tc.want)
			}
			for i, want := range tc.want {
				if got[i].Name != want {
					t.Fatalf("got %+v, want names %v", got, tc.want)
				}
			}
			if len(got) > 0 && got[0].Location.Range.Start.Line != tc.line {
				t.Fatalf("first hit line = %d, want %d (%+v)", got[0].Location.Range.Start.Line, tc.line, got[0])
			}
		})
	}
}
