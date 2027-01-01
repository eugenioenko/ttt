package lsp

import (
	"encoding/json"
	"slices"
	"testing"
)

// rust-analyzer offers completionItem/resolve, and with it the import of an
// accepted item, only to a client that resolves more than additionalTextEdits.
func TestInitializeResolvesCompletionDocumentation(t *testing.T) {
	_, _, params := initializeWith(t, `{"completionProvider":{}}`)
	var p struct {
		Capabilities ClientCapabilities `json:"capabilities"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatal(err)
	}
	got := p.Capabilities.TextDocument.Completion.CompletionItem.ResolveSupport.Properties
	if want := []string{"additionalTextEdits", "documentation"}; !slices.Equal(got, want) {
		t.Fatalf("completion resolve properties = %v, want %v", got, want)
	}
}
