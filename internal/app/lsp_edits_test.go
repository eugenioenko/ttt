package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"

	"github.com/gdamore/tcell/v3"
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

func TestTypingAfterLSPFormatting(t *testing.T) {
	a := completionTestApp(t, "main.go", "package main\nfunc main() {\n    println(123)\n}\n")
	moveCursor(a, 2, 16)
	a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(1, 0, 0, "\n"), utf16Edit(2, 0, 4, "\t")})
	a.EditorGroup.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
	if got := a.EditorGroup.ActiveBuffer().Lines[3]; got != "\tprintln(123)x" {
		t.Fatalf("typed after formatting: %q", got)
	}
}

func TestTextEditsKeepCursorInsideShorterReplacement(t *testing.T) {
	a := completionTestApp(t, "a.go", "one\ntwo\nthree\n")
	moveCursor(a, 2, 4)
	a.ApplyTextEdits([]lsp.TextEdit{lineRangeEdit(0, 3, "x")})
	if line, col := a.EditorGroup.ActiveCursor(); line != 0 || col != 1 {
		t.Fatalf("cursor = %d:%d, want 0:1", line, col)
	}
}

func TestFormattingMovesBothEndsOfSelection(t *testing.T) {
	a := completionTestApp(t, "a.go", "😀 test\n")
	e := a.EditorGroup.Editor
	moveCursor(a, 0, 6)
	e.Selection.Start(0, 2)
	a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(0, 0, 3, "日本\n ")})
	if got := e.Selection.Text(e.Buf.Lines, e.Cursor.Line, e.Cursor.Col); got != "test" {
		t.Fatalf("selection = %q, want test", got)
	}
}

func TestFormattingDropsStaleSecondaryCursor(t *testing.T) {
	a := completionTestApp(t, "a.go", "keep\nremove this\n")
	moveCursor(a, 0, 4)
	a.EditorGroup.AddCursor(1, 11)
	if !a.EditorGroup.IsMultiCursorActive() {
		t.Fatal("missing secondary cursor")
	}
	a.ApplyTextEdits([]lsp.TextEdit{lineRangeEdit(1, 2, "")})
	if a.EditorGroup.IsMultiCursorActive() {
		t.Fatal("secondary cursor survived deletion of its line")
	}
	a.EditorGroup.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
	if got := strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n"); got != "keepx\n" {
		t.Fatalf("after typing: %q", got)
	}
}

func TestFormattingKeepsVisibleCaretOnLongLine(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		spaces, replacement, left, wantLeft int
	}{
		{"shorter", 120, 1, 100, 0},
		{"longer", 1, 120, 0, 98},
		{"scrolled away", 120, 1, 30, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := "answer" + strings.Repeat(" ", tc.spaces) + ":= 42"
			if tc.name == "scrolled away" {
				line += "\n" + strings.Repeat("x", 120)
			}
			a := completionTestApp(t, "a.go", line+"\n")
			e := a.EditorGroup.Editor
			e.WordWrap = false
			e.Viewport.Width, e.Viewport.Height, e.Viewport.LeftCol = 34, 10, tc.left
			moveCursor(a, 0, len(e.Buf.Lines[0]))
			a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(0, 6, 6+tc.spaces, strings.Repeat(" ", tc.replacement))})
			if got := e.Viewport.LeftCol; got != tc.wantLeft {
				t.Fatalf("left column = %d, want %d (caret %d)", got, tc.wantLeft, e.Cursor.Col)
			}
		})
	}
}
