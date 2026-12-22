package ui

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestAnnotationLineBgTintsLines(t *testing.T) {
	e := newRowsEditor([]string{"a", "b", "c"}, 20, 4)
	e.Cursor.Line = 2
	o := NewAnnotationOverlay()
	o.LineBg[1] = term.StyleDiffAdded
	e.SetDiffOverlay(o)
	grid := renderGrid(e)
	gutterW := e.GutterWidth()
	if got := grid[1][gutterW].BgStyle; got != term.StyleDiffAdded {
		t.Fatalf("tinted line bg = %v, want StyleDiffAdded", got)
	}
	if got := grid[0][gutterW].BgStyle; got == term.StyleDiffAdded {
		t.Fatal("untinted line got the tint")
	}
}

func TestAnnotationSpansHighlightPartOfALine(t *testing.T) {
	e := newRowsEditor([]string{"x", "a 世界 b", "c"}, 20, 4)
	o := NewAnnotationOverlay()
	o.LineBg[1] = term.StyleDiffAdded
	o.Spans[1] = []ColSpan{{Start: 2, End: 4, Style: term.StyleSearchMatch}}
	e.SetDiffOverlay(o)
	grid := renderGrid(e)
	gutterW := e.GutterWidth()
	// Columns 3 and 5 are covered by the wide runes drawn at 2 and 4.
	for x, want := range map[int]term.Style{0: term.StyleDiffAdded, 1: term.StyleDiffAdded, 2: term.StyleSearchMatch, 4: term.StyleSearchMatch, 6: term.StyleDiffAdded} {
		if got := grid[1][gutterW+x].BgStyle; got != want {
			t.Errorf("column %d bg = %v, want %v", x, got, want)
		}
	}
	e.Buf.InsertLine(0, "new")
	renderGrid(e)
	if got := e.DiffOverlay.Spans; len(got[2]) != 1 || len(got[1]) != 0 {
		t.Fatalf("span did not move with its line: %v", got)
	}
	if got := e.DiffOverlay.LineBg; !reflect.DeepEqual(got, map[int]term.Style{2: term.StyleDiffAdded}) {
		t.Fatalf("tint did not move with its line: %v", got)
	}
}

func TestAnnotationSpansDropWhenTheirLineIsEdited(t *testing.T) {
	e := newRowsEditor([]string{"abc", "def"}, 20, 4)
	o := NewAnnotationOverlay()
	o.Spans[0] = []ColSpan{{Start: 1, End: 2, Style: term.StyleSearchMatch}}
	o.Spans[1] = []ColSpan{{Start: 0, End: 1, Style: term.StyleSearchMatch}}
	e.SetDiffOverlay(o)
	e.Buf.InsertRune(0, 0, 'x')
	renderGrid(e)
	if got := e.DiffOverlay.Spans; len(got[0]) != 0 || len(got[1]) != 1 {
		t.Fatalf("spans = %v, want the edited line's span dropped and the other kept", got)
	}
}

func TestDecorationForegroundOverridesSyntaxHighlight(t *testing.T) {
	e := newRowsEditor([]string{"package main", "x"}, 40, 4)
	e.Cursor.Line = 1
	e.Highlighter = highlight.New("x.go")
	o := NewAnnotationOverlay()
	o.FgSpans[0] = []ColSpan{{Start: 0, End: 7, Style: term.StyleSyntaxFunction}}
	e.SetDiffOverlay(o)
	grid := renderGrid(e)
	gutterW := e.GutterWidth()
	if got := grid[0][gutterW].Style; got != term.StyleSyntaxFunction {
		t.Fatalf("foreground style = %v, want StyleSyntaxFunction", got)
	}
	if got := grid[0][gutterW].BgStyle; got != 0 {
		t.Fatalf("foreground span tinted the cell: %v", got)
	}
	// Past the span the grammar's own color still applies.
	if got := grid[0][gutterW+8].Style; got == term.StyleSyntaxFunction {
		t.Fatal("foreground span covered text past its end")
	}
}

func TestDecorationForegroundMovesAndDropsWithEdits(t *testing.T) {
	o := decorationOverlay([]Decoration{
		{StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3, Text: true, Foreground: true, Style: term.StyleSyntaxKeyword},
		{StartLine: 1, StartCol: 0, EndLine: 1, EndCol: 3, Text: true, Foreground: true, Style: term.StyleSyntaxString},
	}, []string{"abc", "def"}, 4)
	if len(o.Spans) != 0 {
		t.Fatalf("foreground decorations tinted lines: %v", o.Spans)
	}
	if len(o.FgSpans[1]) != 1 || o.FgSpans[1][0].Style != term.StyleSyntaxString {
		t.Fatalf("foreground spans = %v", o.FgSpans)
	}
	e := newRowsEditor([]string{"abc", "def"}, 20, 4)
	e.SetDiffOverlay(o)
	e.Buf.InsertLine(0, "new")
	renderGrid(e)
	if got := e.DiffOverlay.FgSpans; len(got[2]) != 1 || len(got[0]) != 0 {
		t.Fatalf("foreground span did not move with its line: %v", got)
	}
	e.Buf.InsertRune(2, 0, 'x')
	renderGrid(e)
	if got := e.DiffOverlay.FgSpans; len(got[2]) != 0 {
		t.Fatalf("foreground span survived an edit of its line: %v", got)
	}
}

func TestAnnotationsKeepGitGutterMarkers(t *testing.T) {
	e := newRowsEditor([]string{"a", "B", "c"}, 30, 6)
	e.LineNumbers = true
	e.GutterStyle = "compact"
	e.LineChanges = []diff.LineChangeKind{diff.LineUnchanged, diff.LineModified, diff.LineUnchanged}
	o := NewAnnotationOverlay()
	o.LineBg[0] = term.StyleDiffAdded
	e.SetDiffOverlay(o)
	grid := renderGrid(e)
	for y := range grid {
		if grid[y][0].Ch == '▎' {
			return
		}
	}
	t.Fatal("annotations hid the git gutter marker")
}

