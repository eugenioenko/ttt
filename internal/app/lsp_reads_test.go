package app

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eugenioenko/ttt/internal/lsp"
)

func TestMultiLSPReferencesAndOutline(t *testing.T) {
	for _, primary := range []string{"go", "broken", "unsupported"} {
		t.Run(primary, func(t *testing.T) {
			a, path, _ := multiCompletionApp(t, primary)
			drain := queueTaskDelivery(t, a)
			a.RequestReferences(path, "go", 0, 1)
			a.RequestDocumentSymbols(path, "go")
			drain()
			cols, children := []int{0, 1}, []string{"go", "extra"}
			if primary != "go" {
				cols, children = []int{1, 0}, []string{"extra"}
			}
			var got []int
			for _, item := range a.References.Items {
				if item.File != path || item.Text != "s" {
					t.Fatalf("wrong reference: %+v", item)
				}
				got = append(got, item.Col)
			}
			if !reflect.DeepEqual(got, cols) {
				t.Fatalf("columns %v, want %v", got, cols)
			}
			assertOutlineName(t, a, "parent")
			var names []string
			for _, child := range a.Symbols.Tree.Config.Items[0].Children {
				names = append(names, child.Label)
			}
			if !reflect.DeepEqual(names, children) {
				t.Fatalf("children %v, want %v", names, children)
			}
		})
	}
}

func TestMultiLSPReferencesDropStaleReply(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	drain := queueTaskDelivery(t, a)
	a.RequestReferences(path, "go", 0, 1)
	moveCursor(a, 0, 0)
	a.referenceSearch.cancelStale()
	moveCursor(a, 0, 1)
	drain()
	if len(a.References.Items) > 0 {
		t.Fatal("stale references shown after cursor moved back")
	}
}

func TestMultiLSPOutlineDropsReplyAfterRestart(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	drain := queueTaskDelivery(t, a)
	a.RequestDocumentSymbols(path, "go")
	a.lspDocs.beginRestart("extra", true)
	a.Sidebar.ActivePanel = "outline"
	drain()
	assertOutlineName(t, a, "parent")
	children := a.Symbols.Tree.Config.Items[0].Children
	if len(children) != 1 || children[0].Label != "go" {
		t.Fatalf("stale provider survived restart: %v", children)
	}
}

func TestCollectProviderReadsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		targets := []lspDocumentTarget{{Server: "primary"}, {Server: "secondary"}, {Server: "failed"}, {Server: "hung"}}
		got, err := collectProviderReads(t.Context(), targets, func(ctx context.Context, d lspDocumentTarget) ([]string, error) {
			switch d.Server {
			case "primary":
				time.Sleep(200 * time.Millisecond)
			case "failed":
				return nil, errors.New("failed")
			case "hung":
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []string{d.Server}, nil
		})
		requireNoError(t, err)
		if !reflect.DeepEqual(got, [][]string{{"primary"}, {"secondary"}, nil, nil}) {
			t.Fatalf("partial results: %v", got)
		}
	})
}

func TestMergeSymbolsFlatAndNested(t *testing.T) {
	method := lsp.DocumentSymbol{Name: "Run", Kind: lsp.SKMethod, Detail: "primary", SelectionRange: lsp.Range{Start: lsp.Position{Line: 3}}}
	duplicate := method
	duplicate.Detail = "secondary"
	field := lsp.DocumentSymbol{Name: "field", Kind: lsp.SKField, SelectionRange: lsp.Range{Start: lsp.Position{Line: 2}}}
	class := lsp.DocumentSymbol{Name: "Worker", Kind: lsp.SKClass, Children: []lsp.DocumentSymbol{duplicate, field}}
	other := method
	other.Kind = lsp.SKFunction
	earlier := other
	earlier.SelectionRange.Start.Line = 1
	got := mergeSymbols([][]lsp.DocumentSymbol{{method, other}, {earlier, class}})
	class.Children = []lsp.DocumentSymbol{field, method}
	if !reflect.DeepEqual(got, []lsp.DocumentSymbol{class, earlier, other}) {
		t.Fatalf("merged symbols: %+v", got)
	}
	// A second provider can report the opposite parent relationship.
	method.Children = []lsp.DocumentSymbol{class}
	got = mergeSymbols([][]lsp.DocumentSymbol{{class}, {method}})
	if !reflect.DeepEqual(got, []lsp.DocumentSymbol{class}) {
		t.Fatalf("conflicting hierarchy: %+v", got)
	}
}
