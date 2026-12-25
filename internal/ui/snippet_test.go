package ui

import (
	"strings"
	"testing"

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

func TestSnippetRepeatedPlaceholderMirrorsAndUndoesTogether(t *testing.T) {
	e := newSnippetTestEditor("x = x")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 1},
		{Index: 1, StartLine: 0, StartCol: 4, EndLine: 0, EndCol: 5},
	})
	e.Selection.Start(0, 0)
	e.Cursor.Line, e.Cursor.Col = 0, 1
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "y", 0))
	if got := e.Buf.Lines[0]; got != "y = y" {
		t.Fatalf("mirrored buffer = %q, want %q", got, "y = y")
	}
	e.Undo.Undo(e.Buf)
	if got := e.Buf.Lines[0]; got != "x = x" {
		t.Fatalf("one undo = %q, want %q", got, "x = x")
	}
}

func TestSnippetNonCurrentMirrorMultilineReplacementKeepsRange(t *testing.T) {
	e := newSnippetTestEditor("foo = old tail")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 2, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
	})

	e.replaceSnippetRange(selection.Position{Line: 0, Col: 6}, selection.Position{Line: 0, Col: 9}, "long\ntext")

	if got := strings.Join(e.Buf.Lines, "\n"); got != "foo = long\ntext tail" {
		t.Fatalf("buffer = %q", got)
	}
	s := e.snippetTop()
	if s.current != 1 {
		t.Fatalf("current = %d, want 1", s.current)
	}
	st := s.stops[1]
	if st.start != (selection.Position{Line: 0, Col: 6}) || st.end != (selection.Position{Line: 1, Col: 4}) {
		t.Fatalf("target range = %+v..%+v", st.start, st.end)
	}
	if got := snippetRangeText(e.Buf.Lines, st.start, st.end); got != "long\ntext" {
		t.Fatalf("target text = %q", got)
	}
}

func TestSnippetNestedEditResolvesEnclosingMirror(t *testing.T) {
	e := newSnippetTestEditor("foo bar foo bar")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 7},
		{Index: 2, StartLine: 0, StartCol: 4, EndLine: 0, EndCol: 7},
		{Index: 1, StartLine: 0, StartCol: 8, EndLine: 0, EndCol: 15},
		{Index: 0, StartLine: 0, StartCol: 15, EndLine: 0, EndCol: 15},
	})
	e.Selection.Start(0, 4)
	e.Cursor.Line, e.Cursor.Col = 0, 7
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "z", 0))
	if got := e.Buf.Lines[0]; got != "foo z foo z" {
		t.Fatalf("buffer = %q, want %q", got, "foo z foo z")
	}
}

func TestSnippetTypingGrowsActivePlaceholderAndMovesFinalStop(t *testing.T) {
	tests := []struct {
		name  string
		line  string
		stops []SnippetStop
		start int
		end   int
	}{
		{
			name: "selected default",
			line: "foo",
			stops: []SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
				{Index: 0, StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 3},
			},
			start: 0,
			end:   3,
		},
		{
			name: "empty placeholder",
			line: "",
			stops: []SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 0},
				{Index: 0, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 0},
			},
			start: 0,
			end:   0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newSnippetTestEditor(tt.line)
			e.StartSnippet(tt.stops)
			if tt.start != tt.end {
				e.Selection.Start(0, tt.start)
			}
			e.Cursor.Line, e.Cursor.Col = 0, tt.end
			e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
			if got := e.Buf.Lines[0]; got != "x" {
				t.Fatalf("buffer = %q, want %q", got, "x")
			}
			s := e.snippetTop()
			if s == nil || len(s.stops) != 2 {
				t.Fatalf("session = %#v, want two stops", s)
			}
			if got := s.stops[0]; got.start != (selection.Position{}) || got.end != (selection.Position{Line: 0, Col: 1}) {
				t.Fatalf("active stop = %+v, want {0 0}..{0 1}", got)
			}
			if got := s.stops[1]; got.start != (selection.Position{Line: 0, Col: 1}) || got.end != (selection.Position{Line: 0, Col: 1}) {
				t.Fatalf("final stop = %+v, want {0 1}..{0 1}", got)
			}
		})
	}
}

