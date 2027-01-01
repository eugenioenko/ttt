package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func TestSaveAsSynchronizesOpenDestinationBeforeSaving(t *testing.T) {
	for _, peer := range []bool{false, true} {
		name := "local destination"
		if peer {
			name = "peer destination"
		}
		t.Run(name, func(t *testing.T) {
			logPath := filepath.Join(t.TempDir(), "notifications.jsonl")
			t.Setenv(fakePullSyncLogEnv, logPath)
			a, paths := fakePullServersApp(t, false, "target.go", "source.go")
			t.Cleanup(func() { a.CloseTasks(); a.LspManager.Shutdown() })
			if peer {
				a.SplitEditor()
				if err := a.EditorGroup.OpenFile(paths[1]); err != nil {
					t.Fatal(err)
				}
			}
			a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 0, Rune: 'X'})
			wantText := strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n")
			document := paths[0]
			savePath := document
			if !peer {
				link := filepath.Join(t.TempDir(), "linked")
				if err := os.Symlink(filepath.Dir(document), link); err != nil {
					t.Skipf("directory symlinks unavailable: %v", err)
				}
				savePath = filepath.Join(link, filepath.Base(document))
			}
			if err := os.Remove(document); err != nil {
				t.Fatal(err)
			}
			a.saveFileAs(savePath, nil)
			sent := a.lspDocs.target(document, "go").sent
			select {
			case <-sent:
			case <-time.After(5 * time.Second):
				t.Fatal("save notification was not sent")
			}
			client, err := a.LspManager.ClientForLanguage("go", a.lspWorkDir(document))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, _, err := client.Diagnostic(ctx, FileURI(document)); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			var methods []string
			for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				var message struct {
					Method string
					Params struct {
						TextDocument   lsp.TextDocumentIdentifier
						ContentChanges []lsp.TextDocumentContentChangeEvent
					}
				}
				if err := json.Unmarshal([]byte(line), &message); err != nil {
					t.Fatal(err)
				}
				params := message.Params
				if params.TextDocument.URI != FileURI(document) || message.Method == "textDocument/didOpen" {
					continue
				}
				methods = append(methods, message.Method)
				if message.Method == "textDocument/didChange" && (len(params.ContentChanges) != 1 || params.ContentChanges[0].Text != wantText) {
					t.Fatalf("change did not contain the replacement text: %+v", params.ContentChanges)
				}
			}
			want := []string{"textDocument/didChange", "textDocument/didSave"}
			if !slices.Equal(methods, want) {
				t.Fatalf("destination notifications = %v, want %v", methods, want)
			}
		})
	}

}

func TestSaveAsClosesTheOriginalDocument(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "notifications.jsonl")
	t.Setenv(fakePullSyncLogEnv, logPath)
	a, paths := fakePullServersApp(t, false, "source.go")
	t.Cleanup(func() { a.CloseTasks(); a.LspManager.Shutdown() })
	original := paths[0]
	saved := filepath.Join(filepath.Dir(original), "saved.go")
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 0, Rune: 'X'})
	<-a.NotifyLSPChange(original, "go", a.EditorGroup.ActiveBuffer().Lines)

	closed := a.lspDocs.target(original, "go").doc
	a.saveFileAs(saved, nil)
	if a.lspDocs.target(original, "go").doc != nil {
		t.Fatal("the original document is still open")
	}
	if a.lspDocs.target(saved, "go").doc == nil {
		t.Fatal("the saved document was not opened")
	}
	select {
	case <-closed.tail:
	case <-time.After(5 * time.Second):
		t.Fatal("close notification was not sent")
	}
	<-a.lspDocs.target(saved, "go").sent
	client, err := a.LspManager.ClientForLanguage("go", closed.root)
	requireNoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err = client.Diagnostic(ctx, FileURI(saved))
	requireNoError(t, err)
	data, err := os.ReadFile(logPath)
	requireNoError(t, err)
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var message struct {
			Method string
			Params struct{ TextDocument lsp.TextDocumentIdentifier }
		}
		requireNoError(t, json.Unmarshal([]byte(line), &message))
		if message.Params.TextDocument.URI == FileURI(original) {
			got = append(got, strings.TrimPrefix(message.Method, "textDocument/"))
		}
	}
	if want := []string{"didOpen", "didChange", "didClose"}; !slices.Equal(got, want) {
		t.Fatalf("original document notifications = %v, want %v", got, want)
	}
}

