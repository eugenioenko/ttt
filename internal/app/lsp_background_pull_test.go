package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
)

const (
	fakePullServerEnv       = "TTT_APP_FAKE_PULL_SERVER"
	fakePullSyncLogEnv      = "TTT_APP_FAKE_PULL_SYNC_LOG"
	fakePullCapabilitiesEnv = "TTT_APP_FAKE_PULL_CAPABILITIES"
	// fakePullRetriggerEnv names a file whose first pull the fake server
	// cancels with retriggerRequest.
	fakePullRetriggerEnv = "TTT_APP_FAKE_PULL_RETRIGGER"
	// fakeInlayLogEnv names a file the fake server appends each inlay hint
	// request's file name to.
	fakeInlayLogEnv = "TTT_APP_FAKE_INLAY_LOG"
	// fakeSemanticLogEnv names a file the fake server appends each semantic
	// tokens request's file name to.
	fakeSemanticLogEnv = "TTT_APP_FAKE_SEMANTIC_LOG"
	// fakeCodeLensLogEnv names a file the fake server appends code lens
	// requests and executed commands to.
	fakeCodeLensLogEnv = "TTT_APP_FAKE_CODE_LENS_LOG"
	// fakeCodeLensTextEnv makes code lens titles reflect synchronized document text.
	fakeCodeLensTextEnv = "TTT_APP_FAKE_CODE_LENS_TEXT"
	// fakeCodeLensPeekEnv adds a roslyn.client.peekReferences lens when set.
	fakeCodeLensPeekEnv = "TTT_APP_FAKE_CODE_LENS_PEEK"
	// fakeCodeLensShowRefsEnv adds editor.action.showReferences lenses when set.
	fakeCodeLensShowRefsEnv = "TTT_APP_FAKE_CODE_LENS_SHOW_REFS"
)

