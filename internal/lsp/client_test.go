package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/eugenioenko/ttt/internal/jsonrpc"
	"io"
	"testing"
	"time"
)

func pipeClient(t *testing.T) (*Client, *jsonrpc.Codec) {
	t.Helper()
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	t.Cleanup(func() {
		_ = serverW.Close()
		_ = clientW.Close()
	})
	c := newClient(clientR, clientW, ClientHooks{})
	return c, jsonrpc.NewCodec(serverR, serverW)
}

func blockingReader(t *testing.T) io.Reader {
	t.Helper()
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() })
	return r
}

func receiveWithin(t *testing.T, codec *jsonrpc.Codec) jsonrpc.Message {
	t.Helper()
	type result struct {
		msg jsonrpc.Message
		err error
	}
	ch := make(chan result, 1)
	go func() {
		msg, err := codec.Receive()
		ch <- result{msg, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatal(r.err)
		}
		return r.msg
	case <-time.After(5 * time.Second):
		t.Fatal("no message from client")
		return jsonrpc.Message{}
	}
}

func TestClientCallAndResponse(t *testing.T) {
	c, server := pipeClient(t)
	serverDone := serveAsync(func() error {
		req, err := server.Receive()
		if err != nil {
			return err
		}
		return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{"status":"ok"}`)})
	})

	result, err := c.call("test/method", map[string]string{"key": "value"})
	requireNoError(t, <-serverDone)
	if err != nil {
		t.Fatal(err)
	}

	var parsed map[string]string
	if err := json.Unmarshal(result, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["status"] != "ok" {
		t.Fatalf("expected status ok, got %s", parsed["status"])
	}
}

func TestHoverContextCancellationDropsLateResponse(t *testing.T) {
	c, server := pipeClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.HoverContext(ctx, "file:///test.go", 1, 2)
		done <- err
	}()
	request := receiveWithin(t, server)
	if request.Method != "textDocument/hover" {
		t.Fatalf("request method = %q", request.Method)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("hover error = %v, want context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("hover cancellation waited for the server to read stdin")
	}
	message := receiveWithin(t, server)
	var params struct {
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(message.Params, &params); err != nil {
		t.Fatal(err)
	}
	if message.Method != "$/cancelRequest" || string(params.ID) != string(request.ID) {
		t.Fatalf("cancellation = %s %s, want request %s", message.Method, message.Params, request.ID)
	}
	if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: request.ID, Result: json.RawMessage(`{"contents":"stale"}`)}); err != nil {
		t.Fatal(err)
	}
	serverDone := serveAsync(func() error {
		req, err := server.Receive()
		if err != nil {
			return err
		}
		return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{"contents":"latest"}`)})
	})
	hover, err := c.Hover("file:///test.go", 2, 3)
	requireNoError(t, <-serverDone)
	if err != nil || hover == nil || hover.Contents.Value != "latest" {
		t.Fatalf("next hover = %v, error = %v", hover, err)
	}
}