func TestDecorationOverlaySplitsTextRangesAndClampsToTheFile(t *testing.T) {
	o := decorationOverlay([]Decoration{
		{StartLine: 0, EndLine: 1, Style: term.StyleDiffAdded},
		{StartLine: 1, StartCol: 2, EndLine: 3, EndCol: 1, Text: true, Style: term.StyleSearchMatch},
		{StartLine: 4, StartCol: 3, EndLine: 4, EndCol: 3, Text: true, Style: term.StyleSearchMatch},
		{StartLine: 5, StartCol: 3, EndLine: 6, EndCol: 0, Text: true, Style: term.StyleSearchMatch},
		{StartLine: 8, EndLine: math.MaxInt32, Style: term.StyleDiffDeleted},
		{StartLine: 10, EndLine: 12, Style: term.StyleDiffDeleted},
	}, make([]string, 10), 4)
	if want := map[int]term.Style{0: term.StyleDiffAdded, 1: term.StyleDiffAdded, 8: term.StyleDiffDeleted, 9: term.StyleDiffDeleted}; !reflect.DeepEqual(o.LineBg, want) {
		t.Errorf("LineBg = %v, want %v", o.LineBg, want)
	}
	want := map[int][]ColSpan{
		1: {{Start: 2, End: math.MaxInt, Style: term.StyleSearchMatch}},
		2: {{Start: 0, End: math.MaxInt, Style: term.StyleSearchMatch}},
		3: {{Start: 0, End: 1, Style: term.StyleSearchMatch}},
		5: {{Start: 3, End: math.MaxInt, Style: term.StyleSearchMatch}},
	}
	if !reflect.DeepEqual(o.Spans, want) {
		t.Errorf("Spans = %v, want %v", o.Spans, want)
	}
}

func newDecoratedGroup(t *testing.T, files map[string]string) (*EditorGroupWidget, string) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return NewEditorGroupWidget(nil, 4, false, "extended"), dir
}

func openCommitted(t *testing.T, g *EditorGroupWidget, path string) {
	t.Helper()
	requireNoError(t, g.OpenFile(path))
	g.CommitActiveTab()
}

func tint(line int, style term.Style) Decoration {
	return Decoration{StartLine: line, EndLine: line, Style: style}
}

func TestDecorationsFollowTheirFileAcrossTabs(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "one\ntwo\n", "b.txt": "x\n"})
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	g.SetDecorations("p", b, []Decoration{tint(0, term.StyleDiffAdded)})
	openCommitted(t, g, a)
	if g.Editor.DiffOverlay != nil {
		t.Fatal("decorations of b.txt shown on a.txt")
	}
	openCommitted(t, g, b)
	if got := g.Editor.DiffOverlay; got == nil || got.LineBg[0] != term.StyleDiffAdded {
		t.Fatal("decorations set before b.txt opened were not applied")
	}
	g.SwitchToTabByPath(a)
	g.SetDecorations("p", a, []Decoration{tint(1, term.StyleDiffDeleted)})
	g.SwitchToTabByPath(b)
	g.SwitchToTabByPath(a)
	if got := g.Editor.DiffOverlay; got == nil || got.LineBg[1] != term.StyleDiffDeleted {
		t.Fatal("decorations lost after switching tabs")
	}
	g.SetDecorations("p", a, nil)
	if g.Editor.DiffOverlay != nil {
		t.Fatal("setting no decorations left an overlay")
	}
}

func TestDecorationSourcesMerge(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "one\ntwo\nthree\n"})
	a := filepath.Join(dir, "a.txt")
	openCommitted(t, g, a)
	g.SetDecorations("plugin:b", a, []Decoration{tint(0, term.StyleDiffDeleted), tint(1, term.StyleDiffDeleted)})
	g.SetDecorations("plugin:a", a, []Decoration{tint(1, term.StyleDiffAdded), tint(2, term.StyleDiffAdded)})
	want := map[int]term.Style{0: term.StyleDiffDeleted, 1: term.StyleDiffDeleted, 2: term.StyleDiffAdded}
	if got := g.Editor.DiffOverlay.LineBg; !reflect.DeepEqual(got, want) {
		t.Fatalf("merged tints = %v, want %v (later source wins)", got, want)
	}
	g.ClearDecorationsSource("plugin:b")
	want = map[int]term.Style{1: term.StyleDiffAdded, 2: term.StyleDiffAdded}
	if got := g.Editor.DiffOverlay.LineBg; !reflect.DeepEqual(got, want) {
		t.Fatalf("after clearing a source = %v, want %v", got, want)
	}
}

func TestDecorationSourcesKeepMovingWithEdits(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "one\ntwo\n"})
	a := filepath.Join(dir, "a.txt")
	openCommitted(t, g, a)
	g.SetDecorations("first", a, []Decoration{tint(1, term.StyleDiffAdded)})
	// More edits than the buffer's change log holds, each seen by the pane.
	for range 100 {
		g.Editor.Buf.InsertLine(0, "new")
		g.Editor.syncDiffOverlay()
	}
	g.Editor.Buf.InsertLine(0, "unrendered")
	g.SetDecorations("second", a, []Decoration{tint(0, term.StyleDiffDeleted)})
	want := map[int]term.Style{0: term.StyleDiffDeleted, 102: term.StyleDiffAdded}
	if got := g.Editor.DiffOverlay.LineBg; !reflect.DeepEqual(got, want) {
		t.Fatalf("tints = %v, want %v", got, want)
	}
}