// runFakePullServer answers each pull with one diagnostic naming the file and
// how many times it has been pulled, e.g. "b.go#2".
func runFakePullServer(interFile bool) error {
	codec := jsonrpc.NewCodec(os.Stdin, os.Stdout)
	pulls := map[string]int{}
	semanticPulls := map[string]int{}
	documents := map[string]string{}
	retrigger := os.Getenv(fakePullRetriggerEnv)
	reply := func(id json.RawMessage, result any) error {
		return codec.Send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	for {
		msg, err := codec.Receive()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if path := os.Getenv(fakePullSyncLogEnv); path != "" && strings.HasPrefix(msg.Method, "textDocument/did") {
			f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				fmt.Fprintf(os.Stderr, "fake pull sync log: open %s: %v\n", path, err)
				return err
			}
			err = json.NewEncoder(f).Encode(msg)
			if closeErr := f.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "fake pull sync log: write %s: %v\n", path, err)
				return err
			}
		}
		switch msg.Method {
		case "textDocument/didOpen":
			var params struct {
				TextDocument struct {
					URI  string
					Text string
				}
			}
			if err := json.Unmarshal(msg.Params, &params); err != nil {
				return err
			}
			documents[params.TextDocument.URI] = params.TextDocument.Text
		case "textDocument/didChange":
			var params struct {
				TextDocument   lsp.TextDocumentIdentifier
				ContentChanges []lsp.TextDocumentContentChangeEvent
			}
			if err := json.Unmarshal(msg.Params, &params); err != nil {
				return err
			}
			if len(params.ContentChanges) > 0 {
				documents[params.TextDocument.URI] = params.ContentChanges[len(params.ContentChanges)-1].Text
			}
		case "initialize":
			caps := map[string]any{
				"diagnosticProvider": map[string]any{"interFileDependencies": interFile},
				"inlayHintProvider":  true,
				"semanticTokensProvider": map[string]any{
					"legend": map[string]any{"tokenTypes": []string{"keyword", "namespace", "variable"}},
					"full":   true,
				},
			}
			if extra := os.Getenv(fakePullCapabilitiesEnv); extra != "" {
				if err := json.Unmarshal([]byte(extra), &caps); err != nil {
					return err
				}
			}
			if err := reply(msg.ID, map[string]any{"capabilities": caps}); err != nil {
				return err
			}
		case "textDocument/diagnostic":
			var params lsp.DocumentDiagnosticParams
			if err := json.Unmarshal(msg.Params, &params); err != nil {
				return err
			}
			name := filepath.Base(params.TextDocument.URI)
			pulls[name]++
			if name == retrigger && pulls[name] == 1 {
				if err := codec.Send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{
					"code": -32802, "message": "loading", "data": map[string]any{"retriggerRequest": true},
				}}); err != nil {
					return err
				}
				continue
			}
			if err := reply(msg.ID, map[string]any{"kind": "full", "items": []map[string]any{{
				"range":   map[string]any{"start": map[string]int{}, "end": map[string]int{}},
				"message": fmt.Sprintf("%s#%d", name, pulls[name]),
			}}}); err != nil {
				return err
			}
		case "textDocument/inlayHint":
			var params lsp.InlayHintParams
			if err := json.Unmarshal(msg.Params, &params); err != nil {
				return err
			}
			if path := os.Getenv(fakeInlayLogEnv); path != "" {
				f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					fmt.Fprintf(os.Stderr, "fake inlay log: open %s: %v\n", path, err)
					return err
				}
				_, err = fmt.Fprintln(f, filepath.Base(params.TextDocument.URI))
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					fmt.Fprintf(os.Stderr, "fake inlay log: write %s: %v\n", path, err)
					return err
				}
			}
			if err := reply(msg.ID, []map[string]any{{
				"position": map[string]int{"line": 0, "character": 5},
				"label":    "hint",
			}}); err != nil {
				return err
			}
		case "textDocument/codeLens":
			var params lsp.CodeLensParams
			if err := json.Unmarshal(msg.Params, &params); err != nil {
				return err
			}
			if path := os.Getenv(fakeCodeLensLogEnv); path != "" {
				f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(f, "codeLens "+filepath.Base(params.TextDocument.URI))
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					return err
				}
			}
			range0 := map[string]any{"start": map[string]int{"line": 0, "character": 0}, "end": map[string]int{"line": 0, "character": 0}}
			title := "Run test"
			if os.Getenv(fakeCodeLensTextEnv) != "" {
				title = strings.TrimSpace(documents[params.TextDocument.URI])
			}
			lenses := []map[string]any{
				{"range": range0, "command": map[string]any{"title": title, "command": "test.run"}},
				{"range": range0, "data": map[string]any{"kind": "resolve"}},
			}
			if os.Getenv(fakeCodeLensPeekEnv) != "" {
				lenses = append(lenses, map[string]any{
					"range": range0,
					"command": map[string]any{
						"title":     "1 reference",
						"command":   lsp.RoslynCommandPeekReferences,
						"arguments": []any{params.TextDocument.URI, map[string]int{"line": 0, "character": 2}},
					},
				})
			}
			if os.Getenv(fakeCodeLensShowRefsEnv) != "" {
				loc := map[string]any{"uri": params.TextDocument.URI, "range": range0}
				lenses = append(lenses,
					map[string]any{
						"range": range0,
						"command": map[string]any{
							"title":     "Go to declaration",
							"command":   lsp.ShowReferencesCommand,
							"arguments": []any{params.TextDocument.URI, map[string]int{"line": 0, "character": 0}, []any{loc}},
						},
					},
					map[string]any{
						"range": range0,
						"command": map[string]any{
							"title":     "2 references",
							"command":   lsp.ShowReferencesCommand,
							"arguments": []any{params.TextDocument.URI, map[string]int{"line": 0, "character": 0}, []any{loc, loc}},
						},
					},
				)
			}
			if err := reply(msg.ID, lenses); err != nil {
				return err
			}
		case "textDocument/references":
			var params lsp.ReferenceParams
			if err := json.Unmarshal(msg.Params, &params); err != nil {
				return err
			}
			if path := os.Getenv(fakeCodeLensLogEnv); path != "" {
				f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(f, "references "+filepath.Base(params.TextDocument.URI))
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					return err
				}
			}
			range0 := map[string]any{"start": map[string]int{"line": 0, "character": 2}, "end": map[string]int{"line": 0, "character": 5}}
			if err := reply(msg.ID, []map[string]any{{"uri": params.TextDocument.URI, "range": range0}}); err != nil {
				return err
			}
		case "codeLens/resolve":
			var lens lsp.CodeLens
			if err := json.Unmarshal(msg.Params, &lens); err != nil {
				return err
			}
			if path := os.Getenv(fakeCodeLensLogEnv); path != "" {
				f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(f, "resolve")
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					return err
				}
			}
			lens.Command = &lsp.Command{Title: "Resolved lens", Command: "test.resolved"}
			if err := reply(msg.ID, lens); err != nil {
				return err
			}
		case "workspace/executeCommand":
			var params lsp.ExecuteCommandParams
			if err := json.Unmarshal(msg.Params, &params); err != nil {
				return err
			}
			if path := os.Getenv(fakeCodeLensLogEnv); path != "" {
				f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(f, "execute "+params.Command)
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					return err
				}
			}
			if err := reply(msg.ID, nil); err != nil {
				return err
			}
		case "textDocument/semanticTokens/full":
			var params lsp.SemanticTokensParams
			if err := json.Unmarshal(msg.Params, &params); err != nil {
				return err
			}
			if path := os.Getenv(fakeSemanticLogEnv); path != "" {
				f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(f, filepath.Base(params.TextDocument.URI))
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
				if err != nil {
					return err
				}
			}
			// Alternate namespace and variable so a retained overlay cannot
			// satisfy an assertion about a replacement reply.
			uri := params.TextDocument.URI
			kind := 1 + semanticPulls[uri]%2
			semanticPulls[uri]++
			if err := reply(msg.ID, map[string]any{"data": []int{0, 0, 7, 0, 0, 0, 8, 1, kind, 0}}); err != nil {
				return err
			}
		case "shutdown":
			if err := reply(msg.ID, nil); err != nil {
				return err
			}
		case "exit":
			return nil
		}
	}
}

