package lsp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
)

func watchRequest(t *testing.T, server *jsonrpc.Codec, method, params string) {
	t.Helper()
	request := fmt.Sprintf(`{"jsonrpc":"2.0","id":99,"method":%q,"params":%s}`, method, params)
	if err := server.Send(json.RawMessage(request)); err != nil {
		t.Fatal(err)
	}
	if reply := receiveWithin(t, server); string(reply.ID) != "99" || string(reply.Result) != "null" {
		t.Fatalf("%s reply = %+v", method, reply)
	}
}

func wantFileChanges(t *testing.T, server *jsonrpc.Codec, want ...FileEvent) {
	t.Helper()
	msg := receiveWithin(t, server)
	if !msg.IsNotification() || msg.Method != "workspace/didChangeWatchedFiles" {
		t.Fatalf("expected file notification, got %+v", msg)
	}
	var p DidChangeWatchedFilesParams
	if err := json.Unmarshal(msg.Params, &p); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Changes, want) {
		t.Fatalf("changes = %v, want %v", p.Changes, want)
	}
}

func TestWatchedFilesRegistrationAndBatching(t *testing.T) {
	one, two := t.TempDir(), t.TempDir()
	m := NewManager(&config.LSPSettings{})
	m.Excludes = func(server, path string) bool {
		return server == "go" && filepath.Base(path) == "ignored.go"
	}
	client, shared, _ := initializeWith(t, `{}`)
	other, single, _ := initializeWith(t, `{}`)
	m.servers[clientKey("go", one)] = &serverStart{client: client}
	m.servers[clientKey("other", two)] = &serverStart{client: other}
	m.NotifyFileChange(filepath.Join(one, "early.go"), FileCreated)
	watchRequest(t, shared, "client/registerCapability", fmt.Sprintf(`{"registrations":[
		{"id":"sources","method":"workspace/didChangeWatchedFiles","registerOptions":{"watchers":[
			{"globPattern":"**/*.{go,mod}"}, {"globPattern":"**/*.new","kind":1},
			{"globPattern":{"baseUri":%q,"pattern":"**/*.go"},"kind":2}
		]}},
		{"id":"configs","method":"workspace/didChangeWatchedFiles","registerOptions":{"watchers":[
			{"globPattern":{"baseUri":{"uri":%q,"name":"second"},"pattern":"*.json"},"kind":4}
		]}}
	]}`, FileURI(two), FileURI(two)))
	watchRequest(t, single, "client/registerCapability", `{"registrations":[
		{"id":"sources","method":"workspace/didChangeWatchedFiles","registerOptions":{"watchers":[{"globPattern":"**/*.go","kind":2}]}}
	]}`)
	if err := client.setWorkspaceFolders([]string{one, two}); err != nil {
		t.Fatal(err)
	}

	// The two servers share an ID, but have different roots and watch kinds.
	mod, src, cfg := filepath.Join(one, "go.mod"), filepath.Join(two, "lib", "a b.go"), filepath.Join(two, "old.json")
	m.NotifyFileChange(mod, FileCreated)
	m.NotifyFileChange(mod, FileChanged)
	m.NotifyFileChange(src, FileDeleted)
	m.NotifyFileChange(src, FileCreated)
	m.NotifyFileChange(src, FileChanged)
	m.NotifyFileChange(cfg, FileDeleted)
	fresh, tmp := filepath.Join(one, "created.new"), filepath.Join(one, "tmp.go")
	m.NotifyFileChange(fresh, FileCreated)
	m.NotifyFileChange(fresh, FileDeleted)
	m.NotifyFileChange(fresh, FileCreated)
	m.NotifyFileChange(fresh, FileChanged)
	m.NotifyFileChange(filepath.Join(one, "existing.new"), FileChanged)
	m.NotifyFileChange(tmp, FileCreated)
	m.NotifyFileChange(tmp, FileDeleted)
	for _, rel := range []string{"ignored.go", ".git/config.go", "src/node_modules/x.go", "lib.ts", "../outside.go"} {
		m.NotifyFileChange(filepath.Join(one, rel), FileChanged)
	}
	m.NotifyFileChange(filepath.Join(one, "other.json"), FileDeleted)
	m.NotifyFileChange(filepath.Join(two, "new.json"), FileCreated)
	m.NotifyFileChange(filepath.Join(two, "lib", "other.json"), FileDeleted)
	wantFileChanges(t, shared, FileEvent{FileURI(mod), FileCreated}, FileEvent{FileURI(src), FileChanged},
		FileEvent{FileURI(cfg), FileDeleted}, FileEvent{FileURI(fresh), FileCreated})
	wantFileChanges(t, single, FileEvent{FileURI(src), FileChanged})

	watchRequest(t, shared, "client/unregisterCapability", `{"unregisterations":[{"id":"sources","method":"workspace/didChangeWatchedFiles"}]}`)
	m.NotifyFileChange(src, FileChanged)
	m.NotifyFileChange(cfg, FileDeleted)
	wantFileChanges(t, shared, FileEvent{FileURI(cfg), FileDeleted})
	wantFileChanges(t, single, FileEvent{FileURI(src), FileChanged})
}

func TestWatchedFilePatterns(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "src", "test1.go")
	for _, tt := range []struct {
		glob string
		want bool
	}{
		{fmt.Sprintf("%q", filepath.ToSlash(filepath.Join(root, "src", "test[0-9].go"))), true},
		{fmt.Sprintf(`"{%s,elsewhere}/**/*.go"`, filepath.ToSlash(root)), true},
		{fmt.Sprintf(`"{%s/other,elsewhere}/**/*.go"`, filepath.ToSlash(root)), false},
		{`"**/test[!2].go"`, true},
		{`"*.go"`, false},
		{`"**/test[.go"`, false},
		{`{"baseUri":"https://invalid.example/","pattern":"**"}`, false},
		{fmt.Sprintf(`{"baseUri":%q,"pattern":"**"}`, FileURI(filepath.Join(root, "other"))), false},
	} {
		opt := fmt.Sprintf(`{"watchers":[{"globPattern":%s}]}`, tt.glob)
		ws := parseFileWatchers(json.RawMessage(opt))
		if got := matchesFileWatchers(ws, []string{root}, path, FileChanged); got != tt.want {
			t.Errorf("%s matched = %t, want %t", tt.glob, got, tt.want)
		}
	}
}
