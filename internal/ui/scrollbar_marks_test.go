package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/cursor"
	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/core/fold"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/view"

	"github.com/gdamore/tcell/v3"
)

// cellShowsMark reports whether a track cell paints style at all: a cell holds
// two colors, and markCell never hides a mark's color entirely.
func cellShowsMark(cell term.Cell, style term.Style) bool {
	return cell.Style == style || cell.BgStyle == style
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
		if marked := cellShowsMark(grid[row][39], term.StyleScrollMarkModified); marked != (row == 7) {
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
		if cellShowsMark(grid[row][39], term.StyleScrollMarkModified) {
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
		marked = marked || cellShowsMark(grid[row][59], term.StyleScrollMarkAdded)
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

func clickScrollbarMark(t *testing.T, e *EditorPaneWidget, style term.Style) []string {
	t.Helper()
	r := e.GetRect()
	grid := makeGrid(r.W, r.H)
	e.Render(NewRenderSurface(grid, Rect{W: r.W, H: r.H}))
	sb := e.scrollbar
	for y := range sb.Height {
		if cellShowsMark(grid[sb.Y+y][sb.X], style) {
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
