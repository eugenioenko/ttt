package lsp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/eugenioenko/ttt/internal/jsonrpc"
)

func TestInitializeSendsOptionsAndSettings(t *testing.T) {
	c, server := pipeClient(t)
	options := map[string]any{"preferences": map[string]any{"includeInlayParameterNameHints": "all"}}
	settings := map[string]any{"typescript": map[string]any{"inlayHints": map[string]any{"includeInlayParameterNameHints": "all"}}}
	c.configure(options, settings)

	type seen struct {
		initParams    string
		notifications []string
		settings      string
	}
	serverDone := make(chan seen, 1)
	go func() {
		var s seen
		req, err := server.Receive()
		if err != nil {
			t.Error(err)
			serverDone <- s
			return
		}
		if req.Method != "initialize" {
			t.Errorf("first request %q, want initialize", req.Method)
		}
		var p struct {
			InitializationOptions json.RawMessage `json:"initializationOptions"`
		}
		_ = json.Unmarshal(req.Params, &p)
		s.initParams = string(p.InitializationOptions)
		if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{"capabilities":{}}`)}); err != nil {
			t.Error(err)
		}
		for range 2 {
			msg, err := server.Receive()
			if err != nil {
				t.Error(err)
				break
			}
			s.notifications = append(s.notifications, msg.Method)
			if msg.Method == "workspace/didChangeConfiguration" {
				var p DidChangeConfigurationParams
				_ = json.Unmarshal(msg.Params, &p)
				b, _ := json.Marshal(p.Settings)
				s.settings = string(b)
			}
		}
		serverDone <- s
	}()

	if err := c.initialize(context.Background(), "file:///work"); err != nil {
		t.Fatal(err)
	}
	got := <-serverDone
	if want := `{"preferences":{"includeInlayParameterNameHints":"all"}}`; got.initParams != want {
		t.Errorf("initializationOptions = %s, want %s", got.initParams, want)
	}
	if len(got.notifications) != 2 || got.notifications[0] != "initialized" || got.notifications[1] != "workspace/didChangeConfiguration" {
		t.Errorf("notifications after initialize = %v, want [initialized workspace/didChangeConfiguration]", got.notifications)
	}
	if want := `{"typescript":{"inlayHints":{"includeInlayParameterNameHints":"all"}}}`; got.settings != want {
		t.Errorf("didChangeConfiguration settings = %s, want %s", got.settings, want)
	}
}

func TestInitializeWithoutOptionsIsUnchanged(t *testing.T) {
	c, server := pipeClient(t)
	type seen struct {
		hasOptions bool
		next       string
	}
	serverDone := make(chan seen, 1)
	go func() {
		var s seen
		req, err := server.Receive()
		if err != nil {
			t.Error(err)
			serverDone <- s
			return
		}
		var raw map[string]json.RawMessage
		_ = json.Unmarshal(req.Params, &raw)
		_, s.hasOptions = raw["initializationOptions"]
		if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{"capabilities":{}}`)}); err != nil {
			t.Error(err)
		}
		// initialized, then whatever the client sends next: with no settings
		// there must be no didChangeConfiguration in between.
		for range 2 {
			msg, err := server.Receive()
			if err != nil {
				t.Error(err)
				break
			}
			s.next = msg.Method
		}
		serverDone <- s
	}()

	if err := c.initialize(context.Background(), "file:///work"); err != nil {
		t.Fatal(err)
	}
	if err := c.notify("textDocument/didOpen", map[string]string{"uri": "file:///work/a.ts"}); err != nil {
		t.Fatal(err)
	}
	got := <-serverDone
	if got.hasOptions {
		t.Error("initialize params carry initializationOptions although none are configured")
	}
	if got.next != "textDocument/didOpen" {
		t.Errorf("message after initialized = %q, want textDocument/didOpen", got.next)
	}
}

func TestClientAnswersConfigurationFromSettings(t *testing.T) {
	c, server := pipeClient(t)
	c.configure(nil, map[string]any{
		"typescript": map[string]any{"inlayHints": map[string]any{"includeInlayParameterNameHints": "all"}},
		"flat":       true,
	})

	request := `{"jsonrpc":"2.0","id":"cfg","method":"workspace/configuration","params":{"items":[` +
		`{"section":"typescript"},{"section":"typescript.inlayHints"},{"section":"typescript.inlayHints.includeInlayParameterNameHints"},` +
		`{"section":"javascript"},{"section":"flat.deeper"},{"section":"flat"},{}]}}`
	if err := server.Send(json.RawMessage(request)); err != nil {
		t.Fatal(err)
	}
	resp := receiveWithin(t, server)
	want := `[{"inlayHints":{"includeInlayParameterNameHints":"all"}},{"includeInlayParameterNameHints":"all"},"all",null,null,true,{"flat":true,"typescript":{"inlayHints":{"includeInlayParameterNameHints":"all"}}}]`
	if string(resp.Result) != want {
		t.Errorf("configuration result = %s, want %s", resp.Result, want)
	}
}

func TestClientsKeepTheirOwnSettings(t *testing.T) {
	a, serverA := pipeClient(t)
	b, serverB := pipeClient(t)
	a.configure(nil, map[string]any{"typescript": map[string]any{"a": 1}})
	b.configure(nil, map[string]any{"typescript": map[string]any{"b": 2}})

	request := `{"jsonrpc":"2.0","id":1,"method":"workspace/configuration","params":{"items":[{"section":"typescript"}]}}`
	for _, s := range []*jsonrpc.Codec{serverA, serverB} {
		if err := s.Send(json.RawMessage(request)); err != nil {
			t.Fatal(err)
		}
	}
	if got := string(receiveWithin(t, serverA).Result); got != `[{"a":1}]` {
		t.Errorf("server A got %s", got)
	}
	if got := string(receiveWithin(t, serverB).Result); got != `[{"b":2}]` {
		t.Errorf("server B got %s", got)
	}
}
