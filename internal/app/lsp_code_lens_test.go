package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestCodeLensDecorations(t *testing.T) {
	lines := []string{"func a() {}", "func b() {}"}
	lenses := []lsp.CodeLens{
		{Range: lsp.Range{Start: lsp.Position{Line: 0}}, Command: &lsp.Command{Title: " 1 reference ", Command: "refs"}},
		{Range: lsp.Range{Start: lsp.Position{Line: 1}}, Command: &lsp.Command{Title: "Run test", Command: "run"}},
		{Range: lsp.Range{Start: lsp.Position{Line: 1}}, Data: []byte(`{"x":1}`)},
		{Range: lsp.Range{Start: lsp.Position{Line: 9}}, Command: &lsp.Command{Title: "past end", Command: "x"}},
		{Range: lsp.Range{Start: lsp.Position{Line: 0}}, Command: &lsp.Command{Title: "bad\nline", Command: "x"}},
	}
	decos, drawn := codeLensDecorations(lenses, lines)
	if len(decos) != 2 || len(drawn) != 2 {
		t.Fatalf("decos = %d, drawn = %d, want 2", len(decos), len(drawn))
	}
	if d := decos[0]; d.StartLine != 0 || !d.NoteAbove || !d.NoteNoFill || !d.NoteInline || d.Note != "1 reference" || d.NoteAction != "0" || d.Style != term.StyleNote {
		t.Errorf("first decoration = %+v", d)
	}
	if d := decos[1]; d.StartLine != 1 || !d.NoteAbove || d.Note != "Run test" || d.NoteAction != "1" {
		t.Errorf("second decoration = %+v", d)
	}
	if drawn[0].Command == nil || drawn[0].Command.Command != "refs" || drawn[1].Command == nil || drawn[1].Command.Command != "run" {
		t.Errorf("drawn lenses = %+v", drawn)
	}
}

func TestCodeLensSchedulesResolvesAndRuns(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "code-lens.log")
	t.Setenv(fakeCodeLensLogEnv, logPath)
	t.Setenv(fakePullCapabilitiesEnv, `{"codeLensProvider":{"resolveProvider":true}}`)
	a, paths := fakePullServersApp(t, false, "a.go")
	a.codeLenses.Schedule(true)
	if entries := readCodeLensLog(t, logPath); strings.Contains(entries, "codeLens ") {
		t.Fatalf("log = %q, code lens request sent while the feature was disabled", entries)
	}
	enableCodeLens(a)

	a.codeLenses.Schedule(true)

	overlay := a.EditorGroup.Editor.DiffOverlay
	if overlay == nil || len(overlay.NoteTexts[0]) != 2 {
		t.Fatalf("notes above line 0 = %+v, want 2 code lens notes", overlay)
	}
	for _, note := range overlay.NoteTexts[0] {
		if !note.Above || note.Action == "" {
			t.Errorf("code lens note = %+v, want an above clickable note", note)
		}
	}
	entries := readCodeLensLog(t, logPath)
	if !strings.Contains(entries, "resolve") {
		t.Errorf("log = %q, want the unresolved lens resolved", entries)
	}

	a.runCodeLensAction(paths[0], "0")
	waitForCodeLensLog(t, logPath, "execute test.run")
	a.runCodeLensAction(paths[0], "1")
	waitForCodeLensLog(t, logPath, "execute test.resolved")
}

func TestCodeLensRoslynPeekReferences(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "code-lens.log")
	t.Setenv(fakeCodeLensLogEnv, logPath)
	t.Setenv(fakeCodeLensPeekEnv, "1")
	t.Setenv(fakePullCapabilitiesEnv, `{"codeLensProvider":true}`)
	a, paths := fakePullServersApp(t, false, "a.cs")
	enableCodeLens(a)
	sim := term.NewSimScreen()
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)

	a.codeLenses.Schedule(true)
	a.runCodeLensAction(paths[0], "1")
	waitForCodeLensLog(t, logPath, "references a.cs")

	var result *CodeLensCommandResult
	deadline := time.After(5 * time.Second)
	for result == nil {
		select {
		case ev := <-sim.EventQ():
			if interrupt, ok := ev.(*tcell.EventInterrupt); ok {
				result, _ = interrupt.Data().(*CodeLensCommandResult)
			}
		case <-deadline:
			t.Fatal("peek references did not post a result")
		}
	}
	if result.Err != nil || !result.ShowReferences || len(result.References) != 1 {
		t.Fatalf("result = %+v, want one reference", result)
	}
	if entries := readCodeLensLog(t, logPath); strings.Contains(entries, "execute roslyn.client.peekReferences") {
		t.Fatalf("log = %q, peekReferences was sent to the server", entries)
	}
	a.handleCodeLensCommandResult(result)
	if len(a.References.Items) != 1 || a.References.Items[0].Line != 0 {
		t.Fatalf("references = %+v, want the returned reference", a.References.Items)
	}
}