func TestSnippetReplacingEnclosingPlaceholderDropsCoveredNestedStop(t *testing.T) {
	e := newSnippetTestEditor("foo bar z ")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 7},
		{Index: 2, StartLine: 0, StartCol: 4, EndLine: 0, EndCol: 7},
		{Index: 3, StartLine: 0, StartCol: 8, EndLine: 0, EndCol: 9},
		{Index: 0, StartLine: 0, StartCol: 10, EndLine: 0, EndCol: 10},
	})
	e.Selection.Start(0, 0)
	e.Cursor.Line, e.Cursor.Col = 0, 7
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))

	if got := e.Buf.Lines[0]; got != "x z " {
		t.Fatalf("buffer = %q, want %q", got, "x z ")
	}
	s := e.snippetTop()
	if s == nil || len(s.stops) != 3 || len(s.texts) != 3 {
		if s == nil {
			t.Fatal("snippet session ended; want parent, sibling, and final stop")
		}
		t.Fatalf("stops/texts = %#v/%#v, want parent, sibling, and final stop", s.stops, s.texts)
	}
	if s.stops[0].index != 1 || s.texts[0] != "x" || s.stops[1].index != 3 ||
		s.texts[1] != "z" || s.stops[2].index != 0 {
		t.Fatalf("stops/texts = %#v/%#v, want parent, sibling, and final stop", s.stops, s.texts)
	}
	pressSnippetKey(e, tcell.KeyTab)
	if !e.SnippetActive() || e.Cursor.Col != 3 {
		t.Fatalf("after tab: active=%v cursor=%+v, want sibling stop at column 3", e.SnippetActive(), e.Cursor)
	}
	pressSnippetKey(e, tcell.KeyTab)
	if e.SnippetActive() || e.Cursor.Col != 4 {
		t.Fatalf("after second tab: active=%v cursor=%+v, want final stop at column 4", e.SnippetActive(), e.Cursor)
	}
}

func TestSnippetEqualRangeStopRemovalUsesPlaceholderIdentity(t *testing.T) {
	tests := []struct {
		name        string
		current     int
		wantIndexes []int
	}{
		{name: "replacing parent removes child", current: 1, wantIndexes: []int{1}},
		{name: "editing child preserves parent", current: 2, wantIndexes: []int{1, 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &snippetSession{
				current: tt.current,
				stops: []snippetStop{
					{index: 1, start: selection.Position{}, end: selection.Position{Col: 3}},
					{index: 2, start: selection.Position{}, end: selection.Position{Col: 3}},
				},
				texts: []string{"foo", "foo"},
			}
			s.transform(selection.Position{}, selection.Position{Col: 3}, selection.Position{Col: 1}, true)
			if len(s.stops) != len(tt.wantIndexes) || len(s.texts) != len(tt.wantIndexes) {
				t.Fatalf("stops/texts = %#v/%#v, want indexes %v", s.stops, s.texts, tt.wantIndexes)
			}
			for i, want := range tt.wantIndexes {
				if s.stops[i].index != want || s.texts[i] != "foo" {
					t.Fatalf("stop/text %d = %#v/%q, want index %d and original text", i, s.stops[i], s.texts[i], want)
				}
			}
		})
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

func TestNestedSnippetMirrorsOuterPlaceholder(t *testing.T) {
	e := newSnippetTestEditor("foo = foo")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
	})
	e.Selection.Start(0, 0)
	e.Cursor.Line, e.Cursor.Col = 0, 3
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
	})
	e.Selection.Start(0, 0)
	e.Cursor.Line, e.Cursor.Col = 0, 3
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if got := e.Buf.Lines[0]; got != "x = x" {
		t.Fatalf("buffer = %q, want %q", got, "x = x")
	}
	pressSnippetKey(e, tcell.KeyTab)
	if e.SnippetActive() {
		t.Fatal("nested snippet did not finish")
	}
	if got := e.Buf.Lines[0]; got != "x = x" {
		t.Fatalf("buffer after finish = %q, want %q", got, "x = x")
	}
	e.Undo.Undo(e.Buf)
	if got := e.Buf.Lines[0]; got != "foo = foo" {
		t.Fatalf("one undo = %q, want %q", got, "foo = foo")
	}
}

