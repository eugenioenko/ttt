package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func lineRangeEdit(startLine, endLine int, text string) lsp.TextEdit {
	return lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Line: startLine}, End: lsp.Position{Line: endLine}}, NewText: text}
}

func TestApplyTextEditsRejectsNegativeLines(t *testing.T) {
	tests := []struct {
		name string
		edit lsp.TextEdit
	}{
		{"start line", lineRangeEdit(-1, 0, "bad")},
		{"end line", lineRangeEdit(0, -1, "bad")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", "one\ntwo\n")
			a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(1, 0, 3, "TWO"), tt.edit})
			if got := strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n"); got != "one\ntwo\n" {
				t.Fatalf("buffer = %q, want it unchanged", got)
			}
			if a.Status.Notification != i18n.Text("status.workspaceEditNotApplied") {
				t.Fatalf("notification = %q", a.Status.Notification)
			}
		})
	}
}

func TestApplyTextEditsAllowsEndLinePastEndOfFile(t *testing.T) {
	a := completionTestApp(t, "a.go", "one\ntwo\n")
	a.ApplyTextEdits([]lsp.TextEdit{lineRangeEdit(0, 100, "replaced\n")})
	if got := strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n"); got != "replaced\n" {
		t.Fatalf("buffer = %q, want the whole document replaced", got)
	}
}

func TestWorkspaceEditWithNegativeLineChangesNoFile(t *testing.T) {
	tests := []struct {
		name string
		edit lsp.TextEdit
	}{
		{"start line", lineRangeEdit(-1, 0, "bad")},
		{"end line", lineRangeEdit(0, -1, "bad")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, dir := workspaceEditTestApp(t, map[string]string{
				"main.go":  "call()\n",
				"other.go": "call()\n",
			})
			mainPath := filepath.Join(dir, "main.go")
			otherPath := filepath.Join(dir, "other.go")
			requireNoError(t, a.EditorGroup.OpenFile(mainPath))

			filesCount, allApplied := a.applyWorkspaceEditBatches([]lsp.FileEdits{
				{URI: FileURI(mainPath), Edits: []lsp.TextEdit{utf16Edit(0, 0, 4, "run")}},
				{URI: FileURI(otherPath), Edits: []lsp.TextEdit{tt.edit}},
			}, false)

			if filesCount != 0 || allApplied {
				t.Fatalf("workspace edit result = (%d, %v), want no applied files and incomplete result", filesCount, allApplied)
			}
			if a.Status.Notification != i18n.Text("status.workspaceEditNotApplied") {
				t.Fatalf("notification = %q", a.Status.Notification)
			}
			if got := strings.Join(a.EditorGroup.BufferForPath(mainPath).Lines, "\n"); got != "call()\n" {
				t.Fatalf("main.go = %q, want it unchanged", got)
			}
			if a.EditorGroup.BufferForPath(otherPath) != nil {
				t.Fatal("rejected workspace edit opened other.go")
			}
		})
	}
}
