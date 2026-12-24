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
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one"), filepath.Join(dir, "two")
	m := NewManager(&config.LSPSettings{})
	m.Excludes = func(server, path string) bool {
		return server == "go" && filepath.Base(path) == "ignored.go"
	}
	client, server, _ := initializeWith(t, `{}`)
	m.servers[clientKey("go", one)] = &serverStart{client: client}
	if roots := m.FileWatchRoots(); len(roots) != 0 {
		t.Fatalf("unexpected roots before registration: %v", roots)
	}
	m.NotifyFileChange(filepath.Join(one, "early.go"), FileCreated)
	watchRequest(t, server, "client/registerCapability", fmt.Sprintf(`{"registrations":[
		{"id":"sources","method":"workspace/didChangeWatchedFiles","registerOptions":{"watchers":[
			{"globPattern":"**/*.{go,mod}"},
			{"globPattern":"**/*.new","kind":1},
			{"globPattern":{"baseUri":%q,"pattern":"**/*.go"},"kind":2}
		]}},
		{"id":"configs","method":"workspace/didChangeWatchedFiles","registerOptions":{"watchers":[
			{"globPattern":{"baseUri":{"uri":%q,"name":"second"},"pattern":"*.json"},"kind":4}
		]}}
	]}`, FileURI(two), FileURI(two)))
	if err := client.setWorkspaceFolders([]string{one, two}); err != nil {
		t.Fatal(err)
	}
	if roots := m.FileWatchRoots(); !slices.Equal(roots, []string{one, two}) {
		t.Fatalf("watched roots = %v", roots)
	}
	a, b, c := filepath.Join(one, "go.mod"), filepath.Join(two, "lib", "a b.go"), filepath.Join(two, "old.json")
	m.NotifyFileChange(a, FileCreated)
	m.NotifyFileChange(a, FileChanged)
	m.BeforeFileSave(b)
	m.NotifyFileChange(b, FileCreated)
	m.NotifyFileOperation(b, FileChanged)
	m.NotifyFileChange(b, FileCreated)
	m.NotifyFileChange(b, FileChanged)
	m.NotifyFileChange(b, FileChanged)
	m.NotifyFileChange(c, FileDeleted)
	fresh := filepath.Join(one, "created.new")
	m.NotifyFileOperation(fresh, FileCreated)
	m.NotifyFileChange(fresh, FileCreated)
	m.NotifyFileOperation(fresh, FileChanged)
	temporary := filepath.Join(one, "temporary.go")
	m.NotifyFileOperation(temporary, FileCreated)
	m.NotifyFileOperation(temporary, FileDeleted)
	removed := filepath.Join(one, "removed.go")
	m.NotifyFileChange(removed, FileCreated)
	m.NotifyFileChange(removed, FileDeleted)
	generated := filepath.Join(one, "generated.new")
	m.NotifyFileChange(generated, FileCreated)
	m.NotifyFileChange(generated, FileDeleted)
	m.NotifyFileChange(generated, FileCreated)
	m.NotifyFileOperation(generated, FileChanged)
	external := filepath.Join(one, "external.new")
	m.NotifyFileChange(external, FileCreated)
	m.NotifyFileChange(external, FileChanged)
	m.BeforeFileSave(external)
	m.NotifyFileOperation(external, FileChanged)
	atomic := filepath.Join(one, "existing.new")
	m.BeforeFileSave(atomic)
	m.NotifyFileChange(atomic, FileCreated)
	m.NotifyFileOperation(atomic, FileChanged)
	delayed := filepath.Join(one, "delayed.new")
	m.NotifyFileChange(delayed, FileCreated)
	m.NotifyFileOperation(delayed, FileCreated)
	old := filepath.Join(one, "src", "deep", "x.go")
	mid := filepath.Join(one, "mid", "deep", "x.go")
	m.NotifyFileOperation(old, FileDeleted)
	m.NotifyFileOperation(mid, FileCreated)
	m.NotifyFileOperation(mid, FileDeleted)
	m.NotifyFileOperation(filepath.Join(one, "node_modules", "deep", "x.go"), FileCreated)
	m.NotifyFileChange(filepath.Join(one, "other.json"), FileDeleted)
	m.NotifyFileChange(filepath.Join(two, "new.json"), FileCreated)
	m.NotifyFileChange(filepath.Join(two, "other.json"), FileChanged)
	m.NotifyFileChange(filepath.Join(two, "lib", "other.json"), FileDeleted)
	for _, rel := range []string{"ignored.go", ".git/config.go", "src/node_modules/x.go", "lib.ts", "../one-more/x.go"} {
		m.NotifyFileChange(filepath.Join(one, rel), FileChanged)
	}
	wantFileChanges(t, server, FileEvent{FileURI(a), 1}, FileEvent{FileURI(b), 2}, FileEvent{FileURI(c), 3},
		FileEvent{FileURI(fresh), 1}, FileEvent{FileURI(generated), 1}, FileEvent{FileURI(external), 1},
		FileEvent{FileURI(delayed), 1}, FileEvent{FileURI(old), 3})

	watchRequest(t, server, "client/unregisterCapability", `{"unregisterations":[{"id":"sources","method":"workspace/didChangeWatchedFiles"}]}`)
	m.NotifyFileChange(b, FileChanged)
	m.NotifyFileChange(c, FileDeleted)
	wantFileChanges(t, server, FileEvent{FileURI(c), 3})
}

func TestWatchedFilesStayWithTheirServer(t *testing.T) {
	one, two := t.TempDir(), t.TempDir()
	m := NewManager(&config.LSPSettings{})
	register := func(root, watcher string) *jsonrpc.Codec {
		c, s, _ := initializeWith(t, `{}`)
		m.servers[clientKey("fake", root)] = &serverStart{client: c}
		watchRequest(t, s, "client/registerCapability", fmt.Sprintf(`{"registrations":[
			{"id":"same","method":"workspace/didChangeWatchedFiles","registerOptions":{"watchers":[%s]}}
		]}`, watcher))
		return s
	}
	a := register(one, `{"globPattern":"**/*.go","kind":2}`)
	b := register(two, fmt.Sprintf(`{"globPattern":{"baseUri":%q,"pattern":"src/*.go"}}`, FileURI(two)))
	x, y := filepath.Join(one, "src", "x.go"), filepath.Join(two, "src", "y.go")
	m.NotifyFileChange(x, FileDeleted)
	m.NotifyFileChange(x, FileCreated)
	replaced := filepath.Join(one, "replaced.go")
	m.NotifyFileOperation(replaced, FileDeleted)
	m.NotifyFileOperation(replaced, FileCreated)
	m.NotifyFileChange(replaced, FileChanged)
	m.NotifyFileChange(y, FileCreated)
	m.NotifyFileOperation(y, FileCreated)
	m.NotifyFileOperation(y, FileDeleted)
	m.NotifyFileOperation(y, FileCreated)
	m.NotifyFileChange(filepath.Join(two, "extra.go"), FileChanged)
	wantFileChanges(t, a, FileEvent{FileURI(x), FileChanged}, FileEvent{FileURI(replaced), FileChanged})
	wantFileChanges(t, b, FileEvent{FileURI(y), FileCreated})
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