// fakePullServersApp opens files on fake pull servers named after their
// extensions, in order, so the last file is active.
func fakePullServersApp(t *testing.T, interFile bool, names ...string) (*App, []string) {
	t.Helper()
	return fakePullServersAppWithSettings(t, config.DefaultSettings(), interFile, names...)
}

func fakePullServersAppWithSettings(t *testing.T, settings config.Settings, interFile bool, names ...string) (*App, []string) {
	t.Helper()
	mode := "intrafile"
	if interFile {
		mode = "interfile"
	}
	t.Setenv(fakePullServerEnv, mode)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := buildTestApp(t, settings)
	servers := map[string]config.LSPServerConfig{}
	for _, n := range names {
		ext := filepath.Ext(n)
		server := settings.LSP.Servers[ext[1:]]
		server.Command, server.Languages = []string{exe}, map[string]string{ext: ext[1:]}
		servers[ext[1:]] = server
	}
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: servers, ShareServers: settings.LSP.ShareServers})
	t.Cleanup(a.LspManager.Shutdown)
	dir := t.TempDir()
	var paths []string
	for _, n := range names {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// The second open keeps the tab instead of leaving it as a preview.
		requireNoError(t, a.EditorGroup.OpenFile(p))
		requireNoError(t, a.EditorGroup.OpenFile(p))
		a.NotifyLSPOpen(p, "", []string{"package a", ""})
		paths = append(paths, p)
	}
	return a, paths
}

// pullServerApp opens a.go and b.go on a fake pull server, with a.go active.
func pullServerApp(t *testing.T, interFile bool) (a *App, active, background string) {
	t.Helper()
	a, paths := fakePullServersApp(t, interFile, "b.go", "a.go")
	return a, paths[1], paths[0]
}

// queueTaskDelivery makes task results wait for drain, as they wait for the
// event loop in the editor.
func queueTaskDelivery(t *testing.T, a *App) (drain func()) {
	t.Helper()
	queue := make(chan func(), 64)
	a.tasks.post = func(run func()) error {
		queue <- run
		return nil
	}
	for _, task := range a.tasks.tasks {
		task.SetPost(a.tasks.post)
	}
	pending := func() bool {
		for _, task := range a.tasks.tasks {
			if p, ok := task.(interface{ Pending() bool }); ok && p.Pending() {
				return true
			}
		}
		return false
	}
	return func() {
		deadline := time.After(10 * time.Second)
		for {
			select {
			case run := <-queue:
				run()
			case <-deadline:
				t.Fatal("tasks still pending after 10s")
			case <-time.After(10 * time.Millisecond):
				if !pending() {
					return
				}
			}
		}
	}
}

func pulledMessage(a *App, path string) string {
	diags := a.EditorGroup.DiagnosticsByPath()[path]
	if len(diags) != 1 {
		return fmt.Sprintf("%d diagnostics", len(diags))
	}
	return diags[0].Message
}

func TestActivePullAlsoPullsOtherOpenDocuments(t *testing.T) {
	for _, tt := range []struct {
		name      string
		interFile bool
		// After a second edit to the active document.
		wantBackground string
	}{
		{name: "inter-file server re-pulls every document", interFile: true, wantBackground: "b.go#2"},
		{name: "other servers skip unchanged documents", interFile: false, wantBackground: "b.go#1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, active, background := pullServerApp(t, tt.interFile)

			a.ScheduleDiagnosticPull(true)
			if got := pulledMessage(a, background); got != "b.go#1" {
				t.Fatalf("background document after the first pull = %q, want b.go#1", got)
			}

			a.NotifyLSPChange(active, "go", []string{"package a", ""})
			a.ScheduleDiagnosticPull(true)
			if got := pulledMessage(a, active); got != "a.go#2" {
				t.Fatalf("active document = %q, want a.go#2", got)
			}
			if got := pulledMessage(a, background); got != tt.wantBackground {
				t.Errorf("background document = %q, want %q", got, tt.wantBackground)
			}
		})
	}
}