func TestSnippetMirrorBeforeCursorRemapsCursor(t *testing.T) {
	e := newSnippetTestEditor("foo xx foo")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 1, StartLine: 0, StartCol: 7, EndLine: 0, EndCol: 10},
	})
	e.Selection.Start(0, 7)
	e.Cursor.Line, e.Cursor.Col = 0, 10
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if got := e.Buf.Lines[0]; got != "x xx x" {
		t.Fatalf("buffer = %q, want %q", got, "x xx x")
	}
	if e.Cursor.Col != 6 {
		t.Fatalf("cursor after shrink = %d, want 6", e.Cursor.Col)
	}
	if _, _ = e.Undo.UndoWithSelection(e.Buf); e.Buf.Lines[0] != "foo xx foo" {
		t.Fatalf("undo buffer = %q, want %q", e.Buf.Lines[0], "foo xx foo")
	}
	pos, sel := e.Undo.RedoWithSelection(e.Buf)
	if pos == nil || pos.Line != 0 || pos.Col != 6 || sel.Active {
		t.Fatalf("redo cursor/selection = %+v/%+v, want {0 6}/inactive", pos, sel)
	}
	e.Cursor.Line, e.Cursor.Col = pos.Line, pos.Col
	e.Selection = &sel
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "y", 0))
	if got := e.Buf.Lines[0]; got != "xy xx xy" {
		t.Fatalf("buffer after next input = %q, want %q", got, "xy xx xy")
	}
	if e.Cursor.Col != 8 {
		t.Fatalf("cursor after grow = %d, want 8", e.Cursor.Col)
	}
}

func TestSnippetTransformsSessionInOtherSharedGroup(t *testing.T) {
	left, right := sharedTestGroups(t)
	buf := left.ActiveBuffer()
	buf.Lines = []string{"foo = foo"}
	left.Editor.Cursor.Line, left.Editor.Cursor.Col = 0, 0
	left.Editor.Selection.Clear()
	left.Editor.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
	})

	right.Editor.Cursor.Line, right.Editor.Cursor.Col = 0, 0
	right.Editor.Selection.Clear()
	right.Editor.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "pre "})

	s := left.activeTab().snippets.top
	if s == nil || len(s.stops) != 2 {
		t.Fatalf("session = %#v, want two stops", s)
	}
	if got := s.stops[0]; got.start.Line != 0 || got.start.Col != 4 || got.end.Col != 7 {
		t.Fatalf("first stop = %+v, want {0 4}..{0 7}", got)
	}
	if got := s.stops[1]; got.start.Col != 10 || got.end.Col != 13 {
		t.Fatalf("second stop = %+v, want {0 10}..{0 13}", got)
	}
}

func TestPluginEditSynchronizesPeerSnippetMirror(t *testing.T) {
	left, right := sharedTestGroups(t)
	buf := left.ActiveBuffer()
	buf.Lines = []string{"foo = foo"}
	right.Editor.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
	})
	if !left.Editor.ApplyPluginEdit(&undo.InsertStringCommand{Line: 0, Col: 1, Text: "x"}) {
		t.Fatal("plugin edit did not change the buffer")
	}
	left.Editor.SyncPendingSnippets()
	if got := buf.Lines[0]; got != "fxoo = fxoo" {
		t.Fatalf("buffer = %q, want %q; peer=%+v", got, "fxoo = fxoo", right.Editor.snippets.top)
	}
	peer := right.Editor.snippets.top
	if peer == nil {
		t.Fatal("peer snippet session ended after mirror synchronization")
	}
	if !peer.rangesValid(buf.Lines) {
		t.Fatal("peer snippet ranges are invalid after mirror synchronization")
	}
	wantStops := []snippetStop{
		{index: 1, start: selection.Position{Line: 0, Col: 0}, end: selection.Position{Line: 0, Col: 4}},
		{index: 1, start: selection.Position{Line: 0, Col: 7}, end: selection.Position{Line: 0, Col: 11}},
	}
	if len(peer.stops) != len(wantStops) || peer.stops[0] != wantStops[0] || peer.stops[1] != wantStops[1] {
		t.Fatalf("peer stops = %+v, want %+v", peer.stops, wantStops)
	}
}