func TestDecorationsOnInactiveTabFollowItsEdits(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "one\ntwo\n", "b.txt": "x\n"})
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	openCommitted(t, g, a)
	openCommitted(t, g, b)
	g.SetDecorations("p", a, []Decoration{tint(1, term.StyleDiffAdded)})
	g.tabs[g.tabIndexByPath(a)].Buf.InsertLine(0, "zero")
	g.SwitchToTabByPath(a)
	renderGrid(g.Editor)
	if got := g.Editor.DiffOverlay.LineBg; !reflect.DeepEqual(got, map[int]term.Style{2: term.StyleDiffAdded}) {
		t.Fatalf("tint = %v, want it on line 2 after the insert above", got)
	}
}

func TestDecorationTintGoesWithADeletedLine(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "l0\nl1\nl2\nl3\n"})
	a := filepath.Join(dir, "a.txt")
	openCommitted(t, g, a)
	g.SetDecorations("p", a, []Decoration{tint(1, term.StyleDiffAdded), tint(2, term.StyleDiffDeleted)})
	g.Editor.Buf.DeleteLine(1)
	renderGrid(g.Editor)
	if got := g.Editor.DiffOverlay.LineBg; !reflect.DeepEqual(got, map[int]term.Style{1: term.StyleDiffDeleted}) {
		t.Fatalf("tints = %v, want only l2's tint, now on line 1", got)
	}
}

func TestDecorationsOnLinesAReloadRemovesAreDropped(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "0\n1\n2\n3\n4\n5\n6\n"})
	a := filepath.Join(dir, "a.txt")
	openCommitted(t, g, a)
	g.SetDecorations("p", a, []Decoration{tint(1, term.StyleDiffAdded), tint(4, term.StyleDiffAdded), tint(5, term.StyleDiffDeleted)})
	if err := os.WriteFile(a, []byte("0\n1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.ReloadFile(a)
	renderGrid(g.Editor)
	if got := g.Editor.DiffOverlay.LineBg; !reflect.DeepEqual(got, map[int]term.Style{1: term.StyleDiffAdded}) {
		t.Fatalf("tints = %v, want only the tint on a line that still exists", got)
	}
}

func TestDecorationsDropWhenTooManyEditsGoUnseen(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "one\ntwo\n"})
	a := filepath.Join(dir, "a.txt")
	openCommitted(t, g, a)
	g.SetDecorations("p", a, []Decoration{
		tint(1, term.StyleDiffAdded),
		{StartLine: 1, EndLine: 1, GhostText: "expired"},
	})
	overlay := g.decoSources["p"][a].overlay
	for range 65 {
		g.Editor.Buf.InsertLine(0, "new")
	}
	g.Editor.SetRect(Rect{W: 30, H: 5})
	grid := renderGrid(g.Editor)
	if got := grid[1][g.Editor.GutterWidth()].BgStyle; got == term.StyleDiffAdded {
		t.Fatal("tint drawn on a line it never belonged to")
	}
	if len(overlay.GhostText) != 0 {
		t.Fatal("stale overlay still holds ghost text")
	}
	g.SetDecorations("q", a, []Decoration{tint(0, term.StyleDiffDeleted)})
	if got := g.Editor.DiffOverlay.LineBg; !reflect.DeepEqual(got, map[int]term.Style{0: term.StyleDiffDeleted}) {
		t.Fatalf("tints = %v, want the stale source dropped and the new one shown", got)
	}
}

func TestDecorationsFollowSaveAs(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "one\ntwo\n"})
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	openCommitted(t, g, a)
	g.SetDecorations("plugin:x", a, []Decoration{tint(1, term.StyleDiffAdded)})
	if !g.SaveAs(b) {
		t.Fatal("SaveAs failed")
	}
	g.ClearDecorationsSource("plugin:x")
	if g.Editor.DiffOverlay != nil {
		t.Fatalf("decorations left after their source was cleared: %v", g.Editor.DiffOverlay.LineBg)
	}
}

func TestDecorationsAreDroppedWhenATabClosesWithUnsavedEdits(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.txt": "one\ntwo\n", "b.txt": "x\n"})
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	openCommitted(t, g, b)
	openCommitted(t, g, a)
	g.SetDecorations("p", a, []Decoration{tint(0, term.StyleDiffAdded)})
	g.Editor.Buf.InsertLine(0, "new")
	g.Editor.Buf.Dirty = true
	renderGrid(g.Editor)
	g.CloseTab()
	openCommitted(t, g, a)
	if g.Editor.DiffOverlay != nil {
		t.Fatalf("tints = %v after reopening, want none", g.Editor.DiffOverlay.LineBg)
	}

	g.SetDecorations("p", a, []Decoration{tint(1, term.StyleDiffAdded)})
	g.CloseTab()
	openCommitted(t, g, a)
	if got := g.Editor.DiffOverlay; got == nil || !reflect.DeepEqual(got.LineBg, map[int]term.Style{1: term.StyleDiffAdded}) {
		t.Fatal("decorations of a tab closed without edits did not come back")
	}
}

