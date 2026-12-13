package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/term"
)

func missingGoServerApp(t *testing.T) (*App, string) {
	t.Helper()
	a := buildTestApp(t, config.DefaultSettings())
	sim := term.NewSimScreen()
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{"ttt-test-missing-server"}, Languages: map[string]string{".go": "go"}},
	}})
	path := filepath.Join(t.TempDir(), "a.go")
	if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	requireNoError(t, a.EditorGroup.OpenFile(path))
	return a, path
}

func TestRestartReopensAfterTheInFlightSend(t *testing.T) {
	a, path := missingGoServerApp(t)
	inFlight := make(chan struct{})
	setTestLSPDocument(a, path, "go", &lspDocument{version: 3, tail: inFlight})

	a.handleLSPServerStopped(&LSPServerStopped{Server: "go", WorkDir: filepath.Dir(path)})
	reopened := a.lspDocs.target(path, "go").sent
	select {
	case <-reopened:
		t.Fatal("document was reopened before the send already in flight")
	case <-time.After(50 * time.Millisecond):
	}
	close(inFlight)
	select {
	case <-reopened:
	case <-time.After(5 * time.Second):
		t.Fatal("document never reopened after the in-flight send")
	}
}

func TestOpenFromBeforeRestartIsNotSent(t *testing.T) {
	for _, action := range []string{"restart", "reopen", "close"} {
		t.Run(action, func(t *testing.T) {
			a, path, logPath := fakeRestartApp(t)
			previous := make(chan struct{})
			setTestLSPDocument(a, path, "go", &lspDocument{tail: previous, closing: true})
			a.NotifyLSPOpen(path, "go", []string{"old"})
			sent := a.lspDocs.target(path, "go").sent
			switch action {
			case "restart":
				a.lspDocs.beginRestart("go", false)
			case "reopen":
				setTestLSPDocument(a, path, "go", &lspDocument{root: filepath.Dir(path)})
			case "close":
				a.NotifyLSPClose(path, "go")
			}
			close(previous)
			select {
			case <-sent:
			case <-time.After(5 * time.Second):
				t.Fatal("obsolete open did not finish")
			}
			if a.LspManager.ReadyClient("go") != nil || len(fakeSyncMethods(t, logPath)) != 0 {
				t.Fatal("obsolete open started a client")
			}
		})
	}
}

func TestDiagnosticsFromAnotherRootAreRejected(t *testing.T) {
	a, path := missingGoServerApp(t)
	oldRoot := filepath.Join(t.TempDir(), "old")
	newRoot := filepath.Join(t.TempDir(), "new")

	cases := []struct {
		name   string
		root   string
		pinned string
		want   bool
	}{
		{"current root", newRoot, newRoot, true},
		{"old root", oldRoot, newRoot, false},
		{"no pin", oldRoot, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a.NotifyLSPClose(path, "go")
			if tc.pinned != "" {
				setTestLSPDocument(a, path, "go", &lspDocument{root: tc.pinned})
			}
			a.applyLSPDiagnostics(&DiagnosticsResult{Path: path, Server: "go", Root: tc.root, doc: a.lspDocs.target(path, "go").doc, Diagnostics: []lsp.Diagnostic{{Message: "test"}}})
			if got := len(a.EditorGroup.Editor.Diagnostics) > 0; got != tc.want {
				t.Errorf("diagnostics applied = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPulledDiagnosticsFromAnotherRootAreRejected(t *testing.T) {
	a, path := missingGoServerApp(t)
	setTestLSPDocument(a, path, "go", &lspDocument{version: 1, root: "/new"})
	key := a.lspDocs.target(path, "go").pullKey()
	diags := []lsp.Diagnostic{{Message: "stale"}}

	if a.setPulledDiagnostics("go", key, pulledDiagnostics{diags: diags, replace: true, root: "/old"}) {
		t.Fatal("applied a pull from a root the document left")
	}
	if !a.setPulledDiagnostics("go", key, pulledDiagnostics{diags: diags, replace: true, root: "/new"}) {
		t.Fatal("rejected a pull from the document's own root")
	}
}

// fakeRestartApp opens a.go on the fake server, which records every did* it
// receives, so a reopen can be observed.
func fakeRestartApp(t *testing.T) (*App, string, string) {
	t.Helper()
	t.Setenv(fakePullServerEnv, "intrafile")
	logPath := filepath.Join(t.TempDir(), "sync.jsonl")
	t.Setenv(fakePullSyncLogEnv, logPath)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := buildTestApp(t, config.DefaultSettings())
	sim := term.NewSimScreen()
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	a.Screen = term.NewTcellScreenFrom(sim)
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{exe}, Languages: map[string]string{".go": "go"}},
	}})
	t.Cleanup(func() {
		a.LspManager.Shutdown()
		sim.Fini()
	})
	path := filepath.Join(t.TempDir(), "a.go")
	if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	requireNoError(t, a.EditorGroup.OpenFile(path))
	return a, path, logPath
}

func waitDocumentSent(t *testing.T, a *App, path string) {
	t.Helper()
	sent := a.lspDocs.target(path, "go").sent
	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		t.Fatal("document send never finished")
	}
}

func fakeSyncMethods(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var methods []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var msg struct{ Method string }
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatal(err)
		}
		methods = append(methods, msg.Method)
	}
	return methods
}

