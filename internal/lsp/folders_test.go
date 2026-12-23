package lsp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
)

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
		client, err := m.ClientForLanguage("fake", m.SharedRoot("fake"))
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
	want("removed", one)
	if start() != client {
		t.Fatal("removing the first folder started a second server")
	}

	m.Stop("fake")
	if got := m.SharedRoot("fake"); got != two {
		t.Fatalf("root after restart = %q, want the first open folder %q", got, two)
	}

	start()
	want("init", two, three)
	m.SetFolders([]string{one})
	if got := m.SharedRoot("fake"); got != one {
		t.Fatalf("root = %q, want the newly opened folder %q", got, one)
	}
	if start() == client {
		t.Fatal("an unrelated folder reused the old server")
	}
	want("init", one)
}

func TestFolderChangesOnlyReachServersThatAsked(t *testing.T) {
	m, next := folderManager(t, "folders-silent")
	one, two := t.TempDir(), t.TempDir()
	m.SetFolders([]string{one})
	client, err := m.ClientForLanguage("fake", m.SharedRoot("fake"))
	if err != nil {
		t.Fatal(err)
	}
	next()
	m.SetFolders([]string{one, two})
	if again, err := m.ClientForLanguage("fake", m.SharedRoot("fake")); err != nil || again != client {
		t.Fatalf("client = %p, %v, want %p", again, err, client)
	}
	got, _ := client.answer("workspace/workspaceFolders", nil)
	if folders := got.([]WorkspaceFolder); !slices.Equal(folders, workspaceFoldersOf([]string{one, two})) {
		t.Fatalf("workspace/workspaceFolders = %v", folders)
	}
	m.Stop("fake")
	time.Sleep(20 * time.Millisecond)
	if _, err := m.ClientForLanguage("fake", m.SharedRoot("fake")); err != nil {
		t.Fatal(err)
	}
	if e := next(); !strings.HasPrefix(e, "init ") {
		t.Fatalf("server that did not ask got %q", e)
	}
}

func TestServersThatDoNotShareFolders(t *testing.T) {
	off := false
	for name, cfg := range map[string]*config.LSPSettings{
		"setting off": {ShareServerAcrossFolders: &off, Servers: map[string]config.LSPServerConfig{"s": {Command: []string{"x"}}}},
		"rootMarkers": {Servers: map[string]config.LSPServerConfig{"s": {Command: []string{"x"}, RootMarkers: []string{"m"}}}},
		"roslyn":      {Servers: map[string]config.LSPServerConfig{"s": {Command: []string{"roslyn-language-server"}}}},
	} {
		m := NewManager(cfg)
		m.SetFolders([]string{"/one", "/two"})
		if got := m.SharedRoot("s"); got != "" {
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