func TestAnnotationReverseSwapsTextColorsOnly(t *testing.T) {
	e := newRowsEditor([]string{"x", "abc", "def"}, 20, 4)
	o := NewAnnotationOverlay()
	o.LineBg[1] = term.StyleReverse
	o.LineBg[2] = term.StyleDiffAdded
	o.Spans[2] = []ColSpan{{Start: 1, End: 2, Style: term.StyleReverse}}
	e.SetDiffOverlay(o)
	grid := renderGrid(e)
	gutterW := e.GutterWidth()
	for _, tc := range []struct {
		y, x     int
		reversed bool
	}{{1, 0, true}, {1, 2, true}, {1, 3, false}, {2, 0, false}, {2, 1, true}, {2, 2, false}} {
		cell := grid[tc.y][gutterW+tc.x]
		if got := cell.Attrs&term.CellAttrReverse != 0; got != tc.reversed {
			t.Errorf("row %d column %d reversed = %v, want %v", tc.y, tc.x, got, tc.reversed)
		}
		wantBg := term.StyleDefault
		if tc.y == 2 && !tc.reversed {
			wantBg = term.StyleDiffAdded
		}
		if cell.BgStyle != wantBg {
			t.Errorf("row %d column %d background = %v, want %v", tc.y, tc.x, cell.BgStyle, wantBg)
		}
	}
}

func TestAnnotationReverseKeepsTheActiveLinePastTheText(t *testing.T) {
	e := newRowsEditor([]string{"x", "abc", "def"}, 20, 4)
	e.Cursor.Line = 1
	o := NewAnnotationOverlay()
	o.LineBg[1] = term.StyleReverse
	e.SetDiffOverlay(o)
	grid := renderGrid(e)
	cell := grid[1][e.GutterWidth()+5]
	if cell.BgStyle != term.StyleActiveLine || cell.Attrs != 0 {
		t.Errorf("cell past the text = bg %v attrs %v, want the active line and no attrs", cell.BgStyle, cell.Attrs)
	}
}

func TestAnnotationHideKeepsTextPositionsAndBackgrounds(t *testing.T) {
	e := newRowsEditor([]string{"x", "abc", "a世界b"}, 20, 4)
	e.Cursor.Line = 1
	before := renderGrid(e)
	version := e.Buf.Version()
	o := NewAnnotationOverlay()
	o.LineBg[1] = term.StyleHide
	o.LineBg[2] = term.StyleHighlight
	o.Spans[2] = []ColSpan{{Start: 1, End: 3, Style: term.StyleHide}}
	e.SetDiffOverlay(o)
	grid := renderGrid(e)
	gutterW := e.GutterWidth()
	for y, row := range grid {
		for x, cell := range row {
			if cell.Ch != before[y][x].Ch {
				t.Errorf("row %d column %d changed its character", y, x)
			}
		}
	}
	for _, tc := range []struct {
		y, x   int
		hidden bool
		bg     term.Style
	}{
		{1, 0, true, term.StyleActiveLine},
		{1, 2, true, term.StyleActiveLine},
		{1, 3, false, term.StyleActiveLine},
		{2, 0, false, term.StyleHighlight},
		{2, 1, true, term.StyleHighlight},
		{2, 3, true, term.StyleHighlight},
		{2, 5, false, term.StyleHighlight},
	} {
		cell := grid[tc.y][gutterW+tc.x]
		if hidden := cell.Attrs&term.CellAttrHide != 0; hidden != tc.hidden || cell.BgStyle != tc.bg {
			t.Errorf("row %d column %d: hidden %v background %v, want %v/%v", tc.y, tc.x, hidden, cell.BgStyle, tc.hidden, tc.bg)
		}
	}
	if e.Buf.Version() != version || !reflect.DeepEqual(e.Buf.Lines, []string{"x", "abc", "a世界b"}) {
		t.Fatal("concealment changed the document")
	}
	e.SetDiffOverlay(nil)
	grid = renderGrid(e)
	for _, row := range grid {
		for _, cell := range row {
			if cell.Attrs&term.CellAttrHide != 0 {
				t.Fatal("clearing decorations left concealed text")
			}
		}
	}
}

func TestAnnotationHideYieldsToSelectionAndSearch(t *testing.T) {
	e := newRowsEditor([]string{"abc"}, 20, 2)
	o := NewAnnotationOverlay()
	o.LineBg[0] = term.StyleHide
	e.SetDiffOverlay(o)
	e.Selection.Start(0, 0)
	e.Cursor.Col = 1
	e.SearchMatches = []FindMatch{{Line: 0, Col: 1, Len: 1}}
	e.buildSearchIndex()
	grid := renderGrid(e)
	x := e.GutterWidth()
	if grid[0][x].BgStyle != term.StyleSelection || grid[0][x].Attrs&term.CellAttrHide != 0 {
		t.Fatal("selection did not take precedence over concealment")
	}
	if grid[0][x+1].Style != term.StyleSearchActive || grid[0][x+1].Attrs&term.CellAttrHide != 0 {
		t.Fatal("search did not take precedence over concealment")
	}
	if grid[0][x+2].Attrs&term.CellAttrHide == 0 {
		t.Fatal("unselected text outside the search match was revealed")
	}
}

func TestGhostTextMovesWithItsLineAndExpiresOnEdit(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"x.txt": "above\na\n"})
	path := filepath.Join(dir, "x.txt")
	openCommitted(t, g, path)
	e := g.Editor
	e.SetRect(Rect{W: 24, H: 6})
	e.Viewport.Width, e.Viewport.Height = 24, 6
	version := e.Buf.Version()
	g.SetDecorations("plugin:test", path, []Decoration{{StartLine: 1, EndLine: 1, GhostText: "界z"}})
	grid := renderGrid(e)
	x := e.GutterWidth() + 1
	if c := grid[1][x]; c.Ch != '界' || c.Style != term.StyleMuted || grid[1][x+2].Ch != 'z' {
		t.Fatalf("unexpected preview cells: %+v", grid[1][x:x+3])
	}
	if e.Buf.Version() != version || e.Buf.Lines[1] != "a" {
		t.Fatal("showing ghost text modified the buffer")
	}
	e.Buf.InsertLine(0, "new")
	if grid := renderGrid(e); grid[2][x].Ch != '界' {
		t.Fatal("preview lost its anchor after insertion above")
	}
	e.Buf.Splice(2, 1, "b")
	if got := renderRows(e)[2]; got != "b" {
		t.Fatalf("edited row still has a preview: %q", got)
	}
}

