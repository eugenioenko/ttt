package lsp

import (
	"fmt"
	"testing"
)

func TestDecodeLocations(t *testing.T) {
	uri := FileURI("a b.go")
	single := fmt.Sprintf(`{"uri":%q,"range":{"start":{"line":5,"character":2}}}`, uri)
	link := fmt.Sprintf(`{"targetUri":%q,"targetRange":{"start":{"line":7,"character":0}},"targetSelectionRange":{"start":{"line":9,"character":3}}}`, uri)
	fallback := fmt.Sprintf(`{"targetUri":%q,"targetRange":{"start":{"line":8,"character":0}}}`, uri)
	for input, want := range map[string][]Position{
		"null": nil,
		single: {{5, 2}},
		"[" + single + "," + link + "," + fallback + "]": {{5, 2}, {9, 3}, {8, 0}},
		fmt.Sprintf(`[null,{},{"uri":%q},{"uri":%q,"range":{"start":{"line":-1,"character":0}}},{"uri":"untitled:test","range":{"start":{"line":0,"character":0}}}]`, uri, uri): nil,
	} {
		got, err := decodeLocations([]byte(input))
		if err != nil || len(got) != len(want) {
			t.Fatalf("%s: got %v, %v", input, got, err)
		}
		for i, p := range want {
			if got[i].URI != uri || got[i].Range.Start != p {
				t.Errorf("location %d: got %v, want %s %v", i, got[i], uri, p)
			}
		}
	}
}
