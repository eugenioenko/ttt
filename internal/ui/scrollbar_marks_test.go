package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/eugenioenko/ttt/internal/core/buffer"
	"github.com/eugenioenko/ttt/internal/core/cursor"
	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/core/fold"
	"github.com/eugenioenko/ttt/internal/core/undo"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/view"
	"github.com/eugenioenko/ttt/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

func TestScrollbarMarkSingleItemInHugeRangeStaysVisible(t *testing.T) {
	scrollbar := Scrollbar{Height: 10, TotalItems: 100000, Marks: []ScrollMark{{Item: 50000, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1}}}
	var marked []int
	for slot, style := range scrollbar.markSlots() {
		if style != term.StyleDefault {
			marked = append(marked, slot)
		}
	}
	if fmt.Sprint(marked) != "[40]" {
		t.Fatalf("marked slots = %v, want [40]", marked)
	}
}

func TestScrollbarMarkHigherRankWinsSharedSlot(t *testing.T) {
	scrollbar := Scrollbar{Height: 2, TotalItems: 400, Marks: []ScrollMark{
		{Item: 0, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
		{Item: 1, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 2, Count: 1, Style: term.StyleScrollMarkModified, Rank: 2},
	}}
	if got := scrollbar.markSlots()[0]; got != term.StyleScrollMarkDeleted {
		t.Fatalf("shared slot = %v, want deleted", got)
	}
}

func drawnSlots(t *testing.T, cell term.Cell) [cellSlots]term.Style {
	t.Helper()
	bg := cell.BgStyle
	switch bg {
	case term.StyleScrollbarFill:
		bg = term.StyleScrollbar
	case term.StyleScrollbarThumbFill:
		bg = term.StyleScrollbarThumb
	}
	for _, glyph := range legacyGlyphs {
		if glyph.ch == cell.Ch {
			return glyph.draw(cell.Style, bg)
		}
	}
	t.Fatalf("unknown track glyph %q", cell.Ch)
	return [cellSlots]term.Style{}
}

func slotPattern(marks map[int]term.Style) []term.Style {
	slots := make([]term.Style, cellSlots)
	for slot, style := range marks {
		slots[slot] = style
	}
	return slots
}

func TestScrollbarMarkCellReproducesPattern(t *testing.T) {
	track := term.StyleScrollbar
	added, modified, deleted := term.StyleScrollMarkAdded, term.StyleScrollMarkModified, term.StyleScrollMarkDeleted
	fullCell := func(style term.Style) map[int]term.Style {
		marks := map[int]term.Style{}
		for slot := range cellSlots {
			marks[slot] = style
		}
		return marks
	}
	cases := []struct {
		name   string
		glyphs []scrollGlyph
		marks  map[int]term.Style
	}{
		{"no marks", blockGlyphs, nil},
		{"full cell", blockGlyphs, fullCell(added)},
		{"top half", blockGlyphs, map[int]term.Style{0: modified, 1: modified, 2: modified, 3: modified}},
		{"bottom half", blockGlyphs, map[int]term.Style{4: deleted, 5: deleted, 6: deleted, 7: deleted}},
		{"top eighth", blockGlyphs, map[int]term.Style{0: added}},
		{"bottom eighth", blockGlyphs, map[int]term.Style{7: added}},
		{"bottom quarter", blockGlyphs, map[int]term.Style{6: modified, 7: modified}},
		{"two colors split", blockGlyphs, map[int]term.Style{0: added, 1: added, 2: added, 3: added, 4: modified, 5: modified, 6: modified, 7: modified}},
		{"thin bar row 3", legacyGlyphs, map[int]term.Style{3: added}},
		{"thin bar row 6", legacyGlyphs, map[int]term.Style{6: deleted}},
		{"upper quarter", legacyGlyphs, map[int]term.Style{0: modified, 1: modified}},
	}
	for _, testCase := range cases {
		want := slotPattern(testCase.marks)
		for slot := range want {
			if want[slot] == term.StyleDefault {
				want[slot] = track
			}
		}
		got := drawnSlots(t, markCell(track, slotPattern(testCase.marks), testCase.glyphs))
		if fmt.Sprint(got[:]) != fmt.Sprint(want) {
			t.Errorf("%s: drew %v, want %v", testCase.name, got, want)
		}
	}
}

func TestScrollbarMarkCellNeverHidesAMark(t *testing.T) {
	track := term.StyleScrollbarThumb
	added, deleted := term.StyleScrollMarkAdded, term.StyleScrollMarkDeleted
	for _, glyphs := range [][]scrollGlyph{blockGlyphs, legacyGlyphs} {
		for addedSlot := range cellSlots {
			for deletedSlot := range cellSlots {
				if addedSlot == deletedSlot {
					continue
				}
				marks := slotPattern(map[int]term.Style{addedSlot: added, deletedSlot: deleted})
				got := drawnSlots(t, markCell(track, marks, glyphs))
				if !slices.Contains(got[:], added) || !slices.Contains(got[:], deleted) {
					t.Fatalf("added at %d, deleted at %d: drew %v, a mark is hidden", addedSlot, deletedSlot, got)
				}
			}
		}
	}
}

func TestScrollbarMarkCellBlocksFallBackToNearestHalf(t *testing.T) {
	track := term.StyleScrollbar
	added := term.StyleScrollMarkAdded
	got := drawnSlots(t, markCell(track, slotPattern(map[int]term.Style{2: added}), blockGlyphs))
	if got[2] != added || got[6] != track {
		t.Fatalf("mid-top mark without legacy glyphs drew %v, want it in the top half", got)
	}
}

func newMarksTestEditor(lineCount int) *EditorPaneWidget {
	lines := make([]string, lineCount)
	for lineIdx := range lines {
		lines[lineIdx] = fmt.Sprintf("line %d", lineIdx)
	}
	buf := &buffer.Buffer{Lines: lines}
	return NewEditorPaneWidget(buf, &cursor.Cursor{}, &view.Viewport{Width: 40, Height: 10})
}

func TestEditorRendersGitChangeOnScrollbar(t *testing.T) {
	editor := newMarksTestEditor(200)
	changes := make([]diff.LineChangeKind, 200)
	changes[150] = diff.LineModified
	editor.LineChanges = changes
	editor.SetRect(Rect{W: 40, H: 10})

	grid := makeGrid(40, 10)
	editor.Render(NewRenderSurface(grid, Rect{W: 40, H: 10}))

	// TotalItems = 200+10-1 = 209, 80 slots: line 150 -> slot 57, row 7.
	for row := range 10 {
		slots := drawnSlots(t, grid[row][39])
		if marked := slices.Contains(slots[:], term.StyleScrollMarkModified); marked != (row == 7) {
			t.Fatalf("scrollbar row %d = %+v, want the modified mark only on row 7", row, grid[row][39])
		}
	}
}

func TestGitScrollMarksMergeRuns(t *testing.T) {
	editor := newMarksTestEditor(10)
	editor.LineChanges = []diff.LineChangeKind{0, 1, 1, 1, 2, 0, 1, 0, 0, 3}
	got := editor.gitScrollMarks(editor.rowLayout(40))
	want := []ScrollMark{
		{Item: 1, Count: 3, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 4, Count: 1, Style: term.StyleScrollMarkModified, Rank: 2},
		{Item: 6, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 9, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks = %v, want %v", got, want)
	}
}

func TestGitScrollMarksAttributeFoldedChangesToHeader(t *testing.T) {
	editor := newMarksTestEditor(10)
	editor.Folds = fold.NewState()
	editor.Folds.SetRanges([]fold.Range{{StartLine: 2, EndLine: 6}})
	editor.Folds.Toggle(2)
	changes := make([]diff.LineChangeKind, 10)
	changes[4] = diff.LineAdded
	changes[5] = diff.LineDeleted
	changes[8] = diff.LineModified
	editor.LineChanges = changes

	got := editor.gitScrollMarks(editor.rowLayout(40))
	want := []ScrollMark{
		{Item: 2, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
		{Item: 4, Count: 1, Style: term.StyleScrollMarkModified, Rank: 2},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks = %v, want %v", got, want)
	}
}

func TestGitScrollMarksSkipAFileThatIsOneChange(t *testing.T) {
	editor := newMarksTestEditor(5)
	editor.LineChanges = slices.Repeat([]diff.LineChangeKind{diff.LineAdded}, 5)
	if got := editor.gitScrollMarks(editor.rowLayout(40)); got != nil {
		t.Fatalf("new file marks = %v, want none", got)
	}
	editor.LineChanges = slices.Concat(editor.LineChanges[:4], []diff.LineChangeKind{diff.LineUnchanged})
	if got := editor.gitScrollMarks(editor.rowLayout(40)); len(got) != 1 {
		t.Fatalf("partly added file marks = %v, want one", got)
	}
}

func TestGitScrollMarksUseVisualRowsUnderWordWrap(t *testing.T) {
	editor := newMarksTestEditor(3)
	editor.WordWrap = true
	editor.Buf.Lines = []string{"aaaa bbbb cccc dddd", "short", "x"}
	editor.LineChanges = []diff.LineChangeKind{diff.LineModified, 0, diff.LineAdded}

	got := editor.gitScrollMarks(editor.rowLayout(5))
	firstLineRows := wrapLineVisualRows(editor.Buf.Lines[0], 5, editor.resolveTabSize(), false)
	want := []ScrollMark{
		{Item: 0, Count: firstLineRows, Style: term.StyleScrollMarkModified, Rank: 2},
		{Item: firstLineRows + 1, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
	}
	if firstLineRows < 2 || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks = %v, want %v", got, want)
	}
}

func TestGitScrollMarksToleratesChangesShorterThanBuffer(t *testing.T) {
	editor := newMarksTestEditor(10)
	editor.Folds = fold.NewState()
	editor.Folds.SetRanges([]fold.Range{{StartLine: 1, EndLine: 3}})
	editor.Folds.Toggle(1)
	editor.LineChanges = []diff.LineChangeKind{0, 0, diff.LineAdded}

	got := editor.gitScrollMarks(editor.rowLayout(40))
	want := []ScrollMark{{Item: 1, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks = %v, want %v", got, want)
	}
}

func TestGitScrollMarksFoldHeaderKeepsTheHigherRankedChange(t *testing.T) {
	editor := newMarksTestEditor(10)
	editor.Folds = fold.NewState()
	editor.Folds.SetRanges([]fold.Range{{StartLine: 2, EndLine: 6}})
	editor.Folds.Toggle(2)
	changes := make([]diff.LineChangeKind, 10)
	changes[3] = diff.LineDeleted
	changes[4] = diff.LineAdded
	changes[6] = diff.LineAdded
	changes[7] = diff.LineAdded
	editor.LineChanges = changes

	got := editor.gitScrollMarks(editor.rowLayout(40))
	want := []ScrollMark{
		{Item: 2, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
		{Item: 3, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks = %v, want %v", got, want)
	}
}

func TestGitScrollMarksKeepTheirIndexWhileTyping(t *testing.T) {
	editor := newMarksTestEditor(10)
	changes := make([]diff.LineChangeKind, 10)
	changes[6] = diff.LineModified
	editor.LineChanges = changes
	editor.gitScrollMarks(editor.rowLayout(40))
	runs := unsafe.SliceData(editor.gitChanges.runs)

	editor.exec(&undo.InsertRuneCommand{Line: 2, Col: 0, Rune: 'x'})
	editor.gitScrollMarks(editor.rowLayout(40))
	if unsafe.SliceData(editor.gitChanges.runs) != runs {
		t.Fatal("typing rebuilt the change index")
	}

	changes = slices.Clone(changes)
	changes[2] = diff.LineAdded
	editor.LineChanges = changes
	got := editor.gitScrollMarks(editor.rowLayout(40))
	want := []ScrollMark{
		{Item: 2, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 6, Count: 1, Style: term.StyleScrollMarkModified, Rank: 2},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks after new gutter changes = %v, want %v", got, want)
	}
}

func TestGitScrollMarksFollowDiffOverlayEdits(t *testing.T) {
	editor := newRowsEditor([]string{"a", "b", "c"}, 40, 10)
	editor.SetDiffOverlay(&DiffOverlay{Kinds: []diff.LineKind{diff.Context, diff.Added, diff.Context}, ScrollMarks: true})
	editor.gitScrollMarks(editor.rowLayout(40))

	editor.exec(&undo.InsertRuneCommand{Line: 2, Col: 0, Rune: 'x'})
	got := editor.gitScrollMarks(editor.rowLayout(40))
	want := []ScrollMark{{Item: 1, Count: 2, Style: term.StyleScrollMarkAdded, Rank: 1}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks after typing on an unchanged line = %v, want %v", got, want)
	}

	editor.exec(&undo.InsertLineCommand{Idx: 0, Text: "new"})
	got = editor.gitScrollMarks(editor.rowLayout(40))
	want = []ScrollMark{
		{Item: 0, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 2, Count: 2, Style: term.StyleScrollMarkAdded, Rank: 1},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks after inserting a line = %v, want %v", got, want)
	}
}

func TestGitScrollMarksSkipFillersMovedIntoARun(t *testing.T) {
	editor := newRowsEditor([]string{"a", "b", "c", "d", "e"}, 40, 10)
	editor.SetDiffOverlay(&DiffOverlay{Kinds: []diff.LineKind{diff.Added, diff.Added, diff.Added, diff.Added, diff.Context}, ScrollMarks: true})
	editor.gitScrollMarks(editor.rowLayout(40))

	editor.addFillers(2, 1)
	got := editor.gitScrollMarks(editor.rowLayout(40))
	want := []ScrollMark{
		{Item: 0, Count: 2, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 3, Count: 2, Style: term.StyleScrollMarkAdded, Rank: 1},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("marks = %v, want %v", got, want)
	}
}

func TestEditorOmitsScrollbarGitMarksWhenDisabled(t *testing.T) {
	editor := newMarksTestEditor(200)
	editor.ScrollbarGitMarks = false
	changes := make([]diff.LineChangeKind, 200)
	changes[150] = diff.LineModified
	editor.LineChanges = changes
	editor.SetRect(Rect{W: 40, H: 10})

	grid := makeGrid(40, 10)
	editor.Render(NewRenderSurface(grid, Rect{W: 40, H: 10}))

	if editor.scrollbar.Marks != nil {
		t.Fatalf("marks = %v, want none while disabled", editor.scrollbar.Marks)
	}
	for row := range 10 {
		if slots := drawnSlots(t, grid[row][39]); slices.Contains(slots[:], term.StyleScrollMarkModified) {
			t.Fatalf("scrollbar row %d = %+v, want no mark while disabled", row, grid[row][39])
		}
	}
}

func marksTestDiffEditor(t *testing.T) *DiffEditorWidget {
	t.Helper()
	var text strings.Builder
	text.WriteString("--- a/test.go\n+++ b/test.go\n@@ -1,40 +1,40 @@\n")
	for line := range 40 {
		switch line {
		case 10:
			text.WriteString("-gone\n")
		case 30:
			text.WriteString("+added\n")
		default:
			fmt.Fprintf(&text, " line %d\n", line)
		}
	}
	return NewDiffEditorWidget("test.go", diff.Parse(text.String()), nil, nil, false)
}

func TestDiffScrollMarksOffByDefault(t *testing.T) {
	d := marksTestDiffEditor(t)
	renderDiffEditor(d, 60, 10)
	if d.left.scrollbar.Marks != nil || d.right.scrollbar.Marks != nil {
		t.Fatalf("marks = %v / %v, want none by default", d.left.scrollbar.Marks, d.right.scrollbar.Marks)
	}
}

func TestDiffScrollMarksSplitPanesMarkTheirOwnSide(t *testing.T) {
	d := marksTestDiffEditor(t)
	d.SetDiffScrollMarks(true, false)
	renderDiffEditor(d, 60, 10)
	wantLeft := []ScrollMark{{Item: 10, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3}}
	wantRight := []ScrollMark{{Item: 30, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1}}
	if fmt.Sprint(d.left.scrollbar.Marks) != fmt.Sprint(wantLeft) || fmt.Sprint(d.right.scrollbar.Marks) != fmt.Sprint(wantRight) {
		t.Fatalf("marks = %v / %v, want %v / %v", d.left.scrollbar.Marks, d.right.scrollbar.Marks, wantLeft, wantRight)
	}
}

func TestDiffScrollMarksUnifiedMarksDeletedPhantomRows(t *testing.T) {
	d := marksTestDiffEditor(t)
	d.SetDiffScrollMarks(true, false)
	d.SetUnified(true)
	grid := renderDiffEditor(d, 60, 10)
	want := []ScrollMark{
		{Item: 10, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
		{Item: 30, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
	}
	if fmt.Sprint(d.unified.scrollbar.Marks) != fmt.Sprint(want) {
		t.Fatalf("marks = %v, want %v", d.unified.scrollbar.Marks, want)
	}
	marked := false
	for row := range 10 {
		slots := drawnSlots(t, grid[row][59])
		marked = marked || slices.Contains(slots[:], term.StyleScrollMarkAdded)
	}
	if !marked {
		t.Fatal("expected the added row drawn on the unified scrollbar")
	}
}

func TestDiffScrollMarksCountWrappedDeletedRows(t *testing.T) {
	var text strings.Builder
	text.WriteString("--- a/test.go\n+++ b/test.go\n@@ -1,40 +1,39 @@\n")
	for line := range 40 {
		if line == 5 {
			text.WriteString("-" + strings.Repeat("word ", 30) + "\n")
			continue
		}
		fmt.Fprintf(&text, " line %d\n", line)
	}
	d := NewDiffEditorWidget("test.go", diff.Parse(text.String()), nil, nil, false)
	d.SetDiffScrollMarks(true, false)
	d.SetUnified(true)
	d.SetWrapped(true)
	renderDiffEditor(d, 40, 10)
	marks := d.unified.scrollbar.Marks
	if len(marks) != 1 || marks[0].Item != 5 || marks[0].Count < 2 || marks[0].Style != term.StyleScrollMarkDeleted {
		t.Fatalf("marks = %v, want one deleted mark at row 5 spanning its wrapped rows", marks)
	}
}

func markClickScrollbar() *Scrollbar {
	return &Scrollbar{Height: 10, TotalItems: 1000, Marks: []ScrollMark{
		{Item: 700, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 715, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
	}}
}

func pressScrollbar(s *Scrollbar, y int, btn tcell.ButtonMask) (int, bool) {
	return s.HandleEvent(tcell.NewEventMouse(s.X, s.Y+y, btn, tcell.ModNone))
}

func TestScrollbarClickOnMarkScrollsToItAndStaysThere(t *testing.T) {
	s := markClickScrollbar()
	// Both marks share row 7 (slots 56 and 57); the deleted one ranks higher.
	top, consumed := pressScrollbar(s, 7, tcell.Button1)
	if !consumed || top != 715-markClickContext {
		t.Fatalf("click on the marked row = (%d, %v), want (%d, true)", top, consumed, 715-markClickContext)
	}
	if top, _ := pressScrollbar(s, 2, tcell.Button1); top != 715-markClickContext {
		t.Fatalf("moving with the button held scrolled to %d, want to stay at %d", top, 715-markClickContext)
	}
	pressScrollbar(s, 2, tcell.ButtonNone)
	if top, _ := pressScrollbar(s, 2, tcell.Button1); top != s.posToTopItem(2) {
		t.Fatalf("a new click on an unmarked row after release = %d, want the proportional %d", top, s.posToTopItem(2))
	}
}

func TestScrollbarClickOnThumbOverMarkStillDrags(t *testing.T) {
	s := markClickScrollbar()
	s.TopItem = 770
	if thumbTop, _ := s.ThumbPos(); thumbTop != 7 {
		t.Fatalf("thumb top = %d, want 7 so it covers the marks", thumbTop)
	}
	top, consumed := pressScrollbar(s, 7, tcell.Button1)
	if !consumed || top != 770 || !s.IsDragging() {
		t.Fatalf("click on the thumb = (%d, %v), dragging %v; want (770, true) and a drag", top, consumed, s.IsDragging())
	}
}

func TestScrollbarThumbStaysVisibleOverMarks(t *testing.T) {
	s := &Scrollbar{Height: 10, TotalItems: 20, Marks: []ScrollMark{
		{Item: 0, Count: 2, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 1, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
	}}
	grid := makeGrid(1, 10)
	s.Render(NewRenderSurface(grid, Rect{W: 1, H: 10}), 0, 0)
	want := term.Cell{Ch: '▐', Style: term.StyleScrollMarkDeleted, BgStyle: term.StyleScrollbarThumbFill}
	if grid[0][0] != want {
		t.Fatalf("thumb row over marks = %+v, want %+v", grid[0][0], want)
	}
	if want := (term.Cell{Ch: '█', Style: term.StyleScrollbarThumb}); grid[1][0] != want {
		t.Fatalf("unmarked thumb row = %+v, want %+v", grid[1][0], want)
	}
}

func TestScrollbarClickOnUnmarkedTrackScrollsProportionally(t *testing.T) {
	s := markClickScrollbar()
	top, consumed := pressScrollbar(s, 3, tcell.Button1)
	if !consumed || top != s.posToTopItem(3) || !s.IsDragging() {
		t.Fatalf("click on an unmarked row = (%d, %v), dragging %v; want (%d, true) and a drag", top, consumed, s.IsDragging(), s.posToTopItem(3))
	}
}

func clickScrollbarMark(t *testing.T, e *EditorPaneWidget, style term.Style) []string {
	t.Helper()
	r := e.GetRect()
	grid := makeGrid(r.W, r.H)
	e.Render(NewRenderSurface(grid, Rect{W: r.W, H: r.H}))
	sb := e.scrollbar
	for y := range sb.Height {
		if slots := drawnSlots(t, grid[sb.Y+y][sb.X]); slices.Contains(slots[:], style) {
			e.HandleEvent(tcell.NewEventMouse(sb.X, sb.Y+y, tcell.Button1, tcell.ModNone))
			e.HandleEvent(tcell.NewEventMouse(sb.X, sb.Y+y, tcell.ButtonNone, tcell.ModNone))
			return renderRows(e)
		}
	}
	t.Fatalf("no %v mark drawn on the scrollbar", style)
	return nil
}

func markClickEditor(width int, changed int) *EditorPaneWidget {
	lines := make([]string, 2000)
	for i := range lines {
		lines[i] = fmt.Sprintf("L%04d %s", i, strings.Repeat("x", 20))
	}
	e := newRowsEditor(lines, width, 10)
	changes := make([]diff.LineChangeKind, len(lines))
	changes[changed] = diff.LineModified
	e.LineChanges = changes
	return e
}

func rowsShow(rows []string, prefix string) bool {
	return slices.ContainsFunc(rows, func(row string) bool { return strings.HasPrefix(row, prefix) })
}

func TestEditorClickOnScrollbarMarkShowsTheChange(t *testing.T) {
	e := markClickEditor(60, 1500)
	if rows := clickScrollbarMark(t, e, term.StyleScrollMarkModified); !rowsShow(rows, "L1500") {
		t.Fatalf("after clicking the mark the screen shows %q, want line 1500", rows)
	}
}

func TestEditorClickOnScrollbarMarkShowsTheChangeWithWrap(t *testing.T) {
	e := markClickEditor(12, 1500)
	e.WordWrap = true
	if rows := clickScrollbarMark(t, e, term.StyleScrollMarkModified); !rowsShow(rows, "L1500") {
		t.Fatalf("after clicking the mark the screen shows %q, want line 1500", rows)
	}
}

func TestEditorClickOnScrollbarMarkShowsTheFoldHeader(t *testing.T) {
	e := markClickEditor(60, 1500)
	e.Folds = fold.NewState()
	e.Folds.SetRanges([]fold.Range{{StartLine: 1300, EndLine: 1700}})
	e.Folds.Toggle(1300)
	if rows := clickScrollbarMark(t, e, term.StyleScrollMarkModified); !rowsShow(rows, "L1300") {
		t.Fatalf("after clicking the mark the screen shows %q, want the fold header at line 1300", rows)
	}
}

func TestScrollbarStylesPreserveGitMarks(t *testing.T) {
	cells := [][]term.Cell{{{}}, {{}}, {{}}}
	surface := NewRenderSurface(cells, Rect{W: 1, H: 3})
	surface.frame = &renderFrame{}
	bar := Scrollbar{Height: 3, TotalItems: 30, Marks: []ScrollMark{
		{Item: 0, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 10, Count: 1, Style: term.StyleScrollMarkModified, Rank: 2},
		{Item: 15, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
	}}
	for _, style := range []widgets.ScrollbarStyle{widgets.ScrollbarSlim, widgets.ScrollbarThin, widgets.ScrollbarMinimal} {
		surface.frame.scrollbarStyle = style
		bar.Render(surface, 0, 0)
		if style == widgets.ScrollbarSlim {
			if c := cells[0][0]; c.Ch != '▐' || c.Style != term.StyleScrollMarkAdded || c.BgStyle != term.StyleScrollbarThumbFill {
				t.Fatalf("marked slim thumb = %+v", c)
			}
		} else if c := cells[0][0]; c.Ch != '┃' || c.Style != term.StyleGutterAdded {
			t.Fatalf("marked thumb for style %d = %+v", style, c)
		}
		if c := cells[1][0]; c.Ch != '│' || c.Style != term.StyleGutterDeleted {
			t.Fatalf("marked track for style %d = %+v", style, c)
		}
	}
	surface.frame.pointerSeen = true
	bar.Render(surface, 0, 0)
	if c := cells[0][0]; c.Ch != '▐' || c.BgStyle != term.StyleScrollbarThumbFill {
		t.Fatalf("hovered thumb = %+v", c)
	}
	if top, consumed := bar.HandleEvent(tcell.NewEventMouse(0, 1, tcell.Button1, tcell.ModNone)); !consumed || top != 15-markClickContext {
		t.Fatalf("mark click = %d, %v", top, consumed)
	}
}