// waitFakeSyncMethod waits for the fake server to log method: a notification
// has no reply, so a finished send does not mean the server has read it.
func waitFakeSyncMethod(t *testing.T, path, method string) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		methods := fakeSyncMethods(t, path)
		if slices.Contains(methods, method) {
			return methods
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake server never logged %s; got %v", method, methods)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestStopFromSupersededRestartDoesNotReopen(t *testing.T) {
	a, path, logPath := fakeRestartApp(t)
	a.NotifyLSPOpen(path, "go", []string{"package a", ""})
	waitDocumentSent(t, a, path)
	opened := waitFakeSyncMethod(t, logPath, "textDocument/didOpen")

	stale := a.lspDocs.epoch("go")
	a.lspDocs.beginRestart("go", false)
	a.lspDocs.finishRestart("go")
	setTestLSPDocument(a, path, "go", &lspDocument{epoch: stale + 1, version: 1, tail: make(chan struct{})})
	sent := a.lspDocs.target(path, "go").sent

	a.handleLSPServerStopped(&LSPServerStopped{Server: "go", WorkDir: filepath.Dir(path), Epoch: stale})
	after := a.lspDocs.target(path, "go").sent
	if after != sent {
		t.Fatal("a stop from a superseded restart reopened the document")
	}
	if got := fakeSyncMethods(t, logPath); len(got) != len(opened) {
		t.Fatalf("sync messages = %v, want only the original open %v", got, opened)
	}
}

func TestReopenSupersededWhileWaitingDoesNotSend(t *testing.T) {
	a, path, logPath := fakeRestartApp(t)
	root := a.lspWorkDirFor(path, "go")
	inFlight := make(chan struct{})
	setTestLSPDocument(a, path, "go", &lspDocument{version: 1, tail: inFlight})

	a.handleLSPServerStopped(&LSPServerStopped{Server: "go", WorkDir: root, Epoch: 0})
	reopened := a.lspDocs.target(path, "go").sent
	// A later restart begins while the reopen waits for an in-flight send.
	a.lspDocs.beginRestart("go", false)
	close(inFlight)
	select {
	case <-reopened:
	case <-time.After(5 * time.Second):
		t.Fatal("superseded reopen never released the document")
	}

	if client := a.LspManager.ReadyClient("go", root); client != nil {
		t.Fatal("an obsolete reopen started a client")
	}
	if got := fakeSyncMethods(t, logPath); len(got) != 0 {
		t.Fatalf("an obsolete reopen sent %v", got)
	}
}

func TestChangeFromBeforeRestartIsNotSent(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		t.Run(fmt.Sprintf("restarted=%v", restarted), func(t *testing.T) {
			a, path, logPath := fakeRestartApp(t)
			a.NotifyLSPOpen(path, "go", []string{"package a"})
			waitDocumentSent(t, a, path)
			d := a.lspDocs.target(path, "go")
			previous := make(chan struct{})
			a.lspDocs.mu.Lock()
			d.doc.tail = previous
			a.lspDocs.mu.Unlock()
			done := a.NotifyLSPChange(path, "go", []string{"package a", "var x"})
			if restarted {
				a.lspDocs.beginRestart("go", false)
				a.NotifyLSPChange(path, "go", []string{"package a", "var y"})
				a.NotifyLSPSave(path, "go", []string{"package a", "var y"})
			}
			close(previous)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("change never finished")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _, err := d.doc.client.Diagnostic(ctx, FileURI(path))
			requireNoError(t, err)
			methods := fakeSyncMethods(t, logPath)
			want := []string{"textDocument/didOpen"}
			if !restarted {
				want = append(want, "textDocument/didChange")
			}
			if !slices.Equal(methods, want) {
				t.Fatalf("notifications = %v, want %v", methods, want)
			}
		})
	}
}

func TestLSPChangesCoalesceOnlyBetweenSaves(t *testing.T) {
	a, path, logPath := fakeRestartApp(t)
	block := make(chan struct{})
	setTestLSPDocument(a, path, "go", &lspDocument{closing: true, tail: block})
	a.NotifyLSPOpen(path, "go", []string{"start"})
	first := a.NotifyLSPChange(path, "go", []string{"first"})
	second := a.NotifyLSPChange(path, "go", []string{"second"})
	a.NotifyLSPSave(path, "go", []string{"second"})
	third := a.NotifyLSPChange(path, "go", []string{"third"})
	close(block)
	if first != second || second == third {
		t.Fatal("expected one change batch on each side of the save")
	}
	waitDocumentSent(t, a, path)
	d := a.lspDocs.target(path, "go")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := d.doc.client.Diagnostic(ctx, FileURI(path))
	requireNoError(t, err)
	want := []string{"textDocument/didOpen", "textDocument/didChange", "textDocument/didSave", "textDocument/didChange"}
	if got := fakeSyncMethods(t, logPath); !slices.Equal(got, want) {
		t.Fatalf("sync messages = %v, want %v", got, want)
	}
	data, err := os.ReadFile(logPath)
	requireNoError(t, err)
	lines := strings.Split(string(data), "\n")
	checkChange := func(i, version int, text string) {
		t.Helper()
		var msg struct {
			Params lsp.DidChangeTextDocumentParams
		}
		requireNoError(t, json.Unmarshal([]byte(lines[i]), &msg))
		if p := msg.Params; p.TextDocument.Version != version || len(p.ContentChanges) != 1 || p.ContentChanges[0].Text != text {
			t.Fatalf("change at index %d = %+v, want %q at version %d", i, p, text, version)
		}
	}
	checkChange(1, 3, "second")
	checkChange(3, 4, "third")
}