func TestSplitSelectionCursorsStayAtGhostTextAnchor(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"x.txt": "a\nbb\nccc"})
	path := filepath.Join(dir, "x.txt")
	openCommitted(t, g, path)
	e := g.Editor
	e.SetRect(Rect{W: 24, H: 6})
	g.SetDecorations("plugin:test", path, []Decoration{
		{StartLine: 0, EndLine: 0, GhostText: "hint"},
		{StartLine: 1, EndLine: 1, GhostText: "a preview wider than the pane"},
		{StartLine: 2, EndLine: 2, StartCol: 1, GhostAtCol: true, GhostText: "hint"},
	})
	selectRange(e, 0, 0, 2, 1)
	e.SplitSelectionToLines()
	grid := renderGrid(e)
	for y, want := range []int{1, 2, 1} {
		for x := range e.Viewport.Width {
			if (grid[y][e.GutterWidth()+x].Style == term.StyleReverse) != (x == want) {
				t.Fatalf("row %d col %d: expected one cursor at col %d", y, x, want)
			}
		}
	}
	if e.CursorX != e.GutterWidth()+1 {
		t.Fatalf("primary caret x = %d, want %d", e.CursorX, e.GutterWidth()+1)
	}
}

func TestGhostSourcesMergeByAnchor(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"x.txt": "abc"})
	path := filepath.Join(dir, "x.txt")
	openCommitted(t, g, path)
	g.SetDecorations("plugin:test", path, []Decoration{{GhostAtCol: true, StartCol: 1, GhostText: "plugin"}})
	g.SetDecorations("git:blame", path, []Decoration{{GhostText: "blame"}})
	g.SetDecorations("lsp:inlayHints", path, []Decoration{
		{GhostAtCol: true, GhostText: "first"},
		{GhostAtCol: true, StartCol: 1, GhostText: "second"},
	})
	want := []ghostText{{col: 0, text: "first"}, {col: 1, text: "plugin"}, {col: 3, text: "blame"}}
	if got := g.Editor.DiffOverlay.GhostText[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("merged previews = %+v", got)
	}
	g.ClearDecorationsSource("plugin:test")
	want[1].text = "second"
	if got := g.Editor.DiffOverlay.GhostText[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("after clearing plugin = %+v", got)
	}
}

func TestClippedBlamePreservesNewline(t *testing.T) {
	e := newRowsEditor([]string{"abc"}, 5, 1)
	ghosts := []ghostText{{col: 1, text: "x"}, {col: 3, text: "  界", noExtent: true}}
	cells, end := e.renderLineSegmentToScreen("abc", nil, "", 0, 4, 2, 5, ghosts)
	if end != 2 || cells[4].ch != ' ' {
		t.Fatalf("newline column = %d, edge cell = %q", end, cells[4].ch)
	}
}

func TestGhostTextClipsWideRuneAtPaneEdge(t *testing.T) {
	e := newRowsEditor([]string{"a"}, 2, 1)
	cells, _ := e.renderLineSegmentToScreen("a", nil, "", 0, 4, 0, 2, []ghostText{{col: 1, text: "界"}})
	if cells[1].ch != ' ' {
		t.Fatalf("clipped preview cell = %q", cells[1].ch)
	}
}

func TestGhostTextAtRuneColumn(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"x.txt": "界ab"})
	path := filepath.Join(dir, "x.txt")
	openCommitted(t, g, path)
	e := g.Editor
	e.SetRect(Rect{W: 24, H: 6})
	e.Viewport.Width, e.Viewport.Height = 24, 6
	e.Cursor.Col = 1
	g.SetDecorations("plugin:test", path, []Decoration{{StartCol: 1, GhostAtCol: true, GhostText: "X"}})

	grid := renderGrid(e)
	x := e.GutterWidth() + 2
	if grid[0][x].Ch != 'X' || grid[0][x].Style != term.StyleMuted || grid[0][x+1].Ch != 'a' {
		t.Fatalf("unexpected cells at the insertion: %+v", grid[0][x:x+2])
	}
	if e.CursorX != x || e.Buf.Lines[0] != "界ab" {
		t.Fatalf("cursor x = %d, buffer = %q", e.CursorX, e.Buf.Lines[0])
	}
	if _, col, ok := e.TextPosAt(x, 0); ok || col != 1 {
		t.Fatalf("ghost cell mapped to col %d, text = %v", col, ok)
	}
	if _, col, ok := e.TextPosAt(x+1, 0); !ok || col != 1 {
		t.Fatalf("shifted text mapped to col %d, text = %v", col, ok)
	}
	e.Cursor.Col = 2
	renderGrid(e)
	if e.CursorX != x+2 {
		t.Fatalf("cursor after preview at x = %d, want %d", e.CursorX, x+2)
	}
	e.FullLineSelection = false
	e.Selection.Start(0, 0)
	row := renderGrid(e)[0]
	for _, cellX := range []int{x - 2, x - 1, x + 1} {
		if row[cellX].BgStyle != term.StyleSelection {
			t.Fatalf("buffer cell at x=%d was not selected", cellX)
		}
	}
	if row[x].BgStyle == term.StyleSelection {
		t.Fatal("inline preview was selected")
	}
}

