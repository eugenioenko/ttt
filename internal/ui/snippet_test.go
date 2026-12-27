package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/cursor"
	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/view"
	"github.com/gdamore/tcell/v3"
)

func newSnippetTestEditor(line string) *EditorPaneWidget {
	buf := &buffer.Buffer{Lines: []string{line}}
	cur := &cursor.Cursor{}
	vp := &view.Viewport{Width: 80, Height: 24}
	e := NewEditorPaneWidget(buf, cur, vp)
	e.Selection = &selection.Selection{}
	e.Undo = &undo.UndoStack{}
	e.TabSize = 4
	return e
}

func pressSnippetKey(e *EditorPaneWidget, key tcell.Key) {
	e.HandleEvent(tcell.NewEventKey(key, "", 0))
}

func TestSnippetTabNavigationAndEscape(t *testing.T) {
	e := newSnippetTestEditor("fn(a, b)")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 4},
		{Index: 2, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 7},
		{Index: 0, StartLine: 0, StartCol: 8, EndLine: 0, EndCol: 8},
	})
	e.Selection.Start(0, 3)
	e.Cursor.Line, e.Cursor.Col = 0, 4

	pressSnippetKey(e, tcell.KeyTab)
	if e.Cursor.Line != 0 || e.Cursor.Col != 7 || !e.Selection.Active || e.Selection.Anchor.Col != 6 {
		t.Fatalf("after tab cursor/selection = %+v/%+v", e.Cursor, e.Selection)
	}
	pressSnippetKey(e, tcell.KeyBacktab)
	if e.Cursor.Col != 4 || !e.Selection.Active || e.Selection.Anchor.Col != 3 {
		t.Fatalf("after backtab cursor/selection = %+v/%+v", e.Cursor, e.Selection)
	}
	pressSnippetKey(e, tcell.KeyEscape)
	if e.SnippetActive() {
		t.Fatal("escape did not end the snippet")
	}
	if got := e.Buf.Lines[0]; got != "fn(a, b)" {
		t.Fatalf("buffer = %q", got)
	}
}

func TestSnippetEndsAtZeroAndAfterLast(t *testing.T) {
	e := newSnippetTestEditor("fn(a, b)")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 4},
		{Index: 0, StartLine: 0, StartCol: 8, EndLine: 0, EndCol: 8},
	})
	e.Selection.Start(0, 3)
	e.Cursor.Line, e.Cursor.Col = 0, 4
	pressSnippetKey(e, tcell.KeyTab)
	if e.SnippetActive() || e.Cursor.Col != 8 {
		t.Fatalf("zero stop: active=%v cursor=%+v", e.SnippetActive(), e.Cursor)
	}

	e = newSnippetTestEditor("fn(a, b)")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 4},
	})
	e.Selection.Start(0, 3)
	e.Cursor.Line, e.Cursor.Col = 0, 4
	pressSnippetKey(e, tcell.KeyTab)
	if e.SnippetActive() || e.Cursor.Col != 4 {
		t.Fatalf("last placeholder: active=%v cursor=%+v", e.SnippetActive(), e.Cursor)
	}
}

func TestSnippetEndFollowsTextTypedBeforeIt(t *testing.T) {
	e := newSnippetTestEditor("name")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 4},
		{Index: 0, StartLine: 0, StartCol: 4, EndLine: 0, EndCol: 4},
	})
	e.Selection.Start(0, 0)
	e.Cursor.Line, e.Cursor.Col = 0, 4
	for _, r := range "xy" {
		e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}
	pressSnippetKey(e, tcell.KeyTab)
	if e.Buf.Lines[0] != "xy" || e.Cursor.Col != 2 || e.SnippetActive() {
		t.Fatalf("buffer = %q cursor = %+v active = %v", e.Buf.Lines[0], e.Cursor, e.SnippetActive())
	}
}

func TestSnippetSurvivesSurroundingAPlaceholder(t *testing.T) {
	e := newSnippetTestEditor("fn(a, b)")
	e.AutoSurround = config.DefaultSettings().Editor.AutoSurround
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 4},
		{Index: 2, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 7},
	})
	e.Selection.Start(0, 3)
	e.Cursor.Line, e.Cursor.Col = 0, 4
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "(", 0))
	pressSnippetKey(e, tcell.KeyTab)
	if e.Buf.Lines[0] != "fn((a), b)" || e.Cursor.Col != 9 || e.Selection.Anchor.Col != 8 {
		t.Fatalf("buffer = %q cursor = %+v selection = %+v", e.Buf.Lines[0], e.Cursor, e.Selection)
	}
}

