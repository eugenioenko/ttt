package app

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/fold"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func formatterTestApp(t *testing.T, text string) *App {
	t.Helper()
	settings := config.DefaultSettings()
	a := buildTestApp(t, settings)
	t.Cleanup(func() { a.CloseTasks(); a.EditorGroup.CloseAllTabs() })
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.EditorGroup.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestExternalFormatterMovesCursorWithTheCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test formatter requires cat")
	}
	for _, tc := range []struct{ name, before, after string }{
		{"line added above", "import b\nx\ny = 1|\n", "import a\nimport b\n\nx\ny = 1|\n"},
		{"line removed above", "a\n\n\n\nb|\n", "a\n\nb|\n"},
		{"indentation changed", "if a {\n  call(b|)\n}\n", "if a {\n\tcall(b|)\n}\n"},
		{"spaces added before", "z\nx:=1+va|l\n", "z\nx := 1 + va|l\n"},
		{"line split before", "call(one, tw|o)\n", "call(\n  one,\n  tw|o,\n)\n"},
		{"wide characters", "x\nä='日本|'\n", "x\nä = '日本|'\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, want := strings.Replace(tc.before, "|", "", 1), strings.Replace(tc.after, "|", "", 1)
			a := formatterTestApp(t, before)
			head := strings.Split(tc.before[:strings.Index(tc.before, "|")], "\n")
			moveCursor(a, len(head)-1, len([]rune(head[len(head)-1])))
			out := filepath.Join(t.TempDir(), "out")
			if err := os.WriteFile(out, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := a.applyExternalFormatter("cat "+out, ""); err != nil {
				t.Fatal(err)
			}
			e := a.EditorGroup.Editor
			head = strings.Split(tc.after[:strings.Index(tc.after, "|")], "\n")
			line, col := len(head)-1, len([]rune(head[len(head)-1]))
			if got := strings.Join(e.Buf.Lines, "\n"); strings.TrimSuffix(got, "\n") != strings.TrimSuffix(want, "\n") {
				t.Fatalf("got %q, want %q", got, want)
			}
			if e.Cursor.Line != line || e.Cursor.Col != col {
				t.Errorf("cursor at %d:%d, want %d:%d", e.Cursor.Line, e.Cursor.Col, line, col)
			}
			a.EditorGroup.Undo()
			if got := strings.Join(e.Buf.Lines, "\n"); strings.TrimSuffix(got, "\n") != strings.TrimSuffix(before, "\n") {
				t.Fatalf("undo gave %q, want %q", got, before)
			}
		})
	}
}

func TestMinimalEditsProduceTheFormattedText(t *testing.T) {
	a := formatterTestApp(t, "")
	e := a.EditorGroup.Editor
	for seed := range int64(300) {
		rnd := rand.New(rand.NewSource(seed))
		text := func() string {
			var s strings.Builder
			for range rnd.Intn(40) {
				s.WriteString([]string{"a", "b", " ", "\t", "\n", "日", "e\u0301", "😀", "x := 1\n"}[rnd.Intn(9)])
			}
			return s.String()
		}
		from, to := text(), text()
		e.Buf.Lines = strings.Split(from, "\n")
		a.applyRuneTextEdits(minimalEdits(t.Context(), lsp.Position{}, from, to), nil)
		if got := strings.Join(e.Buf.Lines, "\n"); got != to {
			t.Fatalf("seed %d: %q to %q gave %q", seed, from, to, got)
		}
	}
}

func TestExternalFormatterKeepsCursorLineInPlaceOnScreen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test formatter requires cat")
	}
	var text string
	for i := range 100 {
		text += fmt.Sprintf("line %d\n", i)
	}
	a := formatterTestApp(t, text)
	out := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(out, []byte("a\nb\nc\n"+text), 0o644); err != nil {
		t.Fatal(err)
	}
	e := a.EditorGroup.Editor
	moveCursor(a, 50, 1)
	e.Viewport.TopLine = 45
	if err := a.applyExternalFormatter("cat "+out, ""); err != nil {
		t.Fatal(err)
	}
	if e.Cursor.Line != 53 || e.Viewport.TopLine != 48 {
		t.Fatalf("cursor line %d, top line %d, want 53 and 48", e.Cursor.Line, e.Viewport.TopLine)
	}
}

func TestExternalFormatterUpdatesFoldsAndExtraCursors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test formatter requires cat")
	}
	a := formatterTestApp(t, "a\nb {\n\tc\n}\nd {\n\te\n}\n")
	out := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(out, []byte("a\n\nb {\n\tc\n}\nd {\n\te\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := a.EditorGroup.Editor
	e.Folds.SetRanges(fold.ComputeIndentRanges(e.Buf.Lines))
	e.Folds.Collapse(4)
	a.EditorGroup.AddCursorBelow()
	if !a.EditorGroup.IsMultiCursorActive() {
		t.Fatal("expected two cursors")
	}
	if err := a.applyExternalFormatter("cat "+out, ""); err != nil {
		t.Fatal(err)
	}
	if a.EditorGroup.IsMultiCursorActive() {
		t.Error("an extra cursor kept its old position")
	}
	if !e.Folds.IsCollapsed(5) || e.Folds.FoldAt(2) == nil {
		t.Errorf("folds do not match the formatted text")
	}
}

func TestExternalFormatterUpdatesFoldsAfterIndenting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test formatter requires cat")
	}
	a := formatterTestApp(t, "func f() {\nx()\n}\n")
	out := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(out, []byte("func f() {\n\tx()\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := a.EditorGroup.Editor
	// Otherwise the final newline changes the line count, which refreshes folds.
	e.Buf.ShowTrailingNewline, e.Buf.InsertFinalNewline = false, false
	folds := e.Folds
	folds.SetRanges(nil)
	if err := a.applyExternalFormatter("cat "+out, ""); err != nil {
		t.Fatal(err)
	}
	if folds.FoldAt(0) == nil {
		t.Fatal("the indented block cannot be folded")
	}
}
