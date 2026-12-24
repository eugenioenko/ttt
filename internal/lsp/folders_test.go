package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
)

func markProjects(t *testing.T, m *Manager, dirs ...string) {
	t.Helper()
	m.markerHints = func(config.LSPServerConfig) []string { return []string{"project"} }
	for _, dir := range dirs {
		if err := os.WriteFile(filepath.Join(dir, "project"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func folderManager(t *testing.T, mode string) (*Manager, func() string) {
	t.Helper()
	m := fakeServerManager(t, mode)
	events := make(chan string, 16)
	m.OnLog = func(_, _, message string) {
		if e, ok := strings.CutPrefix(message, "folders "); ok {
			events <- e
		}
	}
	t.Cleanup(m.Shutdown)
	return m, func() string {
		t.Helper()
		select {
		case e := <-events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("server was not told about the folders")
			return ""
		}
	}
}

func TestSharedServerFollowsFolders(t *testing.T) {
	m, next := folderManager(t, "folders")
	one, two, three := t.TempDir(), t.TempDir(), t.TempDir()
	want := func(kind string, folders ...string) {
		t.Helper()
		names := make([]string, len(folders))
		for i, f := range folders {
			names[i] = FileURI(f)
		}
		if got := next(); got != kind+" "+strings.Join(names, ",") {
			t.Fatalf("server got %q, want %s %v", got, kind, names)
		}
	}
	start := func() *Client {
		t.Helper()
		client, err := m.ClientForLanguage("fake", m.SharedRoot("fake", ""))
		if err != nil {
			t.Fatal(err)
		}
		return client
	}

	m.SetFolders([]string{one, two})
	client := start()
	want("init", one, two)

	m.SetFolders([]string{one, two, three})
	want("added", three)

	m.SetFolders([]string{two, three})
	if start() != client {
		t.Fatal("removing the first folder started a second server")
	}

	m.Stop("fake")
	if got := m.SharedRoot("fake", ""); got != two {
		t.Fatalf("root after restart = %q, want the first open folder %q", got, two)
	}

	client = start()
	want("init", two, three)
	m.SetFolders([]string{one})
	want("added", one)
	if start() != client {
		t.Fatal("switching to another folder started a second server")
	}
}

func TestFolderChangesOnlyReachServersThatAsked(t *testing.T) {
	m, next := folderManager(t, "folders-silent")
	one, two := t.TempDir(), t.TempDir()
	m.SetFolders([]string{one})
	client, err := m.ClientForLanguage("fake", m.SharedRoot("fake", ""))
	if err != nil {
		t.Fatal(err)
	}
	next()
	m.SetFolders([]string{one, two})
	if again, err := m.ClientForLanguage("fake", m.SharedRoot("fake", "")); err != nil || again != client {
		t.Fatalf("client = %p, %v, want %p", again, err, client)
	}
	got, _ := client.answer("workspace/workspaceFolders", nil)
	if folders := got.([]WorkspaceFolder); !slices.Equal(folders, workspaceFoldersOf([]string{one, two})) {
		t.Fatalf("workspace/workspaceFolders = %v", folders)
	}
	m.Stop("fake")
	time.Sleep(20 * time.Millisecond)
	if _, err := m.ClientForLanguage("fake", m.SharedRoot("fake", "")); err != nil {
		t.Fatal(err)
	}
	if e := next(); !strings.HasPrefix(e, "init ") {
		t.Fatalf("server that did not ask got %q", e)
	}
}

func TestServersThatDoNotShareFolders(t *testing.T) {
	off := false
	for name, cfg := range map[string]*config.LSPSettings{
		"setting off": {ShareServers: &off, Servers: map[string]config.LSPServerConfig{"s": {Command: []string{"x"}}}},
		"rootMarkers": {Servers: map[string]config.LSPServerConfig{"s": {Command: []string{"x"}, RootMarkers: []string{"m"}}}},
		"roslyn":      {Servers: map[string]config.LSPServerConfig{"s": {Command: []string{"roslyn-language-server"}}}},
	} {
		m := NewManager(cfg)
		m.SetFolders([]string{"/one", "/two"})
		if got := m.SharedRoot("s", "/one"); got != "" {
			t.Errorf("%s: shared root = %q, want none", name, got)
		}
	}
}

func TestChangeNotificationsAcceptsBoolAndID(t *testing.T) {
	for raw, want := range map[string]bool{`true`: true, `false`: false, `"id"`: true, `""`: false, `null`: false} {
		var n ChangeNotifications
		if err := json.Unmarshal([]byte(raw), &n); err != nil || bool(n) != want {
			t.Errorf("%s = %v, %v, want %v", raw, n, err, want)
		}
	}
}

func TestFolderChangesReachServersThatRegisterLater(t *testing.T) {
	m, next := folderManager(t, "folders-silent")
	one, two, three := t.TempDir(), t.TempDir(), t.TempDir()
	m.SetFolders([]string{one})
	client, err := m.ClientForLanguage("fake", m.SharedRoot("fake", ""))
	if err != nil {
		t.Fatal(err)
	}
	next()
	_, _ = client.answer("client/registerCapability", json.RawMessage(`{"registrations":[{"id":"f","method":"workspace/didChangeWorkspaceFolders"}]}`))
	m.SetFolders([]string{one, two})
	if got := next(); got != "added "+FileURI(two) {
		t.Fatalf("server got %q after registering", got)
	}
	_, _ = client.answer("client/unregisterCapability", json.RawMessage(`{"unregisterations":[{"id":"f","method":"workspace/didChangeWorkspaceFolders"}]}`))
	m.SetFolders([]string{one, two, three})
	m.syncFolders(client, "fake", one)
	client.foldersMu.Lock()
	registered := len(client.folderRegistrations)
	client.foldersMu.Unlock()
	if registered != 0 {
		t.Fatal("registration survived unregisterCapability")
	}
}

func TestFolderChangesKeepTheNewestList(t *testing.T) {
	m, _ := folderManager(t, "ok")
	one, two, three := t.TempDir(), t.TempDir(), t.TempDir()
	m.SetFolders([]string{one})
	client, err := m.ClientForLanguage("fake", m.SharedRoot("fake", ""))
	if err != nil {
		t.Fatal(err)
	}
	// Hold an older sync back until a newer list is set.
	client.folderSyncMu.Lock()
	m.SetFolders([]string{one, two})
	time.Sleep(20 * time.Millisecond)
	m.SetFolders([]string{one, two, three})
	client.folderSyncMu.Unlock()
	want := workspaceFoldersOf([]string{one, two, three})
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Equal(client.currentWorkspaceFolders(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("folders = %v, want %v", client.currentWorkspaceFolders(), want)
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	if got := client.currentWorkspaceFolders(); !slices.Equal(got, want) {
		t.Fatalf("an older list replaced the newest: %v", got)
	}
}

func TestSharedServerFollowsProjectsOfOpenedFiles(t *testing.T) {
	m, next := folderManager(t, "folders")
	one, two, three := t.TempDir(), t.TempDir(), t.TempDir()
	markProjects(t, m, one, two, three)
	open := func(project, wantRoot string) *Client {
		t.Helper()
		root := m.SharedRoot("fake", project)
		if root != wantRoot {
			t.Fatalf("root = %q, want %q", root, wantRoot)
		}
		client, err := m.ClientForLanguage("fake", root)
		if err != nil {
			t.Fatal(err)
		}
		return client
	}

	if root := m.SharedRoot("fake", one); root != one {
		t.Fatalf("root = %q, want %q", root, one)
	}
	client := open(two, one)
	if got := next(); got != "init "+FileURI(one)+","+FileURI(two) {
		t.Fatalf("server got %q", got)
	}
	if open(three, one) != client || open(two, one) != client {
		t.Fatal("a file from another project started a second server")
	}
	if got := next(); got != "added "+FileURI(three) {
		t.Fatalf("server got %q", got)
	}

	if !m.StopIdle("fake", one, func() bool { return true }) {
		t.Fatal("idle server was not stopped")
	}
	open(three, three)
	if got := next(); got != "init "+FileURI(three) {
		t.Fatalf("server started after an idle stop got %q", got)
	}
	m.Stop("fake")
	open(two, two)
	if got := next(); got != "init "+FileURI(two) {
		t.Fatalf("server started after a stop got %q", got)
	}

}

func TestSharedServerSurvivesSwitchingBetweenFilesAndFolders(t *testing.T) {
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "a"), filepath.Join(dir, "b"), t.TempDir()
	for _, d := range []string{a, b} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	type step struct {
		folders []string
		file    string
	}
	for _, tt := range []struct {
		name  string
		steps []step
		known []string
	}{
		{"add a project's folder", []step{{nil, a}, {nil, b}, {[]string{b}, b}}, []string{a, b}},
		{"add the first project's folder", []step{{nil, a}, {nil, b}, {[]string{a}, a}}, []string{a, b}},
		{"open the parent folder", []step{{nil, b}, {[]string{dir}, dir}}, []string{b, dir}},
		{"add an unrelated folder", []step{{nil, a}, {[]string{c}, c}}, []string{a, c}},
		{"close the workspace", []step{{[]string{a, b}, a}, {nil, b}}, []string{a, b}},
		{"close and reopen", []step{{[]string{a, b}, a}, {nil, b}, {[]string{b}, b}}, []string{a, b}},
		{"widen to the parent folder", []step{{[]string{b}, b}, {[]string{dir}, dir}}, []string{b, dir}},
		{"switch to an unrelated folder", []step{{[]string{a}, a}, {[]string{c}, c}}, []string{a, c}},
		{"switch to an unrelated folder and back", []step{{[]string{a, b}, a}, {[]string{c}, c}, {[]string{b}, b}}, []string{a, b, c}},
		{"remove one of two folders", []step{{[]string{a, b}, a}, {[]string{b}, b}}, []string{a, b}},
		{"remove a folder and add another", []step{{[]string{a, b}, b}, {[]string{b}, b}, {[]string{b, c}, c}}, []string{a, b, c}},
		{"replace a folder with a project already open", []step{{nil, a}, {nil, b}, {[]string{a}, a}, {[]string{b}, b}}, []string{a, b}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := fakeServerManager(t, "ok")
			t.Cleanup(m.Shutdown)
			markProjects(t, m, a, b)
			var first, last *Client
			for _, s := range tt.steps {
				m.SetFolders(s.folders)
				client, err := m.ClientForLanguage("fake", m.SharedRoot("fake", s.file))
				if err != nil {
					t.Fatal(err)
				}
				if first == nil {
					first = client
				}
				last = client
			}
			if first != last {
				t.Error("started a second server")
			}
			got := last.currentWorkspaceFolders()
			want := workspaceFoldersOf(tt.known)
			if len(got) != len(want) || slices.ContainsFunc(want, func(f WorkspaceFolder) bool { return !slices.Contains(got, f) }) {
				t.Errorf("server folders = %v, want %v", got, want)
			}
		})
	}
}

func TestSharedRootIsKeptWhileItsServerIsStillStarting(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{"s": {Command: []string{"x"}}}})
	one, two := t.TempDir(), t.TempDir()
	markProjects(t, m, one, two)
	m.SharedRoot("s", one)
	m.SharedRoot("s", two)
	m.SetFolders([]string{two})
	if got := m.SharedRoot("s", two); got != one {
		t.Fatalf("root = %q, want the root the opened files use %q", got, one)
	}
	if got := m.foldersFor("s", one); !slices.Contains(got, one) || !slices.Contains(got, two) {
		t.Fatalf("folders = %v, want both projects", got)
	}
}

func TestFailedSharedServerIsNotKept(t *testing.T) {
	m := NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{"s": {Command: []string{"/no/such/server"}}}})
	one, two := t.TempDir(), t.TempDir()
	if _, err := m.ClientForLanguage("s", m.SharedRoot("s", one)); err == nil {
		t.Fatal("expected the server to fail")
	}
	if got := m.SharedRoot("s", two); got != two {
		t.Fatalf("root for another project = %q, want %q", got, two)
	}
	if _, err := m.ClientForLanguage("s", two); err == nil {
		t.Fatal("expected the server to fail")
	}
	three := t.TempDir()
	m.SetFolders([]string{three})
	if got := m.SharedRoot("s", three); got != three {
		t.Fatalf("root for a new folder = %q, want %q", got, three)
	}
}