func TestSeveralGhostTextsOnOneLine(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"x.txt": "f(a, b)"})
	path := filepath.Join(dir, "x.txt")
	openCommitted(t, g, path)
	e := g.Editor
	e.SetRect(Rect{W: 32, H: 4})
	e.Viewport.Width, e.Viewport.Height = 32, 4
	g.SetDecorations("plugin:test", path, []Decoration{
		{StartCol: 2, GhostAtCol: true, GhostText: "x: "},
		{StartCol: 5, GhostAtCol: true, GhostText: "y: "},
	})

	if got := renderRows(e)[0]; got != "f(x: a, y: b)" {
		t.Fatalf("row with two previews = %q", got)
	}
	gutter := e.GutterWidth()
	if _, col, ok := e.TextPosAt(gutter+3, 0); ok || col != 2 {
		t.Fatalf("first preview mapped to col %d, text = %v", col, ok)
	}
	if _, col, ok := e.TextPosAt(gutter+9, 0); ok || col != 5 {
		t.Fatalf("second preview mapped to col %d, text = %v", col, ok)
	}
	if _, col, ok := e.TextPosAt(gutter+11, 0); !ok || col != 5 {
		t.Fatalf("shifted text mapped to col %d, text = %v", col, ok)
	}
	if line, col, offset, ok := e.PreviewAt(gutter+3, 0); !ok || line != 0 || col != 2 || offset != 1 {
		t.Fatalf("PreviewAt on the first preview = (%d, %d, %d, %v)", line, col, offset, ok)
	}
	if line, col, offset, ok := e.PreviewAt(gutter+10, 0); !ok || line != 0 || col != 5 || offset != 2 {
		t.Fatalf("PreviewAt on the second preview = (%d, %d, %d, %v)", line, col, offset, ok)
	}
	if _, _, _, ok := e.PreviewAt(gutter+1, 0); ok {
		t.Fatal("PreviewAt reported buffer text as a preview")
	}
	if _, _, _, ok := e.PreviewAt(gutter-1, 0); ok {
		t.Fatal("PreviewAt reported a gutter cell as a preview")
	}
	e.Cursor.Col = 6
	renderGrid(e)
	if e.CursorX != gutter+12 {
		t.Fatalf("cursor x = %d, want %d", e.CursorX, gutter+12)
	}
}

func TestWrappedGhostTextFitsOrIsOmitted(t *testing.T) {
	e := newRowsEditor([]string{"ab"}, 12, 3)
	e.WordWrap = true
	o := NewAnnotationOverlay()
	o.GhostText[0] = []ghostText{{col: 0, text: "<>"}}
	e.SetDiffOverlay(o)
	if got := renderRows(e)[0]; got != "<>ab" {
		t.Fatalf("preview that fits = %q, want %q", got, "<>ab")
	}

	// A preview wider than the row must not push source characters out of
	// the wrapped rows that follow.
	e.Buf.SetLine(0, "ABCDEFGHIJKLMNOP")
	o = NewAnnotationOverlay()
	o.GhostText[0] = []ghostText{{col: 0, text: "[a long preview]"}}
	e.SetDiffOverlay(o)
	rows := renderRows(e)
	joined := strings.Join(rows, "")
	if strings.Contains(joined, "[") {
		t.Fatalf("overflowing preview was drawn: %q", rows)
	}
	for _, ch := range "ABCDEFGHIJKLMNOP" {
		if !strings.Contains(joined, string(ch)) {
			t.Fatalf("source character %q vanished across wrapped rows: %q", ch, rows)
		}
	}
}

func TestPreviewWidthCountsTowardMaxLineWidthAndClamp(t *testing.T) {
	e := newRowsEditor([]string{"abc"}, 8, 3)
	renderGrid(e)
	if got := e.computeMaxLineWidth(); got != 3 {
		t.Fatalf("max line width without previews = %d, want 3", got)
	}

	o := NewAnnotationOverlay()
	o.GhostText[0] = []ghostText{{col: 0, text: "<hint>"}}
	e.SetDiffOverlay(o)
	if got := e.computeMaxLineWidth(); got != 9 {
		t.Fatalf("max line width with previews = %d, want 9", got)
	}
	e.Viewport.LeftCol = 99
	e.clampLeftCol()
	if want := 9 - e.Viewport.Width; e.Viewport.LeftCol != want {
		t.Fatalf("LeftCol = %d, want %d", e.Viewport.LeftCol, want)
	}
}

func TestPreviewWidthKeepsCaretRevealed(t *testing.T) {
	e := newRowsEditor([]string{"x"}, 16, 3)
	renderGrid(e)
	width := e.Viewport.Width
	line := strings.Repeat("a", width+3)
	e.Buf.SetLines([]string{line})
	e.Cursor.Line, e.Cursor.Col = 0, len(line)
	e.Viewport.LeftCol = 0
	e.EnsureCursorVisible()
	renderGrid(e)
	gutter := e.GutterWidth()
	caretX := func() int { return e.CursorX - e.GetRect().X - gutter }
	if x := caretX(); x < 0 || x >= width {
		t.Fatalf("caret x = %d, outside the %d-column text area", x, width)
	}

	// The preview before the caret shifts it right, so revealing it needs a
	// further LeftCol than the text alone would ask for.
	o := NewAnnotationOverlay()
	o.GhostText[0] = []ghostText{{col: 0, text: "XY"}}
	e.SetDiffOverlay(o)
	e.Viewport.LeftCol = 0
	e.EnsureCursorVisible()
	renderGrid(e)
	if got := e.Viewport.LeftCol; got != 6 {
		t.Fatalf("LeftCol with previews = %d, want 6", got)
	}
	if x := caretX(); x < 0 || x >= width {
		t.Fatalf("caret x = %d, outside the %d-column text area", x, width)
	}
}

