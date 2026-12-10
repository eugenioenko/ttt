package lsp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/jsonrpc"
)

func TestInlayHintLabelForms(t *testing.T) {
	tests := []struct {
		name  string
		label string
		want  string
	}{
		{"plain string", `"int"`, "int"},
		{"parts are joined", `[{"value":"x"},{"value":": "},{"value":"int"}]`, "x: int"},
		{"empty parts", `[]`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var label InlayHintLabel
			if err := json.Unmarshal([]byte(tt.label), &label); err != nil {
				t.Fatal(err)
			}
			if label.Value != tt.want {
				t.Errorf("label = %q, want %q", label.Value, tt.want)
			}
		})
	}
}

// A resolve request sends back the hint it was given, so the label parts and
// their resolve data survive the round trip.
func TestInlayHintLabelPartsRoundTrip(t *testing.T) {
	raw := `{"position":{"line":1,"character":2},"label":[{"value":"n","location":{"uri":"file:///a.go","range":{"start":{"line":4,"character":0},"end":{"line":4,"character":1}}}},{"value":": int","tooltip":{"kind":"markdown","value":"**int**"},"command":{"title":"Go","command":"ttt.go"}}],"data":"hint-1"}`
	var hint InlayHint
	if err := json.Unmarshal([]byte(raw), &hint); err != nil {
		t.Fatal(err)
	}
	if hint.Label.Value != "n: int" || len(hint.Label.Parts) != 2 {
		t.Fatalf("label = %+v", hint.Label)
	}
	if part := hint.Label.Parts[0]; part.Location == nil || part.Location.Range.Start.Line != 4 {
		t.Errorf("first part = %+v", part)
	}
	if part := hint.Label.Parts[1]; part.Tooltip == nil || part.Tooltip.Value != "**int**" ||
		part.Command == nil || part.Command.Command != "ttt.go" {
		t.Errorf("second part = %+v", part)
	}

	var decoded struct {
		Label json.RawMessage `json:"label"`
	}
	encoded, err := json.Marshal(hint)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	var parts []InlayHintLabelPart
	if err := json.Unmarshal(decoded.Label, &parts); err != nil || len(parts) != 2 {
		t.Fatalf("marshalled label = %s", decoded.Label)
	}
	if parts[1].Tooltip == nil || parts[1].Location != nil || parts[0].Location == nil {
		t.Errorf("marshalled parts = %+v", parts)
	}
}

