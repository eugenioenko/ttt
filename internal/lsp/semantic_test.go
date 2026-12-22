package lsp

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
)

func TestDecodeSemanticTokens(t *testing.T) {
	legend := SemanticTokensLegend{TokenTypes: []string{"namespace", "variable", "function"}}
	lines := []string{"package main", "😀 := f(x)", ""}
	data := []int{
		// package
		0, 0, 7, 0, 0,
		// main, after the first token on the same line
		0, 8, 4, 1, 0,
		// The emoji is one rune but two UTF-16 code units.
		1, 0, 2, 1, 0,
		// f, after the emoji token on the same line
		0, 6, 1, 2, 0,
	}
	got := DecodeSemanticTokens(data, legend, lines)
	want := []SemanticToken{
		{Line: 0, Start: 0, Length: 7, Type: "namespace"},
		{Line: 0, Start: 8, Length: 4, Type: "variable"},
		{Line: 1, Start: 0, Length: 1, Type: "variable"},
		{Line: 1, Start: 5, Length: 1, Type: "function"},
	}
	if len(got) != len(want) {
		t.Fatalf("tokens = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestDecodeSemanticTokensSkipsUnusableEntries(t *testing.T) {
	legend := SemanticTokensLegend{TokenTypes: []string{"keyword"}}
	lines := []string{"a", "b"}
	data := []int{
		0, 0, 1, 0, 0,
		// A type index outside the legend.
		0, 1, 1, 7, 0,
		// A line past the end of the text.
		9, 0, 1, 0, 0,
	}
	got := DecodeSemanticTokens(data, legend, lines)
	if len(got) != 1 || got[0] != (SemanticToken{Line: 0, Start: 0, Length: 1, Type: "keyword"}) {
		t.Fatalf("tokens = %+v", got)
	}
}

func TestDecodeSemanticTokensStopsAtMalformedData(t *testing.T) {
	legend := SemanticTokensLegend{TokenTypes: []string{"keyword"}}
	lines := []string{"abc"}
	for _, data := range [][]int{
		{0, 0, 0, 0, 0},
		{0, -2, 1, 0, 0},
	} {
		if got := DecodeSemanticTokens(data, legend, lines); len(got) != 0 {
			t.Errorf("DecodeSemanticTokens(%v) = %+v, want none", data, got)
		}
	}
	// A well-formed prefix is kept when a later entry is malformed.
	got := DecodeSemanticTokens([]int{0, 0, 1, 0, 0, 0, -1, 1, 0, 0}, legend, lines)
	if len(got) != 1 || got[0] != (SemanticToken{Line: 0, Start: 0, Length: 1, Type: "keyword"}) {
		t.Errorf("tokens before malformed data = %+v", got)
	}
}

func TestInitializeAdvertisesSemanticTokens(t *testing.T) {
	_, _, params := initializeWith(t, `{}`)
	var p struct {
		Capabilities struct {
			TextDocument struct {
				SemanticTokens *SemanticTokensClientCapabilities `json:"semanticTokens"`
			} `json:"textDocument"`
			Workspace struct {
				SemanticTokens *SemanticTokensWorkspaceClientCapabilities `json:"semanticTokens"`
			} `json:"workspace"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatal(err)
	}
	st := p.Capabilities.TextDocument.SemanticTokens
	if st == nil {
		t.Fatalf("initialize params carry no textDocument.semanticTokens: %s", params)
	}
	if !st.Requests.Full || !slices.Equal(st.Formats, []string{"relative"}) {
		t.Fatalf("semantic token requests = %+v, want full relative", st)
	}
	if st.MultilineTokenSupport || st.OverlappingTokenSupport {
		t.Errorf("client claims multiline or overlapping token support: %+v", st)
	}
	if !slices.Contains(st.TokenTypes, "function") || !slices.Equal(st.TokenModifiers, []string{"readonly", "defaultLibrary"}) {
		t.Errorf("advertised token types = %v, modifiers = %v", st.TokenTypes, st.TokenModifiers)
	}
	wst := p.Capabilities.Workspace.SemanticTokens
	if wst == nil || !wst.RefreshSupport {
		t.Fatalf("workspace.semanticTokens.refreshSupport not advertised: %s", params)
	}
	// Strict servers (phpantom) reject a null where the spec says sequence.
	var raw struct {
		Capabilities struct {
			TextDocument struct {
				SemanticTokens map[string]json.RawMessage `json:"semanticTokens"`
			} `json:"textDocument"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(params, &raw); err != nil {
		t.Fatal(err)
	}
	stRaw := raw.Capabilities.TextDocument.SemanticTokens
	if got := string(stRaw["formats"]); got != `["relative"]` {
		t.Errorf("formats = %s", got)
	}
}

func TestSupportsSemanticTokensFollowsServerCapability(t *testing.T) {
	tests := []struct {
		name    string
		caps    string
		want    bool
		wantTpy string
	}{
		{"not offered", `{"textDocumentSync":1}`, false, ""},
		{"full disabled", `{"semanticTokensProvider":{"legend":{"tokenTypes":["keyword"]},"full":false}}`, false, ""},
		{"empty legend", `{"semanticTokensProvider":{"legend":{"tokenTypes":[]},"full":true}}`, false, ""},
		{"boolean full", `{"semanticTokensProvider":{"legend":{"tokenTypes":["keyword"]},"full":true}}`, true, "keyword"},
		{"full object", `{"semanticTokensProvider":{"legend":{"tokenTypes":["variable"]},"full":{"delta":true}}}`, true, "variable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, _ := initializeWith(t, tt.caps)
			if got := c.SupportsSemanticTokens(); got != tt.want {
				t.Fatalf("SupportsSemanticTokens() = %v, want %v", got, tt.want)
			}
			legend := c.SemanticTokenLegend()
			if tt.wantTpy != "" && !slices.Contains(legend.TokenTypes, tt.wantTpy) {
				t.Errorf("legend = %+v, want %q", legend, tt.wantTpy)
			}
		})
	}
}

func TestSemanticTokensRequest(t *testing.T) {
	caps := `{"semanticTokensProvider":{"legend":{"tokenTypes":["variable"]},"full":true}}`
	c, server, _ := initializeWith(t, caps)
	done := make(chan error, 1)
	var got SemanticTokens
	go func() {
		var err error
		got, err = c.SemanticTokens(context.Background(), "file:///test.go")
		done <- err
	}()
	req := receiveWithin(t, server)
	if req.Method != "textDocument/semanticTokens/full" {
		t.Fatalf("method = %q", req.Method)
	}
	if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{"data":[0,0,1,0,0]}`)}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Data, []int{0, 0, 1, 0, 0}) {
		t.Fatalf("data = %v", got.Data)
	}
}

func TestSemanticTokensNotRequestedWithoutSupport(t *testing.T) {
	c, _, _ := initializeWith(t, `{}`)
	got, err := c.SemanticTokens(context.Background(), "file:///test.go")
	if err != nil || len(got.Data) != 0 {
		t.Fatalf("SemanticTokens() = %+v, %v", got, err)
	}
}

func TestDecodeSemanticTokensUsesServerModifierOrderAndIgnoresTrailingInts(t *testing.T) {
	legend := SemanticTokensLegend{TokenTypes: []string{"variable"}, TokenModifiers: []string{"defaultLibrary", "declaration", "readonly"}}
	got := DecodeSemanticTokens([]int{
		0, 0, 1, 0, 6,
		0, 1, 1, 0, 1,
		0, 1, 1, 0, 5,
		0, 1, 1, 0, 2,
		0,
	}, legend, []string{"abcd"})
	if len(got) != 4 || !got[0].Readonly || got[0].DefaultLibrary ||
		got[1].Readonly || !got[1].DefaultLibrary ||
		!got[2].Readonly || !got[2].DefaultLibrary ||
		got[3].Readonly || got[3].DefaultLibrary {
		t.Fatalf("tokens = %+v", got)
	}
}

func TestInitializeIgnoresMalformedSemanticTokens(t *testing.T) {
	tests := map[string]string{
		"string provider":  `"yes"`,
		"array provider":   `[]`,
		"boolean provider": `true`,
		"invalid full":     `{"legend":{"tokenTypes":["type"]},"full":"yes"}`,
		"invalid legend":   `{"legend":42,"full":true}`,
		"null type":        `{"legend":{"tokenTypes":["variable",null]},"full":true}`,
		"numeric type":     `{"legend":{"tokenTypes":[42,"variable"]},"full":true}`,
		"string modifiers": `{"legend":{"tokenTypes":["type"],"tokenModifiers":"readonly"},"full":true}`,
		"null modifiers":   `{"legend":{"tokenTypes":["type"],"tokenModifiers":null},"full":true}`,
		"null modifier":    `{"legend":{"tokenTypes":["type"],"tokenModifiers":[null]},"full":true}`,
		"partial options":  `{"legend":{"tokenTypes":["variable"]},"full":true,"workDoneProgress":[]}`,
	}
	for name, provider := range tests {
		t.Run(name, func(t *testing.T) {
			c, _, _ := initializeWith(t, `{"hoverProvider":true,"semanticTokensProvider":`+provider+`,"diagnosticProvider":{"interFileDependencies":true}}`)
			if c.SupportsSemanticTokens() || len(c.SemanticTokenLegend().TokenTypes) != 0 {
				t.Fatalf("accepted malformed provider %s", provider)
			}
			if !c.SupportsHover() || !c.SupportsPullDiagnostics() || !c.InterFileDependencies() {
				t.Fatal("malformed semantic tokens disabled unrelated capabilities")
			}
		})
	}
}
