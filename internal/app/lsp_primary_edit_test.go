package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
)

func TestMultiLSPPrimaryEditWaitsForSync(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	d := a.lspDocs.target(path, "go")
	<-d.sent
	synctest.Test(t, func(t *testing.T) {
		pending := make(chan struct{})
		a.lspDocs.mu.Lock()
		d.doc.tail = pending
		a.lspDocs.mu.Unlock()
		source, ok := a.primaryEdit(path, "go", false)
		if !ok {
			t.Fatal("missing primary")
		}
		var finished bool
		go func() {
			if source.editClient(a) != d.doc.client {
				t.Error("wrong primary")
			}
			finished = true
		}()
		synctest.Wait()
		if finished {
			t.Error("request bypassed pending document change")
		}
		close(pending)
		synctest.Wait()
		a.lspDocs.mu.Lock()
		d.doc.tail = d.sent
		a.lspDocs.mu.Unlock()
	})
}

func TestMultiLSPPrimaryEdits(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	a.EditorGroup.Editor.OnChange = func() { a.NotifyLSPChange(path, "go", a.editorBuffer().Lines) }
	a.RequestRename(path, "go", 0, 0, "renamed")
	rename := syncFailureEvent(t, sim).(*RenameResult)
	a.RequestCodeAction(path, "go", "source.fixAll")
	action := syncFailureEvent(t, sim).(*CodeActionResult)
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 1, Rune: 'x'})
	a.EditorGroup.Editor.FlushOnChange()
	a.applyRenameResult(rename)
	a.applyCodeActionResult(action)
	if got := a.editorBuffer().Lines[0]; got != "sx" {
		t.Fatalf("late edit applied after typing: %q", got)
	}
	a.RequestRangeFormatting(path, "go", 0, 0, 0, 2)
	a.applyFormattingResult(syncFailureEvent(t, sim).(*FormattingResult))
	if got := a.editorBuffer().Lines[0]; got != "edit(sx)" {
		t.Fatalf("range formatter saw stale text or wrong server: %q", got)
	}
	a.RequestFormatting(path, "go")
	format := syncFailureEvent(t, sim).(*FormattingResult)
	a.lspDocs.beginRestart("go", true)
	a.applyFormattingResult(format)
	if got := a.editorBuffer().Lines[0]; got != "edit(sx)" {
		t.Fatalf("applied formatting after restart: %q", got)
	}
}

func TestMultiLSPFormatOnSaveSeesCodeActionEdits(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	<-a.lspDocs.target(path, "go").sent
	a.EditorGroup.Editor.OnChange = func() { a.NotifyLSPChange(path, "go", a.editorBuffer().Lines) }
	a.Settings.LSP.CodeActionsOnSave = []string{"source.organizeImports"}
	a.Settings.Editor.FormatOnSave = true
	a.SaveFile()
	b, err := os.ReadFile(path)
	requireNoError(t, err)
	if got := string(b); got != "edit(imports(s))\n" {
		t.Fatalf("saved %q, want formatting of organized imports", got)
	}
}

func TestSaveWithoutFormattingSkipsLSPFormattingAndCodeActions(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	<-a.lspDocs.target(path, "go").sent
	a.EditorGroup.Editor.OnChange = func() { a.NotifyLSPChange(path, "go", a.editorBuffer().Lines) }
	a.Settings.LSP.CodeActionsOnSave = []string{"source.organizeImports"}
	a.Settings.Editor.FormatOnSave = true
	a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(0, 0, 1, "local")})
	a.SaveFileWithoutFormatting()
	b, err := os.ReadFile(path)
	requireNoError(t, err)
	if got := string(b); got != "local\n" || a.editorBuffer().Dirty {
		t.Fatalf("saved %q, dirty=%v, want the text as typed", got, a.editorBuffer().Dirty)
	}
}

func TestSaveRequestsEachCodeActionAgainstUpdatedText(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	<-a.lspDocs.target(path, "go").sent
	a.EditorGroup.Editor.OnChange = func() { a.NotifyLSPChange(path, "go", a.editorBuffer().Lines) }
	a.Settings.LSP.CodeActionsOnSave = []string{"source.organizeImports", "source.fixAll"}
	a.SaveFile()
	b, err := os.ReadFile(path)
	requireNoError(t, err)
	if got := string(b); got != "fix(imports(s))\n" {
		t.Fatalf("saved %q, want Fix All applied to organized imports", got)
	}
}

