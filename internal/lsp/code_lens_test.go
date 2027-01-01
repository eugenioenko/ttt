package lsp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
)

func TestInitializeAdvertisesCodeLens(t *testing.T) {
	_, _, params := initializeWith(t, `{"codeLensProvider":{"resolveProvider":true}}`)
	var p struct {
		Capabilities struct {
			TextDocument struct {
				CodeLens *CodeLensClientCapabilities `json:"codeLens"`
			} `json:"textDocument"`
			Workspace struct {
				CodeLens *struct {
					RefreshSupport bool `json:"refreshSupport"`
				} `json:"codeLens"`
			} `json:"workspace"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		t.Fatal(err)
	}
	if p.Capabilities.TextDocument.CodeLens == nil {
		t.Fatalf("initialize params carry no textDocument.codeLens: %s", params)
	}
	if rs := p.Capabilities.TextDocument.CodeLens.ResolveSupport; rs == nil ||
		!slices.Equal(rs.Properties, []string{"command"}) {
		t.Fatalf("initialize params carry no codeLens resolve support: %s", params)
	}
	if ws := p.Capabilities.Workspace.CodeLens; ws == nil || !ws.RefreshSupport {
		t.Fatalf("initialize params carry no workspace.codeLens.refreshSupport: %s", params)
	}
}

func TestSupportsCodeLensFollowsServerCapability(t *testing.T) {
	tests := []struct {
		name    string
		caps    string
		want    bool
		wantRes bool
	}{
		{"not offered", `{"textDocumentSync":1}`, false, false},
		{"boolean", `{"codeLensProvider":true}`, true, false},
		{"options object", `{"codeLensProvider":{"resolveProvider":true}}`, true, true},
		{"options without resolve", `{"codeLensProvider":{}}`, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, _ := initializeWith(t, tt.caps)
			if got := c.SupportsCodeLens(); got != tt.want {
				t.Errorf("SupportsCodeLens() = %v, want %v", got, tt.want)
			}
			if got := c.SupportsCodeLensResolve(); got != tt.wantRes {
				t.Errorf("SupportsCodeLensResolve() = %v, want %v", got, tt.wantRes)
			}
		})
	}
}

func TestCodeLensesRequestAndResolve(t *testing.T) {
	c, server, _ := initializeWith(t, `{"codeLensProvider":{"resolveProvider":true}}`)
	serverDone := serveAsync(func() error {
		req, err := server.Receive()
		if err != nil {
			return err
		}
		var p CodeLensParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return err
		}
		if req.Method != "textDocument/codeLens" || p.TextDocument.URI != "file:///a.go" {
			return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Error: &jsonrpc.Error{Code: -32602, Message: "bad request: " + string(req.Params)}})
		}
		if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`[
			{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},
			 "command":{"title":"3 references","command":"refs","arguments":[1]}},
			{"range":{"start":{"line":2,"character":4},"end":{"line":2,"character":8}},
			 "data":{"function":"main"}}
		]`)}); err != nil {
			return err
		}
		resolveReq, err := server.Receive()
		if err != nil {
			return err
		}
		if resolveReq.Method != "codeLens/resolve" {
			return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: resolveReq.ID, Error: &jsonrpc.Error{Code: -32602, Message: "bad method: " + resolveReq.Method}})
		}
		var lens CodeLens
		if err := json.Unmarshal(resolveReq.Params, &lens); err != nil {
			return err
		}
		if lens.Range.Start.Line != 2 || lens.Range.Start.Character != 4 || !strings.Contains(string(lens.Data), "main") {
			return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: resolveReq.ID, Error: &jsonrpc.Error{Code: -32602, Message: "bad resolve params: " + string(resolveReq.Params)}})
		}
		return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: resolveReq.ID, Result: json.RawMessage(
			`{"range":{"start":{"line":2,"character":4},"end":{"line":2,"character":8}},
			  "command":{"title":"Run test","command":"run","arguments":["TestMain"]}}`)})
	})

	lenses, err := c.CodeLenses(context.Background(), "file:///a.go")
	requireNoError(t, err)
	if len(lenses) != 2 {
		t.Fatalf("lenses = %d, want 2", len(lenses))
	}
	if lenses[0].Command == nil || lenses[0].Command.Title != "3 references" || lenses[0].Command.Command != "refs" {
		t.Errorf("first lens = %+v", lenses[0])
	}
	if lenses[1].Command != nil || len(lenses[1].Data) == 0 {
		t.Errorf("second lens = %+v", lenses[1])
	}
	resolved, err := c.ResolveCodeLens(context.Background(), lenses[1])
	requireNoError(t, err)
	requireNoError(t, <-serverDone)
	if resolved == nil || resolved.Command == nil || resolved.Command.Command != "run" ||
		len(resolved.Command.Arguments) != 1 || string(resolved.Command.Arguments[0]) != `"TestMain"` {
		t.Fatalf("resolved lens = %+v", resolved)
	}
}

func TestParseRoslynPeekReferences(t *testing.T) {
	uri, pos, ok := ParseRoslynPeekReferences(Command{
		Command: RoslynCommandPeekReferences,
		Arguments: []json.RawMessage{
			json.RawMessage(`"file:///a.cs"`),
			json.RawMessage(`{"line":3,"character":7}`),
		},
	})
	if !ok || uri != "file:///a.cs" || pos.Line != 3 || pos.Character != 7 {
		t.Fatalf("parsed = (%q, %+v, %v), want file:///a.cs at 3:7", uri, pos, ok)
	}
	if _, _, ok := ParseRoslynPeekReferences(Command{Command: "other", Arguments: []json.RawMessage{json.RawMessage(`"file:///a.cs"`), json.RawMessage(`{}`)}}); ok {
		t.Fatal("parsed another command")
	}
	if _, _, ok := ParseRoslynPeekReferences(Command{Command: RoslynCommandPeekReferences, Arguments: []json.RawMessage{json.RawMessage(`"file:///a.cs"`)}}); ok {
		t.Fatal("parsed a command with too few arguments")
	}
}

func TestParseShowReferences(t *testing.T) {
	locs := []Location{{
		URI:   "file:///a.php",
		Range: Range{Start: Position{Line: 3, Character: 4}, End: Position{Line: 3, Character: 9}},
	}}
	arg, err := json.Marshal(locs)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := ParseShowReferences(Command{
		Command: ShowReferencesCommand,
		Arguments: []json.RawMessage{
			json.RawMessage(`"file:///b.php"`),
			json.RawMessage(`{"line":1,"character":2}`),
			arg,
		},
	})
	if !ok || len(got) != 1 || got[0].URI != "file:///a.php" || got[0].Range.Start.Line != 3 {
		t.Fatalf("parsed = (%+v, %v), want one location at a.php:3", got, ok)
	}
	if _, ok := ParseShowReferences(Command{Command: "other", Arguments: []json.RawMessage{json.RawMessage(`"x"`), json.RawMessage(`{}`), arg}}); ok {
		t.Fatal("parsed another command")
	}
	if _, ok := ParseShowReferences(Command{Command: ShowReferencesCommand, Arguments: []json.RawMessage{arg}}); ok {
		t.Fatal("parsed a command with too few arguments")
	}
}

func TestCodeLensesNotRequestedWithoutCapability(t *testing.T) {
	var output strings.Builder
	c := newClient(blockingReader(t), &output, ClientHooks{})
	lenses, err := c.CodeLenses(context.Background(), "file:///a.go")
	if err != nil || lenses != nil {
		t.Fatalf("lenses = %v, err = %v, want a no-op", lenses, err)
	}
	if output.Len() != 0 {
		t.Fatal("code lens request was sent to a server that does not support them")
	}
}

func TestClientCodeLensRefreshCallsHook(t *testing.T) {
	c, server := pipeClient(t)
	refreshed := make(chan struct{}, 1)
	c.OnCodeLensRefresh = func() { refreshed <- struct{}{} }
	if err := server.Send(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"workspace/codeLens/refresh"}`)); err != nil {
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
