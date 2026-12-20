package symbolserver

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func requireRipgrep(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("ripgrep not installed")
	}
}

func TestWorkspaceSymbolDocumentLifecycle(t *testing.T) {
	requireRipgrep(t)
	root := t.TempDir()
	path := filepath.Join(root, "Alias Source.cs")
	const disk = "class DiskAlias {}"
	if err := os.WriteFile(path, []byte(disk), 0o600); err != nil {
		t.Fatal(err)
	}
	uri := lsp.FileURI(path)
	var in, out bytes.Buffer
	client := jsonrpc.NewCodec(nil, &in)
	send := func(id, method string, params any) {
		t.Helper()
		msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id != "" {
			msg["id"] = id
		}
		if err := client.Send(msg); err != nil {
			t.Fatal(err)
		}
	}
	query := func(id string) { send(id, "workspace/symbol", map[string]string{"query": "Alias"}) }
	query("before-init")
	send("init", "initialize", map[string]any{"rootUri": "https://example.invalid", "workspaceFolders": []map[string]string{{"uri": lsp.FileURI(root)}}})
	send("", "initialized", nil)
	query("disk")
	send("", "textDocument/didOpen", map[string]any{"textDocument": document{URI: uri, Version: 1, Text: "/* 😊 */ class OpenAlias {}"}})
	query("open")
	send("", "textDocument/didChange", map[string]any{
		"textDocument":   document{URI: uri, Version: 2},
		"contentChanges": []map[string]string{{"text": "// unsaved\rclass RenamedAlias {}"}},
	})
	query("renamed")
	send("", "textDocument/didClose", map[string]any{"textDocument": document{URI: uri}})
	query("closed")
	send("stop", "shutdown", nil)
	send("", "exit", nil)
	if err := Serve(&in, &out, ""); err != nil {
		t.Fatal(err)
	}
	replies := jsonrpc.NewCodec(&out, nil)
	receive := func(id string) jsonrpc.Message {
		t.Helper()
		msg, err := replies.Receive()
		if err != nil || string(msg.ID) != `"`+id+`"` {
			t.Fatalf("%s: reply=%+v err=%v", id, msg, err)
		}
		return msg
	}
	if e := receive("before-init").Error; e == nil || e.Code != -32002 {
		t.Fatalf("pre-initialize request: %v", e)
	}
	init := receive("init")
	if !bytes.Contains(init.Result, []byte(`"workspaceSymbolProvider":true`)) || !bytes.Contains(init.Result, []byte(`"change":1`)) {
		t.Fatalf("initialize result: %s", init.Result)
	}
	for _, want := range []struct {
		id, name  string
		line, col int
	}{
		{"disk", "DiskAlias", 0, 6},
		{"open", "OpenAlias", 0, 15},
		{"renamed", "RenamedAlias", 1, 6},
		{"closed", "DiskAlias", 0, 6},
	} {
		msg := receive(want.id)
		var got []symbol
		if err := json.Unmarshal(msg.Result, &got); err != nil || len(got) != 1 {
			t.Fatalf("%s: result %s (error: %v)", want.id, msg.Result, err)
		}
		expected := symbol{Name: want.name, Kind: 5, Location: location{URI: uri, Range: span{
			Start: position{want.line, want.col},
			End:   position{want.line, want.col + len(want.name)},
		}}}
		if got[0] != expected {
			t.Errorf("%s: got %+v, want %+v", want.id, got[0], expected)
		}
	}
	if got := string(receive("stop").Result); got != "null" || out.Len() != 0 {
		t.Fatalf("shutdown result=%q, trailing bytes=%d", got, out.Len())
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != disk {
		t.Fatalf("file changed: %q, %v", data, err)
	}
}
