package app

import (
	"os"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
)

func TestEditableDiffLSPSave(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	<-a.lspDocs.target(path, "go").sent
	g := a.EditorGroup
	buf := g.ActiveBuffer()
	if !g.EnableInlineDiff(path, []string{"old"}) {
		t.Fatal("could not enable inline diff")
	}
	g.Editor.OnChange = func() { a.NotifyLSPChange(path, "go", buf.Lines) }
	a.Settings.LSP.CodeActionsOnSave = []string{"source.organizeImports"}
	a.Settings.Editor.FormatOnSave = true
	a.SaveFile()
	data, err := os.ReadFile(path)
	requireNoError(t, err)
	if string(data) != "edit(imports(s))\n" || g.ActiveBuffer() != buf || !g.IsInlineDiffActive() || buf.Dirty {
		t.Fatalf("saved %q, diff=%v dirty=%v", data, g.IsInlineDiffActive(), buf.Dirty)
	}
}

func TestEditableDiffLSPRequests(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	g := a.EditorGroup
	if !g.EnableInlineDiff(path, []string{"old"}) {
		t.Fatal("could not enable inline diff")
	}
	g.Editor.OnChange = func() { a.NotifyLSPChange(path, "go", a.editorBuffer().Lines) }
	if _, ok := a.primaryEdit(path, "go", false); !ok {
		t.Fatal("editable diff rejected primary edits")
	}
	a.RequestCodeAction(path, "go", "source.organizeImports")
	a.applyCodeActionResult(syncFailureEvent(t, sim).(*CodeActionResult))
	a.RequestFormatting(path, "go")
	a.applyFormattingResult(syncFailureEvent(t, sim).(*FormattingResult))
	if got := a.editorBuffer().Lines[0]; got != "edit(imports(s))" {
		t.Fatalf("formatted %q", got)
	}
	a.RequestRename(path, "go", 0, 0, "renamed")
	a.applyRenameResult(syncFailureEvent(t, sim).(*RenameResult))
	if got := a.editorBuffer().Lines[0]; got != "renamed" || !g.IsInlineDiffActive() {
		t.Fatalf("rename left %q, diff=%v", got, g.IsInlineDiffActive())
	}
	a.RequestFormatting(path, "go")
	late := syncFailureEvent(t, sim).(*FormattingResult)
	a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(0, 0, 7, "newer")})
	a.applyFormattingResult(late)
	if got := a.editorBuffer().Lines[0]; got != "newer" {
		t.Fatalf("stale formatting replaced %q", got)
	}
	g.OpenDiff(path, diff.FileDiff{}, []string{"old"}, []string{"new"}, true)
	if _, ok := a.primaryEdit(path, "go", false); ok {
		t.Fatal("read-only diff accepted primary edits")
	}
}

func TestPrimaryEditRejectsReadOnlySnapshotOfWorkingFile(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "edit")
	if _, ok := a.primaryEdit(path, "go", false); !ok {
		t.Fatal("working file rejected primary edits")
	}
	a.EditorGroup.OpenBufferReadOnly("snapshot", path, []string{"historical"})
	if a.EditorGroup.ActiveFilePath() != path || a.EditorGroup.ActiveBuffer() == nil {
		t.Fatal("expected a snapshot sharing the working path")
	}
	if _, ok := a.primaryEdit(path, "go", false); ok {
		t.Fatal("read-only snapshot accepted primary edits")
	}
}