func TestOrganizeImportsIgnoresUnrequestedActions(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	a.RequestCodeAction(path, "go", "source.organizeImports")
	a.applyCodeActionResult(syncFailureEvent(t, sim).(*CodeActionResult))
	if got := a.editorBuffer().Lines[0]; got != "imports(s)" {
		t.Fatalf("organized imports produced %q", got)
	}
}

func TestMultiLSPRenameChecksAllOpenTargets(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	<-a.lspDocs.target(path, "go").sent
	other := filepath.Join(filepath.Dir(path), "other.go")
	requireNoError(t, os.WriteFile(other, []byte("s"), 0600))
	a.EditorGroup.CommitActiveTab()
	requireNoError(t, a.EditorGroup.OpenFile(other))
	a.EditorGroup.CommitActiveTab()
	requireNoError(t, a.EditorGroup.OpenFile(path))
	source, ok := a.primaryEdit(path, "go", false)
	if !ok || source.editClient(a) == nil || !source.editCurrent(a) {
		t.Fatal("missing primary")
	}
	result := &RenameResult{source: source, open: a.snapshotCodeActionBuffers(), Edit: &lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{
		FileURI(path):  {utf16Edit(0, 0, 1, "name")},
		FileURI(other): {utf16Edit(0, 0, 1, "name")},
	}}}
	a.editorBufferForPath(other).SetLines([]string{"new text"})
	a.applyRenameResult(result)
	if a.editorBufferForPath(path).Lines[0] != "s" || a.editorBufferForPath(other).Lines[0] != "new text" {
		t.Fatal("stale rename applied across files")
	}
}

func TestMultiLSPSaveSurvivesFormatterError(t *testing.T) {
	a, path, failed := multiCompletionApp(t, "format-error")
	<-a.lspDocs.target(path, "go").sent
	a.Settings.Editor.FormatOnSave = true
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 1, Rune: 'x'})
	a.NotifyLSPChange(path, "go", a.editorBuffer().Lines)
	a.SaveFile()
	select {
	case <-failed:
	case <-time.After(5 * time.Second):
		t.Fatal("formatter never received the request")
	}
	b, err := os.ReadFile(path)
	requireNoError(t, err)
	if string(b) != "sx\n" || a.editorBuffer().Dirty {
		t.Fatalf("formatter failure left saved text %q, dirty=%v", b, a.editorBuffer().Dirty)
	}
}

func TestMultiLSPRangeFormattingUsesUTF16(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 0, Rune: '😀'})
	a.NotifyLSPChange(path, "go", a.editorBuffer().Lines)
	a.RequestRangeFormatting(path, "go", 0, 1, 0, 2)
	result := syncFailureEvent(t, sim).(*FormattingResult)
	want := lsp.Range{Start: lsp.Position{Character: 2}, End: lsp.Position{Character: 3}}
	if len(result.Edits) != 1 || result.Edits[0].Range != want {
		t.Fatalf("server echoed edits %+v, want UTF-16 range %+v", result.Edits, want)
	}
	a.applyFormattingResult(result)
	if got := a.editorBuffer().Lines[0]; got != "😀edit(s)" {
		t.Fatalf("formatted the wrong selection: %q", got)
	}
}

func TestSaveCodeActionsShareCancellation(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	<-a.lspDocs.target(path, "go").sent
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a.EditorGroup.Editor.OnChange = func() {
		a.NotifyLSPChange(path, "go", a.editorBuffer().Lines)
		cancel()
	}
	a.Settings.LSP.CodeActionsOnSave = []string{"source.organizeImports", "source.fixAll"}
	a.runCodeActionsOnSave(ctx, path, "go")
	if got := a.editorBuffer().Lines[0]; got != "imports(s)" {
		t.Fatalf("actions after cancellation: %q", got)
	}
}

func TestSaveActionDeadlineWhileWriteBlocked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		release := make(chan struct{})
		defer close(release)
		edit := waitForSaveAction(ctx, func() *lsp.WorkspaceEdit {
			<-release
			return &lsp.WorkspaceEdit{}
		})
		if edit != nil || ctx.Err() != context.DeadlineExceeded {
			t.Fatalf("blocked write returned edit=%v, err=%v", edit, ctx.Err())
		}
	})
}