func TestSnippetEndsWhenBufferChangesElsewhere(t *testing.T) {
	e := newSnippetTestEditor("fn(a, b)")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 4},
		{Index: 2, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 7},
	})
	(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "x = "}).Apply(e.Buf)
	if e.SnippetActive() {
		t.Fatal("snippet kept stale positions after an edit made elsewhere")
	}
}

func TestSnippetFollowsEditBeforeIt(t *testing.T) {
	e := newSnippetTestEditor("x = y")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 1},
		{Index: 2, StartLine: 0, StartCol: 4, EndLine: 0, EndCol: 5},
	})
	e.Selection.Start(0, 0)
	e.Cursor.Line, e.Cursor.Col = 0, 1
	e.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "pre "})
	e.Selection.Start(0, 4)
	e.Cursor.Line, e.Cursor.Col = 0, 5
	pressSnippetKey(e, tcell.KeyTab)
	if e.Cursor.Col != 9 || e.Selection.Anchor.Col != 8 {
		t.Fatalf("placeholder did not follow edit: cursor=%+v selection=%+v", e.Cursor, e.Selection)
	}
}

func TestSnippetEndsWhenCursorLeaves(t *testing.T) {
	e := newSnippetTestEditor("ab cd")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 2},
	})
	e.Selection.Start(0, 0)
	e.Cursor.Line, e.Cursor.Col = 0, 2
	e.Cursor.Col = 5
	e.SyncSnippets()
	if e.SnippetActive() {
		t.Fatal("cursor outside snippet left it active")
	}
}

func TestNestedSnippetResumesParent(t *testing.T) {
	e := newSnippetTestEditor("outer inner tail")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 5},
		{Index: 2, StartLine: 0, StartCol: 16, EndLine: 0, EndCol: 20},
	})
	e.Selection.Start(0, 6)
	e.Cursor.Line, e.Cursor.Col = 0, 11
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 11},
	})
	e.Selection.Start(0, 6)
	e.Cursor.Line, e.Cursor.Col = 0, 11
	pressSnippetKey(e, tcell.KeyTab)
	if !e.SnippetActive() || e.Cursor.Col != 20 || e.Selection.Anchor.Col != 16 {
		t.Fatalf("parent not resumed: active=%v cursor=%+v selection=%+v", e.SnippetActive(), e.Cursor, e.Selection)
	}
}

func TestSnippetTypingTheClosingCharacterStepsOverIt(t *testing.T) {
	for _, tc := range []struct{ line, typed, want string }{
		{"fn()", "test)", "fn(test)"},
		{"fn()", "g(1))", "fn(g(1))"},
		{"a=\"\"", "x\"", "a=\"x\""},
		{"a=''", "x'", "a='x'"},
		{"a={}", "{b}}", "a={{b}}"},
		{"a[]", "1]", "a[1]"},
		{"a=\"\"", "\\\"b\"", "a=\"\\\"b\""},
		{"fn()", "x));", "fn(x));"},
	} {
		e := newSnippetTestEditor(tc.line)
		e.AutoClosing = config.DefaultAutoClosingSettings()
		end := len(tc.line)
		e.StartSnippet([]SnippetStop{
			{Index: 1, StartCol: end - 1, EndCol: end - 1},
			{Index: 0, StartCol: end, EndCol: end},
		})
		e.Cursor.Col = end - 1
		for _, r := range tc.typed {
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
		}
		if got := e.Buf.Lines[0]; got != tc.want || e.Cursor.Col != len(tc.want) || e.SnippetActive() {
			t.Errorf("%s typing %s = %q cursor %d active %v, want %q", tc.line, tc.typed, got, e.Cursor.Col, e.SnippetActive(), tc.want)
		}
	}
}

func TestSnippetSteppingOverKeepsLaterStops(t *testing.T) {
	e := newSnippetTestEditor("fn(a);")
	e.AutoClosing = config.DefaultAutoClosingSettings()
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 3, EndCol: 4},
		{Index: 0, StartCol: 6, EndCol: 6},
	})
	e.Cursor.Col = 4
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, ")", 0))
	pressSnippetKey(e, tcell.KeyTab)
	if e.Buf.Lines[0] != "fn(a);" || e.Cursor.Col != 6 {
		t.Fatalf("buffer = %q cursor = %+v", e.Buf.Lines[0], e.Cursor)
	}
}

func TestSnippetRepeatedPlaceholderMirrorsTyping(t *testing.T) {
	e := newSnippetTestEditor("fn(ab, ab)")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 3, EndCol: 5},
		{Index: 1, StartCol: 7, EndCol: 9},
	})
	e.Cursor.Col = 4
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "X", 0))
	if got := e.Buf.Lines[0]; got != "fn(aXb, aXb)" {
		t.Fatalf("buffer = %q", got)
	}
	e.Cursor.Col = 6
	pressSnippetKey(e, tcell.KeyBackspace)
	if got := e.Buf.Lines[0]; got != "fn(aX, aX)" {
		t.Fatalf("after backspace buffer = %q", got)
	}
}