func TestSnippetPeerRangeKeepsReplacementAndShiftsEarlierEdits(t *testing.T) {
	tests := []struct {
		name       string
		leftStops  []SnippetStop
		wantBuffer string
		wantStart  int
		wantEnd    int
	}{
		{
			name: "edit before peer placeholder",
			leftStops: []SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
			},
			wantBuffer: "x = foo",
			wantStart:  4,
			wantEnd:    7,
		},
		{
			name: "replacement inside peer placeholder",
			leftStops: []SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
				{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
			},
			wantBuffer: "x = x",
			wantStart:  4,
			wantEnd:    5,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			left, right := sharedTestGroups(t)
			buf := left.ActiveBuffer()
			buf.Lines = []string{"foo = foo"}
			left.Editor.StartSnippet(tt.leftStops)
			right.Editor.StartSnippet([]SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
			})

			left.Editor.Selection.Start(0, 0)
			left.Editor.Cursor.Line, left.Editor.Cursor.Col = 0, 3
			left.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))

			if got := buf.Lines[0]; got != tt.wantBuffer {
				t.Fatalf("buffer = %q, want %q", got, tt.wantBuffer)
			}
			peer := right.activeTab().snippets.top
			if peer == nil || !peer.rangesValid(buf.Lines) || len(peer.stops) != 1 {
				t.Fatalf("peer snippet = %#v, want one valid stop", peer)
			}
			if got := peer.stops[0]; got.start.Col != tt.wantStart || got.end.Col != tt.wantEnd {
				t.Fatalf("peer stop = %+v, want columns %d..%d", got, tt.wantStart, tt.wantEnd)
			}
		})
	}
}

func TestUndoRedoClearsPeerSnippetStacks(t *testing.T) {
	left, right := sharedTestGroups(t)
	buf := left.ActiveBuffer()
	buf.Lines = []string{"foo"}
	left.Editor.Cursor.Line, left.Editor.Cursor.Col = 0, 3
	left.Editor.Selection.Clear()
	left.Editor.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "x"})
	start := func() {
		left.Editor.StartSnippet([]SnippetStop{
			{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 1},
		})
	}
	start()
	right.Undo()
	if left.activeTab().snippets.top != nil {
		t.Fatal("undo did not clear a peer snippet stack")
	}
	start()
	right.Redo()
	if left.activeTab().snippets.top != nil {
		t.Fatal("redo did not clear a peer snippet stack")
	}
}

func TestSnippetDeferredPeerMirrorStaysOutOfNextUndoEntry(t *testing.T) {
	left, right := sharedTestGroups(t)
	buf := left.ActiveBuffer()
	buf.Lines = []string{".foo = foo"}
	left.Editor.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 1, EndLine: 0, EndCol: 4},
		{Index: 1, StartLine: 0, StartCol: 7, EndLine: 0, EndCol: 10},
	})

	right.Editor.Selection.Start(0, 1)
	right.Editor.Cursor.Line, right.Editor.Cursor.Col = 0, 4
	right.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	right.SyncDocumentViews()
	if got := buf.Lines[0]; got != ".x = x" {
		t.Fatalf("buffer = %q, want %q", got, ".x = x")
	}
	right.Editor.Selection.Clear()
	right.Editor.Cursor.Line, right.Editor.Cursor.Col = 0, 0
	right.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "p", 0))
	if got := buf.Lines[0]; got != "p.x = x" {
		t.Fatalf("buffer = %q, want %q", got, "p.x = x")
	}
	right.Undo()
	if got := buf.Lines[0]; got != ".x = x" {
		t.Fatalf("buffer after undo = %q, want %q", got, ".x = x")
	}
}