func TestServerIsNotToldAboutTheDirectoryOfAFileOutsideAnyProject(t *testing.T) {
	for _, share := range []bool{true, false} {
		m, next := folderManager(t, "folders")
		m.config.ShareServers = &share
		script, project, folder := t.TempDir(), t.TempDir(), t.TempDir()
		markProjects(t, m, project)
		open := func(dir string) {
			t.Helper()
			root := m.SharedRoot("fake", dir)
			if root == "" {
				root = dir
			}
			if _, err := m.ClientForLanguage("fake", root); err != nil {
				t.Fatal(err)
			}
		}
		want := func(event string) {
			t.Helper()
			if got := next(); got != event {
				t.Fatalf("share %v: server got %q, want %q", share, got, event)
			}
		}
		added := "added "
		if !share {
			added = "init "
		}
		open(script)
		want("init")
		open(project)
		want(added + FileURI(project))
		m.SetFolders([]string{folder})
		open(folder)
		want(added + FileURI(folder))
	}
}

func TestFirstFolderIsAnnouncedWithoutNullLists(t *testing.T) {
	client, server, _ := initializeWith(t, `{"workspace":{"workspaceFolders":{"changeNotifications":true}}}`)
	client.workspaceFolders = nil
	client.folderSyncMu.Lock()
	defer client.folderSyncMu.Unlock()
	sent := make(chan error, 1)
	go func() { sent <- client.setWorkspaceFolders([]string{"/project"}) }()
	msg := receiveWithin(t, server)
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	want := `{"event":{"added":[{"uri":"` + FileURI("/project") + `","name":"project"}],"removed":[]}}`
	if msg.Method != "workspace/didChangeWorkspaceFolders" || string(msg.Params) != want {
		t.Fatalf("got %s %s, want %s", msg.Method, msg.Params, want)
	}
}