func TestSnippetRepeatedPlaceholderTypingUndoesAsOneStep(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cursor int
	}{
		{"first occurrence", 5},
		{"second occurrence", 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSnippetTestEditor("fn(ab, ab)")
			e.StartSnippet([]SnippetStop{
				{Index: 1, StartCol: 3, EndCol: 5},
				{Index: 1, StartCol: 7, EndCol: 9},
			})
			e.Cursor.Col = tc.cursor
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "y", 0))
			if got := e.Buf.Lines[0]; got != "fn(abxy, abxy)" {
				t.Fatalf("buffer = %q", got)
			}
			want := undo.CursorPos{Line: e.Cursor.Line, Col: e.Cursor.Col}
			e.Undo.Undo(e.Buf)
			if got := e.Buf.Lines[0]; got != "fn(ab, ab)" {
				t.Fatalf("after one undo buffer = %q", got)
			}
			pos := e.Undo.Redo(e.Buf)
			if got := e.Buf.Lines[0]; got != "fn(abxy, abxy)" {
				t.Fatalf("after redo buffer = %q", got)
			}
			if pos == nil || *pos != want {
				t.Fatalf("redo cursor = %+v, want %+v", pos, want)
			}
		})
	}
}

func TestSnippetRepeatedPlaceholderTypingGroupsWithSelectionReplace(t *testing.T) {
	e := newSnippetTestEditor("fn(ab, ab)")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 3, EndCol: 5},
		{Index: 1, StartCol: 7, EndCol: 9},
	})
	e.Selection.Start(0, 3)
	e.Cursor.Line, e.Cursor.Col = 0, 5
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "y", 0))
	if got := e.Buf.Lines[0]; got != "fn(xy, xy)" {
		t.Fatalf("buffer = %q", got)
	}
	e.Undo.Undo(e.Buf)
	if got := e.Buf.Lines[0]; got != "fn(ab, ab)" {
		t.Fatalf("after one undo buffer = %q", got)
	}
}

func TestSnippetRepeatedPlaceholderMirrorsSelectionReplaceAndUndo(t *testing.T) {
	e := newSnippetTestEditor("fn(ab, ab)")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 3, EndCol: 5},
		{Index: 1, StartCol: 7, EndCol: 9},
	})
	e.Selection.Start(0, 3)
	e.Cursor.Line, e.Cursor.Col = 0, 5
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if e.Buf.Lines[0] != "fn(x, x)" {
		t.Fatalf("buffer = %q", e.Buf.Lines[0])
	}
	e.Undo.Undo(e.Buf)
	if e.Buf.Lines[0] != "fn(ab, ab)" {
		t.Fatalf("after undo buffer = %q", e.Buf.Lines[0])
	}
}

func TestSnippetRepeatedPlaceholderTabVisitsEachIndexOnce(t *testing.T) {
	e := newSnippetTestEditor("fn(a, a) tail")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 3, EndCol: 4},
		{Index: 1, StartCol: 6, EndCol: 7},
		{Index: 2, StartCol: 9, EndCol: 13},
	})
	e.Selection.Start(0, 3)
	e.Cursor.Col = 4
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if e.Buf.Lines[0] != "fn(x, x) tail" {
		t.Fatalf("buffer = %q", e.Buf.Lines[0])
	}
	pressSnippetKey(e, tcell.KeyTab)
	if e.Cursor.Col != 13 || !e.Selection.Active || e.Selection.Anchor.Col != 9 {
		t.Fatalf("tab went to cursor=%+v selection=%+v", e.Cursor, e.Selection)
	}
}