func TestSaveAsToNonLSPPathClearsCodeLensNotes(t *testing.T) {
	t.Setenv(fakePullCapabilitiesEnv, `{"codeLensProvider":true}`)
	a, paths := fakePullServersApp(t, false, "source.go")
	t.Cleanup(func() { a.CloseTasks(); a.LspManager.Shutdown() })
	enableCodeLens(a)
	a.codeLenses.Schedule(true)
	if overlay := a.EditorGroup.Editor.DiffOverlay; overlay == nil || len(overlay.NoteTexts[0]) == 0 {
		t.Fatalf("initial code lens notes = %+v, want notes before Save As", overlay)
	}

	a.saveFileAs(filepath.Join(filepath.Dir(paths[0]), "saved.txt"), nil)
	if overlay := a.EditorGroup.Editor.DiffOverlay; overlay != nil && len(overlay.NoteTexts) > 0 {
		t.Fatalf("code lens notes after saving to a non-LSP path = %+v, want none", overlay.NoteTexts)
	}
}

func TestSaveAsToTheSameFileKeepsTheDocumentOpen(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "source.go")
	t.Cleanup(func() { a.CloseTasks(); a.LspManager.Shutdown() })
	original := paths[0]
	doc := a.lspDocs.target(original, "go").doc
	t.Chdir(filepath.Dir(original))
	for _, spelling := range []string{
		filepath.Dir(original) + string(filepath.Separator) + "." + string(filepath.Separator) + "source.go",
		"source.go",
	} {
		a.saveFileAs(spelling, nil)
		if got := a.EditorGroup.ActiveFilePath(); got != original {
			t.Errorf("path after saving as %q = %q, want %q", spelling, got, original)
		}
		if got := a.lspDocs.target(original, "go").doc; got != doc {
			t.Errorf("saving as %q reopened the document", spelling)
		}
	}
}

func TestSaveAsToOpenLSPPathSchedulesFreshCodeLenses(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "code-lens.log")
	t.Setenv(fakeCodeLensLogEnv, logPath)
	t.Setenv(fakeCodeLensTextEnv, "1")
	t.Setenv(fakePullCapabilitiesEnv, `{"codeLensProvider":true}`)
	a, paths := fakePullServersApp(t, false, "destination.go", "source.go")
	t.Cleanup(func() { a.CloseTasks(); a.LspManager.Shutdown() })
	enableCodeLens(a)

	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 0, Rune: 'X'})
	sourceText := strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n")
	a.saveFileAs(paths[0], nil)
	waitForCodeLensLog(t, logPath, "codeLens destination.go")
	overlay := a.EditorGroup.Editor.DiffOverlay
	if overlay == nil || len(overlay.NoteTexts[0]) == 0 {
		t.Fatalf("destination code lens notes = %+v, want fresh notes", overlay)
	}
	if got, want := overlay.NoteTexts[0][0].Text, strings.Split(sourceText, "\n")[0]; got != want {
		t.Fatalf("destination lens text = %q, want saved source text %q", got, want)
	}
}

func TestSaveAsSchedulesCodeLensForTheSameFile(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "code-lens.log")
	t.Setenv(fakeCodeLensLogEnv, logPath)
	t.Setenv(fakePullCapabilitiesEnv, `{"codeLensProvider":true}`)
	a, paths := fakePullServersApp(t, false, "source.go")
	t.Cleanup(func() { a.CloseTasks(); a.LspManager.Shutdown() })
	enableCodeLens(a)

	original := paths[0]
	before := a.lspDocs.target(original, "go").version
	a.saveFileAs(original, nil)
	if after := a.lspDocs.target(original, "go").version; after <= before {
		t.Fatalf("document version after save = %d, want greater than %d", after, before)
	}
	waitForCodeLensLog(t, logPath, "codeLens source.go")
}

func TestSaveAsWithoutAServerDropsTheOldDiagnostics(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "source.go")
	t.Cleanup(func() { a.CloseTasks(); a.LspManager.Shutdown() })
	a.SplitEditor()
	requireNoError(t, a.EditorGroup.OpenFile(paths[0]))
	for _, group := range a.editorGroups() {
		group.SetDiagnosticsSource(lspDiagnosticsSource("go"), paths[0], []ui.Diagnostic{{EndCol: 1, Severity: ui.DiagError, Message: "old"}})
		if group.Editor.DiagnosticAt(0, 0) == nil {
			t.Fatal("the error is not shown before saving")
		}
	}
	a.saveFileAs(filepath.Join(filepath.Dir(paths[0]), "saved.txt"), nil)
	for i, group := range a.editorGroups() {
		if d := group.Editor.DiagnosticAt(0, 0); d != nil {
			t.Errorf("pane %d still shows %q", i, d.Message)
		}
	}
}