func TestPreviewWidthCacheKeepsLinesOutsideTheViewport(t *testing.T) {
	// Only the first line is sampled; the third one is outside the viewport.
	e := newRowsEditor([]string{"ab", "cd", "ef"}, 10, 1)
	renderGrid(e)
	wide := func() *DiffOverlay {
		o := NewAnnotationOverlay()
		o.GhostText[2] = []ghostText{{col: 0, text: "01234567"}}
		return o
	}
	both := wide()
	both.GhostText[0] = []ghostText{{col: 0, text: "01234567"}}
	e.SetDiffOverlay(both)
	if got := e.computeMaxLineWidth(); got != 10 {
		t.Fatalf("width with two preview lines = %d, want 10", got)
	}

	// Line 0 loses its previews; the off-screen line keeps the extent.
	e.SetDiffOverlay(wide())
	if got := e.computeMaxLineWidth(); got != 10 {
		t.Fatalf("width after removing the visible line's previews = %d, want 10", got)
	}

	e.SetDiffOverlay(nil)
	if got := e.computeMaxLineWidth(); got != 2 {
		t.Fatalf("width after removing every preview = %d, want 2", got)
	}
}

func TestRemovingPreviewsClampsLeftCol(t *testing.T) {
	e := newRowsEditor([]string{"ab", "01234567"}, 10, 2)
	renderGrid(e)
	o := NewAnnotationOverlay()
	o.GhostText[0] = []ghostText{{col: 0, text: "0123456789"}}
	e.SetDiffOverlay(o)
	e.Viewport.LeftCol = 2
	e.clampLeftCol()
	if e.Viewport.LeftCol != 2 {
		t.Fatalf("LeftCol with previews = %d, want 2", e.Viewport.LeftCol)
	}

	e.SetDiffOverlay(nil)
	if got := e.computeMaxLineWidth(); got != 8 {
		t.Fatalf("width without previews = %d, want 8", got)
	}
	if e.Viewport.LeftCol != 0 {
		t.Fatalf("LeftCol after removing the previews = %d, want 0", e.Viewport.LeftCol)
	}
}

func TestRevealCursorIfNeededPreservesViewportWhileCaretIsVisible(t *testing.T) {
	line := strings.Repeat("a", 20)
	g, dir := newDecoratedGroup(t, map[string]string{"x.txt": line + "\n"})
	path := filepath.Join(dir, "x.txt")
	openCommitted(t, g, path)
	e := g.Editor
	e.SetRect(Rect{W: 16, H: 4})
	e.Viewport.Width, e.Viewport.Height = 16, 4
	e.Cursor.Line, e.Cursor.Col = 0, len(line)
	e.EnsureCursorVisible()
	left := e.Viewport.LeftCol
	if left == 0 {
		t.Fatalf("caret setup did not scroll: LeftCol = 0")
	}

	// This preview starts at the caret, so it does not move it.
	g.SetDecorations("plugin:test", path, []Decoration{{StartCol: len(line), GhostAtCol: true, GhostText: " (hint)"}})
	g.RevealCursorIfNeeded()
	if e.Viewport.LeftCol != left {
		t.Fatalf("viewport moved although the caret is visible: LeftCol = %d, want %d", e.Viewport.LeftCol, left)
	}

	// A preview in front of the caret pushes it past the right edge.
	g.SetDecorations("plugin:test", path, []Decoration{{StartCol: 0, GhostAtCol: true, GhostText: strings.Repeat("h", 8)}})
	if e.cursorInViewport() {
		t.Fatal("previews in front of the caret should put it outside the viewport")
	}
	g.RevealCursorIfNeeded()
	if e.Viewport.LeftCol == left {
		t.Fatal("caret was not revealed by scrolling")
	}
	if !e.cursorInViewport() {
		t.Fatal("caret is still outside the viewport after the reveal")
	}
}

func TestGhostTextPreservesIndentGuides(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"x.txt": "        a\n\n        b"})
	path := filepath.Join(dir, "x.txt")
	openCommitted(t, g, path)
	e := g.Editor
	e.SetRect(Rect{W: 24, H: 6})
	e.Viewport.Width, e.Viewport.Height = 24, 6
	e.TabSize = 4
	e.IndentGuides = true
	g.SetDecorations("plugin:test", path, []Decoration{{StartLine: 1, EndLine: 1, GhostText: "界"}})

	row := renderGrid(e)[1][e.GutterWidth():]
	if row[0].Ch != '界' || row[0].Style != term.StyleMuted || row[1].Ch != ' ' {
		t.Fatalf("indent guide overlaps ghost text: %+v", row[:2])
	}
	if x := 2 + e.resolveTabSize(); row[x].Style != term.StyleIndentGuideActive {
		t.Fatalf("expected active indent guide at column %d after ghost text: %+v", x, row[x])
	}
}

func TestPreviewRefreshPreservesEndOfLineCaretCell(t *testing.T) {
	for _, hint := range []string{"parameter: ", "変数: "} {
		e := newRowsEditor([]string{strings.Repeat("x", 40)}, 24, 3)
		renderGrid(e)
		o := NewAnnotationOverlay()
		o.GhostText[0] = []ghostText{{col: 0, text: hint}, {col: 20, text: hint}}
		e.SetDiffOverlay(o)
		e.Cursor.Col = len([]rune(e.Buf.Lines[0]))
		e.EnsureCursorVisible()
		for _, text := range []string{"", "QQQ"} {
			if text != "" {
				e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, text, 0))
			}
			e.SetDiffOverlay(o)
			renderGrid(e)
			x := e.CursorX - e.GetRect().X - e.GutterWidth()
			if x < 0 || x >= e.Viewport.Width {
				t.Fatalf("hint=%q text=%q: caret column %d outside width %d", hint, text, x, e.Viewport.Width)
			}
		}
	}
}