func TestSnippetEnclosingPlaceholderExpandsAtSharedBoundaries(t *testing.T) {
	e := newSnippetTestEditor("foo bar")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 0, EndCol: 7},
		{Index: 2, StartCol: 0, EndCol: 3},
		{Index: 3, StartCol: 0, EndCol: 0},
	})
	e.Selection.Start(0, 0)
	e.Cursor.Col = 3
	pressSnippetKey(e, tcell.KeyTab)
	e.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "X"})
	if e.Buf.Lines[0] != "Xfoo bar" {
		t.Fatalf("buffer = %q", e.Buf.Lines[0])
	}
	s := e.snippetTop()
	if s == nil {
		t.Fatal("snippet session ended")
	}
	if got := s.stops[0]; got.start.Col != 0 || got.end.Col != 8 {
		t.Fatalf("enclosing start-boundary stop = %+v, want columns 0..8", got)
	}
	if got := s.stops[2]; got.start.Col != 1 || got.end.Col != 1 {
		t.Fatalf("adjacent empty stop = %+v, want column 1", got)
	}

	e = newSnippetTestEditor("foo bar")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 0, EndCol: 7},
		{Index: 2, StartCol: 4, EndCol: 7},
	})
	e.Selection.Start(0, 4)
	e.Cursor.Col = 7
	pressSnippetKey(e, tcell.KeyTab)
	e.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 7, Text: "X"})
	s = e.snippetTop()
	if s == nil {
		t.Fatal("snippet session ended")
	}
	if got := s.stops[0]; got.start.Col != 0 || got.end.Col != 8 {
		t.Fatalf("enclosing end-boundary stop = %+v, want columns 0..8", got)
	}

	e = newSnippetTestEditor("abcd")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 0, EndCol: 2},
		{Index: 2, StartCol: 2, EndCol: 4},
	})
	e.Selection.Start(0, 2)
	e.Cursor.Col = 4
	pressSnippetKey(e, tcell.KeyTab)
	e.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 2, Text: "X"})
	s = e.snippetTop()
	if s == nil {
		t.Fatal("snippet session ended")
	}
	if got := s.stops[0]; got.start.Col != 0 || got.end.Col != 2 {
		t.Fatalf("adjacent preceding stop = %+v, want columns 0..2", got)
	}
	if got := s.stops[1]; got.start.Col != 2 || got.end.Col != 5 {
		t.Fatalf("edited stop = %+v, want columns 2..5", got)
	}
}

func TestAutoClosingBatchShiftsSuppliedAfterAcrossMirrors(t *testing.T) {
	e := newSnippetTestEditor("fn(ab, ab) tail")
	e.AutoClosing = config.DefaultAutoClosingSettings()
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartCol: 3, EndCol: 5},
		{Index: 1, StartCol: 7, EndCol: 9},
	})
	batch := &undo.BatchCommand{
		Commands: []undo.EditCommand{
			&undo.DeleteSelectionCommand{StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 5},
			&undo.InsertStringCommand{Line: 0, Col: 3, Text: "xyz"},
		},
		After: &undo.EditPosition{Cursor: undo.CursorPos{Line: 0, Col: 15}},
	}
	effective := e.applyAutoClosingBatch(batch)
	out, ok := effective.(*undo.BatchCommand)
	if !ok || out.After == nil {
		t.Fatalf("effective = %#v, want batch with After", effective)
	}
	if out.After.Cursor != (undo.CursorPos{Line: 0, Col: 16}) {
		t.Fatalf("After cursor = %+v, want line 0 col 16", out.After.Cursor)
	}
	if e.Buf.Lines[0] != "fn(xyz, xyz) tail" {
		t.Fatalf("buffer = %q", e.Buf.Lines[0])
	}

	e = newSnippetTestEditor("fn(ab)")
	e.AutoClosing = config.DefaultAutoClosingSettings()
	e.StartSnippet([]SnippetStop{{Index: 1, StartCol: 3, EndCol: 5}})
	batch = &undo.BatchCommand{
		Commands: []undo.EditCommand{
			&undo.DeleteSelectionCommand{StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 5},
		},
		After: &undo.EditPosition{Cursor: undo.CursorPos{Line: 0, Col: 3}},
	}
	effective = e.applyAutoClosingBatch(batch)
	out = effective.(*undo.BatchCommand)
	if out.After == nil || out.After.Cursor != (undo.CursorPos{Line: 0, Col: 3}) {
		t.Fatalf("no-mirror After = %#v, want line 0 col 3", out.After)
	}
}

func TestSnippetTypingAClosingCharacterThatBelongsToTheArgument(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{"\"a :)\"", "\tfn(\"a :)\")"},
		{"\"a\")", "\tfn(\"a\")"},
		{"g(\n1)", "1))"},
	} {
		e := newSnippetTestEditor("\tfn()")
		e.AutoClosing = config.DefaultAutoClosingSettings()
		e.AutoIndent = false
		e.autoClosingPath = "a.go"
		e.Buf.Lines = []string{"package a", "", "func f() {", "\tfn()", "}"}
		e.StartSnippet([]SnippetStop{
			{Index: 1, StartLine: 3, StartCol: 4, EndLine: 3, EndCol: 4},
			{Index: 0, StartLine: 3, StartCol: 5, EndLine: 3, EndCol: 5},
		})
		e.Cursor.Line, e.Cursor.Col = 3, 4
		for _, r := range tc.typed {
			if r == '\n' {
				pressSnippetKey(e, tcell.KeyEnter)
				continue
			}
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
		}
		if got := e.Buf.Lines[e.Cursor.Line]; got != tc.want {
			t.Errorf("typing %q = %q, want %q", tc.typed, got, tc.want)
		}
	}
}