func TestExternalUnmappedEditInvalidatesSharedSnippet(t *testing.T) {
	left, right := sharedTestGroups(t)
	buf := left.ActiveBuffer()
	buf.Lines = []string{"foo"}
	left.Editor.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
	})

	right.Editor.ExecCommand(&undo.JoinLineCommand{Line: 0})

	if left.activeTab().snippets.top != nil {
		t.Fatal("unmapped external edit did not invalidate the shared snippet session")
	}
}

func TestSnippetInsertAtChildStartKeepsEnclosingStart(t *testing.T) {
	e := newSnippetTestEditor("foo bar / foo bar")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 7},
		{Index: 2, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 3, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 0},
		{Index: 1, StartLine: 0, StartCol: 10, EndLine: 0, EndCol: 17},
	})
	pressSnippetKey(e, tcell.KeyTab)
	e.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "X"})
	e.SyncSnippets()
	if got := e.Buf.Lines[0]; got != "Xfoo bar / Xfoo bar" {
		t.Fatalf("buffer = %q, want %q", got, "Xfoo bar / Xfoo bar")
	}
	s := e.snippetTop()
	if s == nil {
		t.Fatal("snippet session ended")
	}
	if got := s.stops[0]; got.start.Line != 0 || got.start.Col != 0 || got.end.Col != 8 {
		t.Fatalf("parent stop = %+v, want 0..8", got)
	}
	if got := s.stops[2]; got.start.Col != 1 || got.end.Col != 1 {
		t.Fatalf("sibling stop = %+v, want column 1", got)
	}
}

func TestSnippetInsertAtPrecedingSiblingShiftsFollowingStop(t *testing.T) {
	e := newSnippetTestEditor("foo")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 0},
		{Index: 2, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 0, StartLine: 0, StartCol: 3, EndLine: 0, EndCol: 3},
	})
	e.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "X"})
	e.SyncSnippets()
	s := e.snippetTop()
	if s == nil {
		t.Fatal("snippet session ended")
	}
	if got := s.stops[1]; got.start.Col != 1 || got.end.Col != 4 {
		t.Fatalf("following stop = %+v, want columns 1..4", got)
	}
}

func TestSnippetInsertAtChildStartKeepsParentStart(t *testing.T) {
	e := newSnippetTestEditor("foo bar")
	e.StartSnippet([]SnippetStop{
		{Index: 2, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 7},
		{Index: 3, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 0, StartLine: 0, StartCol: 7, EndLine: 0, EndCol: 7},
	})
	pressSnippetKey(e, tcell.KeyTab)
	e.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "X"})
	e.SyncSnippets()
	s := e.snippetTop()
	if s == nil {
		t.Fatal("snippet session ended")
	}
	if got := s.stops[0]; got.start.Col != 0 || got.end.Col != 8 {
		t.Fatalf("parent stop = %+v, want columns 0..8", got)
	}
}

func TestNestedSnippetResumesParent(t *testing.T) {
	e := newSnippetTestEditor("outer inner tail")
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 12},
		{Index: 2, StartLine: 0, StartCol: 12, EndLine: 0, EndCol: 16},
	})
	e.Selection.Start(0, 6)
	e.Cursor.Line, e.Cursor.Col = 0, 11
	e.StartSnippet([]SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 11},
	})
	e.Selection.Start(0, 6)
	e.Cursor.Line, e.Cursor.Col = 0, 11
	pressSnippetKey(e, tcell.KeyTab)
	if !e.SnippetActive() || e.Cursor.Col != 16 || e.Selection.Anchor.Col != 12 {
		t.Fatalf("parent not resumed: active=%v cursor=%+v selection=%+v", e.SnippetActive(), e.Cursor, e.Selection)
	}
}