func TestCodeLensShowReferencesCommand(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "code-lens.log")
	t.Setenv(fakeCodeLensLogEnv, logPath)
	t.Setenv(fakeCodeLensShowRefsEnv, "1")
	t.Setenv(fakePullCapabilitiesEnv, `{"codeLensProvider":true}`)
	a, paths := fakePullServersApp(t, false, "a.php")
	enableCodeLens(a)
	sim := term.NewSimScreen()
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)

	a.codeLenses.Schedule(true)

	wait := func() *CodeLensCommandResult {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case ev := <-sim.EventQ():
				if interrupt, ok := ev.(*tcell.EventInterrupt); ok {
					if result, ok := interrupt.Data().(*CodeLensCommandResult); ok {
						return result
					}
				}
			case <-deadline:
				t.Fatal("show references lens did not post a result")
			}
		}
	}

	a.runCodeLensAction(paths[0], "1")
	jump := wait()
	if jump.Err != nil || !jump.Jump || jump.ShowReferences || len(jump.References) != 1 {
		t.Fatalf("single-location result = %+v, want a jump to one location", jump)
	}
	a.handleCodeLensCommandResult(jump)
	if a.EditorGroup.ActiveFilePath() != paths[0] {
		t.Fatalf("active path = %q, want %q", a.EditorGroup.ActiveFilePath(), paths[0])
	}

	a.runCodeLensAction(paths[0], "2")
	list := wait()
	if list.Err != nil || list.Jump || !list.ShowReferences || len(list.References) != 2 {
		t.Fatalf("multi-location result = %+v, want a references list", list)
	}
	a.handleCodeLensCommandResult(list)
	if len(a.References.Items) != 2 {
		t.Fatalf("references = %+v, want 2 items", a.References.Items)
	}
	if entries := readCodeLensLog(t, logPath); strings.Contains(entries, "execute editor.action.showReferences") {
		t.Fatalf("log = %q, showReferences was sent to the server", entries)
	}
}

func TestCodeLensCommandResultGeneration(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	enableCodeLens(a)
	a.LspManager = lsp.NewManager(&config.LSPSettings{})
	t.Cleanup(a.LspManager.Shutdown)
	path := filepath.Join(t.TempDir(), "a.go")
	if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	requireNoError(t, a.EditorGroup.OpenFile(path))

	locations := []lsp.Location{{URI: FileURI(path), Range: lsp.Range{Start: lsp.Position{Line: 0}}}}
	other := filepath.Join(t.TempDir(), "b.go")
	root := filepath.Dir(path)
	setTestLSPDocument(a, path, "go", &lspDocument{root: root, version: 1})
	key := codeLensKey{path: path, version: 1, root: root}
	a.codeLenses.generation = 2
	a.codeLenses.byFile[path] = codeLensCache{key: key, server: "go", generation: 1}
	a.codeLenses.byFile[other] = codeLensCache{generation: 2}

	a.handleCodeLensCommandResult(&CodeLensCommandResult{
		Path: path, Generation: 2, Session: a.codeLenses.session,
		References: locations, ShowReferences: true,
	})
	if len(a.References.Items) != 0 {
		t.Fatalf("references = %+v, want none after a stale lens generation", a.References.Items)
	}
	if a.Status.Notification != i18n.Text("status.codeLensStale") {
		t.Fatalf("notification = %q, want the stale code lens message", a.Status.Notification)
	}

	a.Status.Notification = ""
	a.handleCodeLensCommandResult(&CodeLensCommandResult{
		Path: path, Generation: 2, Session: a.codeLenses.session, Err: errors.New("stale command failed"),
	})
	if len(a.References.Items) != 0 {
		t.Fatalf("references = %+v, want none after a stale command error", a.References.Items)
	}
	if a.Status.Notification != "stale command failed" {
		t.Fatalf("notification = %q, want the stale command error", a.Status.Notification)
	}

	a.Status.Notification = ""
	setTestLSPDocument(a, path, "go", &lspDocument{root: root, version: 2})
	a.handleCodeLensCommandResult(&CodeLensCommandResult{
		Path: path, Generation: 1, Session: a.codeLenses.session,
		References: locations, ShowReferences: true,
	})
	if len(a.References.Items) != 0 {
		t.Fatalf("references = %+v, want none after the document changed", a.References.Items)
	}
	if a.Status.Notification != i18n.Text("status.codeLensStale") {
		t.Fatalf("notification = %q, want the stale code lens message after the document changed", a.Status.Notification)
	}

	a.Status.Notification = ""
	a.handleCodeLensCommandResult(&CodeLensCommandResult{
		Path: path, Generation: 2, Session: a.codeLenses.session,
	})
	if a.Status.Notification != "" {
		t.Fatalf("notification = %q, want none for a successful command without reference results", a.Status.Notification)
	}

	setTestLSPDocument(a, path, "go", &lspDocument{root: root, version: 1})
	a.handleCodeLensCommandResult(&CodeLensCommandResult{
		Path: path, Generation: 1, Session: a.codeLenses.session,
		References: locations, ShowReferences: true,
	})
	if len(a.References.Items) != 1 {
		t.Fatalf("references = %+v, want 1 after the current lens generation", a.References.Items)
	}

	delete(a.codeLenses.byFile, path)
	a.Status.Notification = ""
	a.handleCodeLensCommandResult(&CodeLensCommandResult{
		Path: path, Generation: 1, Session: a.codeLenses.session, Err: errors.New("closed file"),
	})
	if a.Status.Notification != "" {
		t.Fatalf("notification = %q, want none for a missing cache entry", a.Status.Notification)
	}
}