func TestDiagnosticRefreshPullsEveryOpenDocument(t *testing.T) {
	a, active, background := pullServerApp(t, false)
	a.ScheduleDiagnosticPull(true)

	a.pulls.refresh("go")

	if got := pulledMessage(a, active); got != "a.go#2" {
		t.Errorf("active document = %q, want a.go#2", got)
	}
	if got := pulledMessage(a, background); got != "b.go#2" {
		t.Errorf("background document = %q, want b.go#2", got)
	}
}

func TestReopenedDocumentIsPulledAgain(t *testing.T) {
	a, _, background := pullServerApp(t, false)
	a.ScheduleDiagnosticPull(true)

	a.NotifyLSPClose(background, "go")
	a.NotifyLSPOpen(background, "go", []string{"package a", ""})
	a.pulls.pullOpenDocuments("go", "", false)

	if got := pulledMessage(a, background); got != "b.go#2" {
		t.Errorf("reopened document = %q, want b.go#2", got)
	}
}

func TestRefreshSurvivesActivePullApplyingDuringIt(t *testing.T) {
	a, active, background := pullServerApp(t, false)
	a.ScheduleDiagnosticPull(true)
	drain := queueTaskDelivery(t, a)

	a.pulls.refresh("go")
	d := a.lspDocs.target(active, "go")
	key := d.pullKey()
	a.pulls.apply("go", key, pulledDiagnostics{replace: true, root: d.root}, nil)
	drain()

	if got := pulledMessage(a, background); got == "b.go#1" || !strings.HasPrefix(got, "b.go#") {
		t.Errorf("background document = %q, want it pulled again after b.go#1", got)
	}
}

func TestEditOnAnotherServerKeepsBackgroundPull(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "b.go", "a.go", "c.py")
	drain := queueTaskDelivery(t, a)

	a.pulls.refresh("go")
	a.pulls.cancelBackground(paths[2], "")
	drain()

	if got := pulledMessage(a, paths[0]); got != "b.go#1" {
		t.Errorf("b.go = %q, want b.go#1", got)
	}
}

func TestBackgroundPullsForTwoServersBothApply(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go", "b.go", "c.py", "d.py")
	drain := queueTaskDelivery(t, a)

	a.pulls.pullOpenDocuments("go", paths[0], true)
	a.pulls.pullOpenDocuments("py", paths[2], true)
	drain()

	if got := pulledMessage(a, paths[1]); got != "b.go#1" {
		t.Errorf("b.go = %q, want b.go#1", got)
	}
	if got := pulledMessage(a, paths[3]); got != "d.py#1" {
		t.Errorf("d.py = %q, want d.py#1", got)
	}
}

func TestBackgroundPullRetriesWhenServerAsks(t *testing.T) {
	t.Setenv(fakePullRetriggerEnv, "b.go")
	a, _, background := pullServerApp(t, false)

	a.ScheduleDiagnosticPull(true)

	if got := pulledMessage(a, background); got != "b.go#2" {
		t.Errorf("background document = %q, want b.go#2", got)
	}
}

func TestBackgroundPullDoesNotStartARestartingServer(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		t.Run(fmt.Sprintf("restarted=%v", restarted), func(t *testing.T) {
			a, active, background := pullServerApp(t, false)
			// Each open starts the server itself if it is not running.
			<-a.lspDocs.target(active, "go").sent
			<-a.lspDocs.target(background, "go").sent
			drain := queueTaskDelivery(t, a)
			var starts atomic.Int32
			a.LspManager.OnLog = func(_, _, message string) {
				if strings.HasPrefix(message, "starting ") {
					starts.Add(1)
				}
			}

			a.pulls.pullOpenDocuments("go", active, false)
			// RestartLSPServer's order.
			if restarted {
				a.lspDocs.beginRestart("go", false)
			}
			a.LspManager.Stop("go")
			drain()

			if started := starts.Load() > 0; started != !restarted {
				t.Errorf("server started = %v, want %v", started, !restarted)
			}
		})
	}
}

func TestDocumentReopenedOnAnotherRootIsPulledAgain(t *testing.T) {
	settings := config.DefaultSettings()
	settings.LSP.ShareServers = boolPtr(false)
	a, paths := fakePullServersAppWithSettings(t, settings, false, "b.go", "a.go")
	active := paths[1]
	a.ScheduleDiagnosticPull(true)
	if got := pulledMessage(a, active); got != "a.go#1" {
		t.Fatalf("first pull = %q, want a.go#1", got)
	}

	a.NotifyLSPClose(active, "")
	a.EditorGroup.SetDiagnosticsSource(lspPullDiagnosticsSource("go"), active, nil)
	a.Workspace = workspace.New([]string{t.TempDir()})
	a.NotifyLSPOpen(active, "", []string{"package a", ""})
	a.ScheduleDiagnosticPull(true)

	if got := pulledMessage(a, active); got != "a.go#1" {
		t.Errorf("reopened document = %q, want it pulled from its new root", got)
	}
}