func TestHoverContextAlreadyCancelledSendsNothing(t *testing.T) {
	var output bytes.Buffer
	c := newClient(blockingReader(t), &output, ClientHooks{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.HoverContext(ctx, "file:///test.go", 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("hover error = %v, want context cancellation", err)
	}
	if output.Len() != 0 {
		t.Fatal("cancelled hover sent a request")
	}
}

func TestCompletionAndSignatureHelpRespectCancellation(t *testing.T) {
	var output bytes.Buffer
	c := newClient(blockingReader(t), &output, ClientHooks{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Completion(ctx, "file:///test.go", 0, 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("completion error = %v, want context cancellation", err)
	}
	if _, err := c.SignatureHelp(ctx, "file:///test.go", 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("signature help error = %v, want context cancellation", err)
	}
	if output.Len() != 0 {
		t.Fatal("cancelled requests were sent")
	}
}

func TestDocumentSymbolsRespectCancellation(t *testing.T) {
	var output bytes.Buffer
	c := newClient(blockingReader(t), &output, ClientHooks{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.DocumentSymbols(ctx, "file:///test.go"); !errors.Is(err, context.Canceled) {
		t.Fatalf("document symbols error = %v, want context cancellation", err)
	}
	if output.Len() != 0 {
		t.Fatal("cancelled document symbols request was sent")
	}
}

func TestDocumentSymbolsCancellationSendsCancelRequest(t *testing.T) {
	c, server := pipeClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.DocumentSymbols(ctx, "file:///test.go")
		done <- err
	}()
	request := receiveWithin(t, server)
	if request.Method != "textDocument/documentSymbol" {
		t.Fatalf("request method = %q", request.Method)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("document symbols error = %v, want context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("document symbols cancellation waited for the server reply")
	}
	message := receiveWithin(t, server)
	var params struct {
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(message.Params, &params); err != nil {
		t.Fatal(err)
	}
	if message.Method != "$/cancelRequest" || string(params.ID) != string(request.ID) {
		t.Fatalf("cancellation = %s %s, want request %s", message.Method, message.Params, request.ID)
	}
}

func TestClientAnswersServerRequests(t *testing.T) {
	tests := []struct {
		name      string
		request   string
		wantID    string
		wantRes   string
		wantError int
	}{
		{
			name:    "register capability with string id",
			request: `{"jsonrpc":"2.0","id":"reg-1","method":"client/registerCapability","params":{"registrations":[]}}`,
			wantID:  `"reg-1"`,
			wantRes: `null`,
		},
		{
			name:    "unregister capability",
			request: `{"jsonrpc":"2.0","id":7,"method":"client/unregisterCapability","params":{"unregisterations":[]}}`,
			wantID:  `7`,
			wantRes: `null`,
		},
		{
			name:    "configuration returns one null per item",
			request: `{"jsonrpc":"2.0","id":"cfg","method":"workspace/configuration","params":{"items":[{"section":"typescript"},{"section":"javascript"}]}}`,
			wantID:  `"cfg"`,
			wantRes: `[null,null]`,
		},
		{
			name:    "diagnostic refresh",
			request: `{"jsonrpc":"2.0","id":3,"method":"workspace/diagnostic/refresh"}`,
			wantID:  `3`,
			wantRes: `null`,
		},
		{
			name:      "unknown method",
			request:   `{"jsonrpc":"2.0","id":"x","method":"window/showDocument","params":{}}`,
			wantID:    `"x"`,
			wantError: jsonrpc.CodeMethodNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, server := pipeClient(t)
			if err := server.Send(json.RawMessage(tt.request)); err != nil {
				t.Fatal(err)
			}
			reply := receiveWithin(t, server)
			if string(reply.ID) != tt.wantID {
				t.Errorf("reply id = %s, want %s", reply.ID, tt.wantID)
			}
			if tt.wantError != 0 {
				if reply.Error == nil || reply.Error.Code != tt.wantError {
					t.Errorf("reply error = %v, want code %d", reply.Error, tt.wantError)
				}
				if reply.Result != nil {
					t.Errorf("error reply carries result %s", reply.Result)
				}
			} else if string(reply.Result) != tt.wantRes || reply.Error != nil {
				t.Errorf("reply = result %s error %v, want result %s", reply.Result, reply.Error, tt.wantRes)
			}
		})
	}
}

func TestClientDiagnosticRefreshCallsHook(t *testing.T) {
	c, server := pipeClient(t)
	refreshed := make(chan struct{}, 1)
	c.OnDiagnosticRefresh = func() { refreshed <- struct{}{} }
	if err := server.Send(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"workspace/diagnostic/refresh"}`)); err != nil {
		t.Fatal(err)
	}
	receiveWithin(t, server)
	select {
	case <-refreshed:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh hook not called")
	}
}

func TestClientServerRequestDoesNotResolvePendingCall(t *testing.T) {
	c, server := pipeClient(t)
	serverDone := serveAsync(func() error {
		call, err := server.Receive()
		if err != nil {
			return err
		}
		// Same integer id as the outstanding call, but a request.
		if err := server.Send(json.RawMessage(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"method":"workspace/configuration","params":{"items":[{}]}}`, call.ID))); err != nil {
			return err
		}
		if _, err := server.Receive(); err != nil {
			return err
		}
		return server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: call.ID, Result: json.RawMessage(`"real"`)})
	})

	result, err := c.call("test/method", nil)
	requireNoError(t, <-serverDone)
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != `"real"` {
		t.Fatalf("call result = %s, want the server's reply", result)
	}
}