func TestInitializeAdvertisesInlayHints(t *testing.T) {
	_, _, params := initializeWith(t, `{"inlayHintProvider":true}`)
	var p struct {
		Capabilities struct {
			TextDocument struct {
				InlayHint *InlayHintClientCapabilities `json:"inlayHint"`
			} `json:"textDocument"`
			Workspace struct {
				InlayHint *struct {
					RefreshSupport bool `json:"refreshSupport"`
				} `json:"inlayHint"`
			} `json:"workspace"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatal(err)
	}
	if p.Capabilities.TextDocument.InlayHint == nil {
		t.Fatalf("initialize params carry no textDocument.inlayHint: %s", params)
	}
	if rs := p.Capabilities.TextDocument.InlayHint.ResolveSupport; rs == nil ||
		!slices.Equal(rs.Properties, []string{"label", "tooltip", "label.tooltip"}) {
		t.Fatalf("initialize params carry no inlayHint resolve support: %s", params)
	}
	if ws := p.Capabilities.Workspace.InlayHint; ws == nil || !ws.RefreshSupport {
		t.Fatalf("initialize params carry no workspace.inlayHint.refreshSupport: %s", params)
	}
}

func TestSupportsInlayHintsFollowsServerCapability(t *testing.T) {
	tests := []struct {
		name string
		caps string
		want bool
	}{
		{"not offered", `{"textDocumentSync":1}`, false},
		{"boolean", `{"inlayHintProvider":true}`, true},
		{"options object", `{"inlayHintProvider":{"resolveProvider":true}}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, _ := initializeWith(t, tt.caps)
			if got := c.SupportsInlayHints(); got != tt.want {
				t.Errorf("SupportsInlayHints() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSupportsInlayHintResolveFollowsServerCapability(t *testing.T) {
	tests := []struct {
		name string
		caps string
		want bool
	}{
		{"not offered", `{"inlayHintProvider":true}`, false},
		{"objects without resolve", `{"inlayHintProvider":{}}`, false},
		{"resolve provider", `{"inlayHintProvider":{"resolveProvider":true}}`, true},
		{"no hints at all", `{}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, _ := initializeWith(t, tt.caps)
			if got := c.SupportsInlayHintResolve(); got != tt.want {
				t.Errorf("SupportsInlayHintResolve() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolveInlayHintRequest(t *testing.T) {
	c, server := pipeClient(t)
	serverDone := serveAsync(func() error {
		req, err := server.Receive()
		if err != nil {
			return err
		}
		var sent InlayHint
		if err := json.Unmarshal(req.Params, &sent); err != nil {
			return err
		}
		if req.Method != "inlayHint/resolve" || string(sent.Data) != `"hint-1"` || sent.Label.Value != "" {
			return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Error: &jsonrpc.Error{Code: -32602, Message: "bad request: " + string(req.Params)}})
		}
		return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{
			"position":{"line":2,"character":4},"label":[{"value":"x"},{"value":": int"}],
			"tooltip":{"kind":"markdown","value":"**x** is an int"},"data":"hint-1"}`)})
	})

	resolved, err := c.ResolveInlayHint(context.Background(), InlayHint{
		Position: Position{Line: 2, Character: 4},
		Data:     json.RawMessage(`"hint-1"`),
	})
	requireNoError(t, <-serverDone)
	if err != nil {
		t.Fatal(err)
	}
	if resolved == nil || resolved.Label.Value != "x: int" {
		t.Fatalf("resolved hint = %+v", resolved)
	}
	if resolved.Tooltip == nil || resolved.Tooltip.Value != "**x** is an int" {
		t.Fatalf("resolved tooltip = %+v", resolved.Tooltip)
	}
}

func TestInlayHintTooltipAcceptsPlainString(t *testing.T) {
	var hint InlayHint
	if err := json.Unmarshal([]byte(`{"position":{"line":0,"character":0},"label":"x","tooltip":"plain text"}`), &hint); err != nil {
		t.Fatal(err)
	}
	if hint.Tooltip == nil || hint.Tooltip.Value != "plain text" {
		t.Fatalf("tooltip = %+v", hint.Tooltip)
	}
}

func TestInlayHintsRequest(t *testing.T) {
	c, server, _ := initializeWith(t, `{"inlayHintProvider":true}`)
	serverDone := serveAsync(func() error {
		req, err := server.Receive()
		if err != nil {
			return err
		}
		var p InlayHintParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return err
		}
		if req.Method != "textDocument/inlayHint" || p.TextDocument.URI != "file:///a.go" ||
			p.Range.End.Line != 9 || p.Range.End.Character != 3 {
			return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Error: &jsonrpc.Error{Code: -32602, Message: "bad request: " + string(req.Params)}})
		}
		return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`[
			{"position":{"line":1,"character":2},"label":"int","kind":1,"paddingLeft":true},
			{"position":{"line":3,"character":0},"label":[{"value":"n"},{"value":":"}],"kind":2,"paddingRight":true},
			{"position":{"line":4,"character":0},"label":"skip","textEdits":[{"range":{"start":{"line":4,"character":0},"end":{"line":4,"character":0}},"newText":"x"}]}
		]`)})
	})

	hints, err := c.InlayHints(context.Background(), "file:///a.go", Range{Start: Position{}, End: Position{Line: 9, Character: 3}})
	requireNoError(t, <-serverDone)
	if err != nil {
		t.Fatal(err)
	}
	if len(hints) != 3 {
		t.Fatalf("hints = %d, want 3", len(hints))
	}
	if hints[0].Label.Value != "int" || !hints[0].PaddingLeft || hints[0].Kind != InlayHintType {
		t.Errorf("first hint = %+v", hints[0])
	}
	if hints[1].Label.Value != "n:" || !hints[1].PaddingRight || hints[1].Kind != InlayHintParameter {
		t.Errorf("second hint = %+v", hints[1])
	}
	if len(hints[2].TextEdits) != 1 {
		t.Errorf("text edits not parsed: %+v", hints[2])
	}
}

func TestInlayHintsNotRequestedWithoutCapability(t *testing.T) {
	var output strings.Builder
	c := newClient(blockingReader(t), &output, ClientHooks{})
	hints, err := c.InlayHints(context.Background(), "file:///a.go", Range{})
	if err != nil || hints != nil {
		t.Fatalf("hints = %v, err = %v, want a no-op", hints, err)
	}
	if output.Len() != 0 {
		t.Fatal("inlay hints request was sent to a server that does not support them")
	}
}

func TestClientInlayHintRefreshCallsHook(t *testing.T) {
	c, server := pipeClient(t)
	refreshed := make(chan struct{}, 1)
	c.OnInlayHintRefresh = func() { refreshed <- struct{}{} }
	if err := server.Send(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"workspace/inlayHint/refresh"}`)); err != nil {
		t.Fatal(err)
	}
	reply := receiveWithin(t, server)
	if reply.Error != nil {
		t.Fatalf("refresh reply error: %v", reply.Error)
	}
	select {
	case <-refreshed:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh hook not called")
	}
}