func TestCodeLensCommandResultRejectsPriorSession(t *testing.T) {
	for _, endSession := range []struct {
		name string
		call func(*codeLensOwner)
	}{
		{name: "shutdown", call: (*codeLensOwner).Shutdown},
		{name: "clear all", call: (*codeLensOwner).ClearAll},
	} {
		t.Run(endSession.name, func(t *testing.T) {
			a := buildTestApp(t, config.DefaultSettings())
			enableCodeLens(a)
			a.LspManager = lsp.NewManager(&config.LSPSettings{})
			t.Cleanup(a.LspManager.Shutdown)
			path := filepath.Join(t.TempDir(), "a.go")
			if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			requireNoError(t, a.EditorGroup.OpenFile(path))

			locations := []lsp.Location{{URI: FileURI(path), Range: lsp.Range{Start: lsp.Position{Line: 0}}}}
			session := a.codeLenses.session
			endSession.call(a.codeLenses)
			if a.codeLenses.session == session {
				t.Fatal("session did not advance")
			}
			a.codeLenses.byFile[path] = codeLensCache{generation: 7}

			a.handleCodeLensCommandResult(&CodeLensCommandResult{
				Path: path, Generation: 7, Session: session,
				References: locations, ShowReferences: true,
			})
			if len(a.References.Items) != 0 {
				t.Fatalf("references = %+v, want none from a prior session", a.References.Items)
			}
			if a.Status.Notification != "" {
				t.Fatalf("notification = %q, want none from a prior session references result", a.Status.Notification)
			}

			a.handleCodeLensCommandResult(&CodeLensCommandResult{
				Path: path, Generation: 7, Session: session, Err: errors.New("prior session"),
			})
			if len(a.References.Items) != 0 {
				t.Fatalf("references = %+v, want none from a prior session error", a.References.Items)
			}
			if a.Status.Notification != "" {
				t.Fatalf("notification = %q, want none from a prior session error", a.Status.Notification)
			}
		})
	}
}

func TestCodeLensDropsEmptyCommand(t *testing.T) {
	decos, drawn := codeLensDecorations([]lsp.CodeLens{
		{Range: lsp.Range{Start: lsp.Position{Line: 0}}, Command: &lsp.Command{Title: "- references"}},
		{Range: lsp.Range{Start: lsp.Position{Line: 0}}, Command: &lsp.Command{Title: "Run test", Command: "run"}},
	}, []string{"func a() {}"})
	if len(decos) != 1 || len(drawn) != 1 {
		t.Fatalf("decos = %d, drawn = %d, want only the lens with a command", len(decos), len(drawn))
	}
}

func TestCodeLensRefreshAsksEveryOpenDocument(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "code-lens.log")
	t.Setenv(fakeCodeLensLogEnv, logPath)
	t.Setenv(fakePullCapabilitiesEnv, `{"codeLensProvider":true}`)
	a, _ := fakePullServersApp(t, false, "b.go", "a.go", "c.py")
	enableCodeLens(a)

	a.codeLenses.Refresh("go")

	entries := readCodeLensLog(t, logPath)
	for _, name := range []string{"a.go", "b.go"} {
		if got := strings.Count(entries, "codeLens "+name); got != 1 {
			t.Errorf("%s code lens requests = %d, want 1", name, got)
		}
	}
	if strings.Contains(entries, "c.py") {
		t.Errorf("c.py was requested: %q", entries)
	}
}

func TestCodeLensClickIgnoresStaleDocument(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "code-lens.log")
	t.Setenv(fakeCodeLensLogEnv, logPath)
	t.Setenv(fakePullCapabilitiesEnv, `{"codeLensProvider":{"resolveProvider":true}}`)
	a, paths := fakePullServersApp(t, false, "a.go")
	enableCodeLens(a)
	a.codeLenses.Schedule(true)

	// Editing invalidates the cache the click would use until a new reply
	// arrives.
	a.EditorGroup.Editor.Buf.InsertLine(0, "x")
	a.NotifyLSPChange(paths[0], "go", a.EditorGroup.Editor.Buf.Lines)
	a.runCodeLensAction(paths[0], "0")
	a.codeLenses.actions.Wait()
	if entries := readCodeLensLog(t, logPath); strings.Contains(entries, "execute test.run") {
		t.Fatalf("log = %q, stale lens executed", entries)
	}
}

func enableCodeLens(a *App) {
	a.Settings.LSP.CodeLens = boolPtr(true)
}

func readCodeLensLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func waitForCodeLensLog(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(readCodeLensLog(t, path), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("log = %q, timed out waiting for %q", readCodeLensLog(t, path), want)
}