func TestArrivingPreviewsKeepCaretVisibleWhenScrollbarsAppear(t *testing.T) {
	e := newRowsEditor([]string{strings.Repeat("x", 18), "", ""}, 24, 3)
	renderGrid(e)
	e.Cursor.Col = 18
	e.EnsureCursorVisible()
	o := NewAnnotationOverlay()
	o.GhostText[0] = []ghostText{{col: 0, text: "parameter: "}, {col: 10, text: "parameter: "}}
	e.SetDiffOverlay(o)
	e.EnsureCursorVisible()
	renderGrid(e)
	x := e.CursorX - e.GetRect().X - e.GutterWidth()
	if x < 0 || x >= e.Viewport.Width {
		t.Fatalf("caret column %d outside narrowed width %d", x, e.Viewport.Width)
	}
}

func TestPreviewScrollbarKeepsLastRowVisible(t *testing.T) {
	e := newRowsEditor([]string{"x", "y", "abcdef"}, 8, 3)
	e.Cursor.Line = 2
	renderGrid(e)
	o := NewAnnotationOverlay()
	o.GhostText[2] = []ghostText{{col: 1, text: "XXXX"}}
	e.SetDiffOverlay(o)
	renderGrid(e)
	if e.Viewport.Height != 2 || e.Viewport.TopLine != 1 {
		t.Fatalf("height=%d top=%d, want 2 and 1", e.Viewport.Height, e.Viewport.TopLine)
	}
}

func TestWrappedMoveAcrossInlinePreviews(t *testing.T) {
	e := newRowsEditor([]string{"abcd", "abcdefgh", "abcdef"}, 12, 3)
	e.WordWrap = true
	o := NewAnnotationOverlay()
	o.GhostText[0] = []ghostText{{col: 1, text: "XXXX"}}
	o.GhostText[2] = []ghostText{{col: 2, text: "XX"}}
	e.SetDiffOverlay(o)
	renderGrid(e)
	e.Cursor.Col = 3
	for i, want := range []int{7, 5} {
		e.moveCursorRows(1)
		if e.Cursor.Line != i+1 || e.Cursor.Col != want {
			t.Fatalf("move to (%d,%d), want (%d,%d)", e.Cursor.Line, e.Cursor.Col, i+1, want)
		}
	}
	if _, col, goal := e.wrappedRowMove(1, 3, 1, -1); col != 2 || goal != 3 {
		t.Fatalf("landing inside preview col=%d goal=%d, want 2 and 3", col, goal)
	}
}

func TestPlainTextHidesOnlySemanticTokensAcrossSplits(t *testing.T) {
	left, right := sharedTestGroups(t)
	groups := []*EditorGroupWidget{left, right}
	path := left.ActiveFilePath()
	tokens := []Decoration{{Foreground: true, StartCol: 8, EndCol: 12, Style: term.StyleSyntaxNamespace}}
	for _, g := range groups {
		g.SetDecorations(SemanticTokensSource, path, tokens)
		g.SetDecorations("plugin:test", path, []Decoration{{Foreground: true, EndCol: 7, Style: term.StyleSyntaxFunction}})
	}
	check := func(want int) {
		t.Helper()
		for _, g := range groups {
			o := g.Editor.DiffOverlay
			if o == nil || len(o.FgSpans[0]) != want || o.FgSpans[0][want-1].Style != term.StyleSyntaxFunction {
				t.Fatalf("want %d spans including the plugin in both views, got %+v", want, o)
			}
		}
	}
	check(2)
	left.SetActiveLanguage(highlight.PlainText)
	check(1)
	for _, g := range groups {
		g.SetDecorations(SemanticTokensSource, path, tokens)
	}
	check(1)
	right.SetActiveLanguage("")
	check(2)
}

func TestSnapshotLanguagePreservesWorkingDecorations(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.go": "package a\n"})
	path := filepath.Join(dir, "a.go")
	openCommitted(t, g, path)
	g.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if !g.ActiveBuffer().Dirty {
		t.Fatal("working buffer was not edited")
	}
	g.SetDecorations("plugin:test", path, []Decoration{tint(0, term.StyleDiffAdded)})
	g.OpenBufferReadOnly("revision", path, []string{"package old"})
	g.SetActiveLanguage(highlight.PlainText)
	if g.Editor.DiffOverlay != nil {
		t.Fatal("snapshot inherited working decorations")
	}
	g.SwitchToTabByPath(path)
	g.SetDecorations("plugin:other", path, []Decoration{tint(1, term.StyleDiffDeleted)})
	if o := g.Editor.DiffOverlay; o == nil || o.LineBg[0] != term.StyleDiffAdded {
		t.Fatal("changing snapshot language removed the working decoration")
	}
}

func TestSnapshotDoesNotInheritClosedFileDecorations(t *testing.T) {
	g, dir := newDecoratedGroup(t, map[string]string{"a.go": "package a\n"})
	path := filepath.Join(dir, "a.go")
	openCommitted(t, g, path)
	g.SetDecorations("plugin:test", path, []Decoration{tint(0, term.StyleDiffAdded)})
	g.OpenBufferReadOnly("revision", path, []string{"package old"})
	g.SwitchToTabByPath(path)
	g.CloseTab()
	g.SetActiveLanguage(highlight.PlainText)
	if !g.IsActiveReadOnly() || g.Editor.DiffOverlay != nil {
		t.Fatal("snapshot inherited closed file decorations")
	}
	openCommitted(t, g, path)
	if o := g.Editor.DiffOverlay; o == nil || o.LineBg[0] != term.StyleDiffAdded {
		t.Fatal("reopened working file lost its decoration")
	}
	g.SetDecorations("plugin:test", path, nil)
	if g.Editor.DiffOverlay != nil {
		t.Fatal("clearing decorations targeted the earlier snapshot")
	}
}