func TestClientNullIDNotificationIsDelivered(t *testing.T) {
	c, server := pipeClient(t)
	got := make(chan string, 1)
	c.OnDiagnostics = func(p PublishDiagnosticsParams) { got <- p.URI }
	if err := server.Send(json.RawMessage(`{"jsonrpc":"2.0","id":null,"method":"textDocument/publishDiagnostics","params":{"uri":"file:///a.ts","diagnostics":[]}}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case uri := <-got:
		if uri != "file:///a.ts" {
			t.Fatalf("diagnostics for %s, want file:///a.ts", uri)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("notification with null id was not delivered")
	}
}

func TestClientNotify(t *testing.T) {
	_, serverW := io.Pipe()
	serverR, clientW := io.Pipe()

	c := newClient(blockingReader(t), clientW, ClientHooks{})

	serverCodec := jsonrpc.NewCodec(serverR, serverW)

	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err := serverCodec.Receive()
		if err != nil {
			t.Error(err)
			return
		}
		if resp.ID != nil {
			t.Error("notification should have no id")
		}
		if resp.Method != "textDocument/didOpen" {
			t.Errorf("expected didOpen, got %s", resp.Method)
		}
	}()

	err := c.notify("textDocument/didOpen", map[string]string{"uri": "file:///test.go"})
	if err != nil {
		t.Fatal(err)
	}
	<-done
}

func TestClientConnectionClosed(t *testing.T) {
	clientR, serverW := io.Pipe()
	var buf bytes.Buffer

	c := newClient(clientR, &buf, ClientHooks{})

	requireNoError(t, serverW.Close())

	_, err := c.call("test/method", nil)
	if err == nil {
		t.Fatal("expected error on closed connection")
	}
}

func TestParseDocumentSymbolsHierarchical(t *testing.T) {
	data := json.RawMessage(`[
		{"name": "Server", "kind": 23, "range": {"start": {"line": 4, "character": 0}, "end": {"line": 9, "character": 1}},
		 "selectionRange": {"start": {"line": 4, "character": 5}, "end": {"line": 4, "character": 11}},
		 "children": [
			{"name": "Start", "kind": 6, "range": {"start": {"line": 6, "character": 0}, "end": {"line": 8, "character": 1}},
			 "selectionRange": {"start": {"line": 6, "character": 17}, "end": {"line": 6, "character": 22}}}
		 ]}
	]`)
	symbols, err := parseDocumentSymbols(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) != 1 {
		t.Fatalf("expected 1 symbol, got %d", len(symbols))
	}
	s := symbols[0]
	if s.Name != "Server" || s.Kind != SKStruct {
		t.Errorf("unexpected root symbol: %+v", s)
	}
	if s.SelectionRange.Start.Line != 4 || s.SelectionRange.Start.Character != 5 {
		t.Errorf("unexpected selectionRange: %+v", s.SelectionRange)
	}
	if len(s.Children) != 1 || s.Children[0].Name != "Start" || s.Children[0].Kind != SKMethod {
		t.Errorf("unexpected children: %+v", s.Children)
	}
}

func TestParseDocumentSymbolsFlat(t *testing.T) {
	data := json.RawMessage(`[
		{"name": "helper", "kind": 12, "containerName": "main",
		 "location": {"uri": "file:///a.go", "range": {"start": {"line": 10, "character": 5}, "end": {"line": 12, "character": 1}}}},
		{"name": "main", "kind": 12,
		 "location": {"uri": "file:///a.go", "range": {"start": {"line": 2, "character": 5}, "end": {"line": 8, "character": 1}}}}
	]`)
	symbols, err := parseDocumentSymbols(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) != 2 {
		t.Fatalf("expected 2 symbols, got %d", len(symbols))
	}
	if symbols[0].Name != "main" || symbols[1].Name != "helper" {
		t.Errorf("expected document order main, helper; got %s, %s", symbols[0].Name, symbols[1].Name)
	}
	if symbols[0].SelectionRange.Start.Line != 2 {
		t.Errorf("expected selectionRange from location, got %+v", symbols[0].SelectionRange)
	}
}

func TestParseDocumentSymbolsEmpty(t *testing.T) {
	symbols, err := parseDocumentSymbols(json.RawMessage(`[]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) != 0 {
		t.Fatalf("expected no symbols, got %d", len(symbols))
	}
}

func TestCodeActionSendsEmptyDiagnosticsArray(t *testing.T) {
	c, server := pipeClient(t)
	go func() {
		_, _ = c.CodeAction("file:///a.ts", Range{}, []string{"source.organizeImports"})
	}()

	req := receiveWithin(t, server)
	if req.Method != "textDocument/codeAction" {
		t.Fatalf("expected textDocument/codeAction, got %s", req.Method)
	}

	// Kept raw: decoding into []Diagnostic would turn null into a nil slice and
	// erase the distinction this test exists to catch. TypeScript 7 rejects a
	// null diagnostics field with -32602.
	var params struct {
		Context struct {
			Diagnostics json.RawMessage       `json:"diagnostics"`
			TriggerKind CodeActionTriggerKind `json:"triggerKind"`
		} `json:"context"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatalf("unmarshal params: %v", err)
	}
	if string(params.Context.Diagnostics) != "[]" {
		t.Fatalf("expected diagnostics to serialize as [], got %s", params.Context.Diagnostics)
	}
	if params.Context.TriggerKind != CodeActionInvoked {
		t.Fatalf("trigger kind = %d, want invoked", params.Context.TriggerKind)
	}

	if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage("[]")}); err != nil {
		t.Error(err)
	}
}

func TestCodeActionSendsDiagnostics(t *testing.T) {
	c, server := pipeClient(t)
	want := []Diagnostic{{
		Range: Range{
			Start: Position{Line: 2, Character: 3},
			End:   Position{Line: 2, Character: 7},
		},
		Severity: 1,
		Source:   "compiler",
		Message:  "undefined: missing",
	}}
	go func() {
		_, _ = c.CodeActionWithDiagnostics(t.Context(), "file:///a.go", Range{}, nil, want)
	}()

	req := receiveWithin(t, server)
	var params CodeActionParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if len(params.Context.Diagnostics) != 1 || params.Context.Diagnostics[0] != want[0] {
		t.Fatalf("diagnostics = %+v, want %+v", params.Context.Diagnostics, want)
	}
	if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage("[]")}); err != nil {
		t.Error(err)
	}
}

func TestCodeActionParsesGoplsCommand(t *testing.T) {
	c, server := pipeClient(t)
	done := make(chan []CodeAction, 1)
	go func() {
		actions, _ := c.CodeAction("file:///a.go", Range{}, nil)
		done <- actions
	}()
	req := receiveWithin(t, server)
	if err := server.Send(jsonrpc.Reply{
		JSONRPC: "2.0", ID: req.ID,
		Result: json.RawMessage(`[{"title":"Extract variable","kind":"refactor.extract.variable","command":{"title":"Extract variable","command":"gopls.apply_fix","arguments":[{"Fix":"extract_variable"}]}}]`),
	}); err != nil {
		t.Error(err)
	}
	select {
	case actions := <-done:
		if len(actions) != 1 || actions[0].Command == nil {
			t.Fatalf("actions = %+v, want a command-bearing action", actions)
		}
		cmd := actions[0].Command
		if cmd.Command != "gopls.apply_fix" || len(cmd.Arguments) != 1 || string(cmd.Arguments[0]) != `{"Fix":"extract_variable"}` {
			t.Fatalf("command = %+v, want gopls apply_fix with arguments", cmd)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CodeAction did not return")
	}
}

func TestExecuteCommandRequest(t *testing.T) {
	c, server := pipeClient(t)
	done := make(chan error, 1)
	go func() {
		done <- c.ExecuteCommand("gopls.apply_fix", []json.RawMessage{json.RawMessage(`{"Fix":"extract_variable"}`)})
	}()
	req := receiveWithin(t, server)
	if req.Method != "workspace/executeCommand" {
		t.Fatalf("method = %q, want workspace/executeCommand", req.Method)
	}
	var params ExecuteCommandParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params.Command != "gopls.apply_fix" || len(params.Arguments) != 1 {
		t.Fatalf("params = %+v, want gopls.apply_fix with one argument", params)
	}
	if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage("null")}); err != nil {
		t.Error(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestResolveCodeActionRequest(t *testing.T) {
	c, server := pipeClient(t)
	done := make(chan *CodeAction, 1)
	go func() {
		resolved, err := c.ResolveCodeAction(CodeAction{Title: "Add using", Data: json.RawMessage(`{"UniqueIdentifier":"Add using"}`)})
		if err != nil {
			t.Error(err)
		}
		done <- resolved
	}()
	req := receiveWithin(t, server)
	if req.Method != "codeAction/resolve" {
		t.Fatalf("method = %q, want codeAction/resolve", req.Method)
	}
	var action CodeAction
	if err := json.Unmarshal(req.Params, &action); err != nil {
		t.Fatal(err)
	}
	if action.Title != "Add using" || len(action.Data) == 0 {
		t.Fatalf("action = %+v, want the unresolved action round-tripped", action)
	}
	if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID,
		Result: json.RawMessage(`{"title":"Add using","edit":{"changes":{"file:///a.cs":[]}}}`)}); err != nil {
		t.Error(err)
	}
	select {
	case resolved := <-done:
		if resolved == nil || resolved.Edit == nil {
			t.Fatalf("resolved action = %+v, want the server's edit", resolved)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ResolveCodeAction did not return")
	}
}

func TestResolveFixAllCodeActionRequest(t *testing.T) {
	c, server := pipeClient(t)
	done := make(chan *CodeAction, 1)
	go func() {
		resolved, err := c.ResolveFixAllCodeAction("Fix All: Add using", json.RawMessage(`{"FixAllFlavors":["Document"]}`), "Document")
		if err != nil {
			t.Error(err)
		}
		done <- resolved
	}()
	req := receiveWithin(t, server)
	if req.Method != "codeAction/resolveFixAll" {
		t.Fatalf("method = %q, want codeAction/resolveFixAll", req.Method)
	}
	var params struct {
		Title string          `json:"title"`
		Data  json.RawMessage `json:"data"`
		Scope string          `json:"scope"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params.Title != "Fix All: Add using" || params.Scope != "Document" || string(params.Data) != `{"FixAllFlavors":["Document"]}` {
		t.Fatalf("params = %+v, want the title, data and selected scope", params)
	}
	if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID,
		Result: json.RawMessage(`{"title":"Fix All: Add using","edit":{"changes":{"file:///a.cs":[]}}}`)}); err != nil {
		t.Error(err)
	}
	select {
	case resolved := <-done:
		if resolved == nil || resolved.Edit == nil {
			t.Fatalf("resolved action = %+v, want the server's edit", resolved)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ResolveFixAllCodeAction did not return")
	}
}

func TestWorkspaceApplyEditUsesHandler(t *testing.T) {
	c, _ := pipeClient(t)
	c.OnApplyEdit = func(edit WorkspaceEdit) ApplyWorkspaceEditResult {
		if len(edit.Changes) != 1 {
			t.Errorf("workspace edit = %+v, want one file change", edit)
		}
		return ApplyWorkspaceEditResult{Applied: true}
	}
	result, err := c.answer("workspace/applyEdit", json.RawMessage(`{"edit":{"changes":{"file:///a.go":[]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := result.(ApplyWorkspaceEditResult); !ok || !got.Applied {
		t.Fatalf("result = %#v, want applied result", result)
	}
}

func TestWorkspaceSymbolsRequestAndParse(t *testing.T) {
	c, server := pipeClient(t)
	c.workspaceSymbols = true
	done := make(chan []WorkspaceSymbol, 1)
	go func() {
		symbols, err := c.WorkspaceSymbols(context.Background(), "fakeWorkspace")
		if err != nil {
			t.Errorf("WorkspaceSymbols: %v", err)
		}
		done <- symbols
	}()
	req := receiveWithin(t, server)
	if req.Method != "workspace/symbol" {
		t.Fatalf("method = %q, want workspace/symbol", req.Method)
	}
	var params WorkspaceSymbolParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params.Query != "fakeWorkspace" {
		t.Fatalf("params = %+v, want query fakeWorkspace", params)
	}
	if err := server.Send(jsonrpc.Reply{JSONRPC: "2.0", ID: req.ID,
		Result: json.RawMessage(`[{"name":"fakeWorkspaceTarget","kind":12,"containerName":"FakeContainer","location":{"uri":"file:///other.js","range":{"start":{"line":2,"character":9},"end":{"line":2,"character":29}}}}]`)}); err != nil {
		t.Error(err)
	}
	select {
	case symbols := <-done:
		if len(symbols) != 1 || symbols[0].Name != "fakeWorkspaceTarget" || symbols[0].ContainerName != "FakeContainer" ||
			symbols[0].Location.URI != "file:///other.js" || symbols[0].Location.Range.Start.Line != 2 || symbols[0].Location.Range.Start.Character != 9 {
			t.Fatalf("symbols = %+v, want fakeWorkspaceTarget in file:///other.js at 2:9", symbols)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WorkspaceSymbols did not return")
	}
}

func TestWorkspaceSymbolsUnsupportedSendsNothing(t *testing.T) {
	var output bytes.Buffer
	c := newClient(blockingReader(t), &output, ClientHooks{})
	if c.SupportsWorkspaceSymbols() {
		t.Fatal("client without workspaceSymbolProvider reported support")
	}
	symbols, err := c.WorkspaceSymbols(context.Background(), "anything")
	if err != nil || symbols != nil {
		t.Fatalf("WorkspaceSymbols = %v, %v, want nil, nil", symbols, err)
	}
	if output.Len() != 0 {
		t.Fatal("unsupported workspace symbols request was sent")
	}
}

func serveAsync(serve func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- serve() }()
	return done
}
