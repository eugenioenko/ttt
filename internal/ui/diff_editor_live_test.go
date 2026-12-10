package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/core/fold"
	"github.com/eugenioenko/ttt/internal/core/undo"
	"github.com/eugenioenko/ttt/internal/term"

	"github.com/gdamore/tcell/v3"
)

type liveDiffFixture struct {
	d    *DiffEditorWidget
	e    *EditorPaneWidget
	w, h int
}

func newLiveDiffFixture(t *testing.T, old, cur []string, mode DiffMode, w, h int) *liveDiffFixture {
	t.Helper()
	e := newRowsEditor(cur, w, h)
	e.LineNumbers = true
	e.Undo = &undo.UndoStack{}
	d := NewEditableDiffWidget("f.txt", old, diff.FullDiffLines(old, cur))
	d.SetMode(mode)
	d.bind(e)
	d.SetRect(Rect{X: 0, Y: 0, W: w, H: h})
	return &liveDiffFixture{d: d, e: e, w: w, h: h}
}

func (f *liveDiffFixture) render() []string {
	f.d.bind(f.e)
	grid := makeGrid(f.w, f.h)
	f.d.Render(NewRenderSurface(grid, Rect{X: 0, Y: 0, W: f.w, H: f.h}))
	rows := make([]string, f.h)
	for y := range grid {
		var sb strings.Builder
		for _, c := range grid[y] {
			sb.WriteRune(c.Ch)
		}
		rows[y] = sb.String()
	}
	return rows
}

func (f *liveDiffFixture) key(k tcell.Key) {
	f.d.HandleEvent(tcell.NewEventKey(k, "", tcell.ModNone))
	f.render()
}

func TestEditableDiffResizeKeepsLiveFollowerScrollSynchronized(t *testing.T) {
	lines := []string{strings.Repeat("x", 30)}
	f := newLiveDiffFixture(t, lines, lines, DiffModeSplit, 49, 4)
	f.d.SetFocused(true)
	f.render()
	f.e.Cursor.Col = f.e.Viewport.Width - 1
	f.d.focusLeft = true
	f.w -= 2
	f.render()
	if f.e.Viewport.LeftCol != f.d.left.Viewport.LeftCol {
		t.Fatalf("live follower scrolled independently: left=%d right=%d", f.d.left.Viewport.LeftCol, f.e.Viewport.LeftCol)
	}
	if f.e.Passive {
		t.Fatal("live follower lost active-line and search rendering")
	}
}

func TestEditableDiffSelectionAcrossPaneFocus(t *testing.T) {
	f := newLiveDiffFixture(t, []string{"old value"}, []string{"new value"}, DiffModeSplit, 100, 10)
	f.render()
	f.e.Selection.Start(0, 0)
	f.e.Cursor.Col = 9
	f.d.focusLeft = true
	if text := f.d.SelectedText(); text != "new value" || !f.e.Selection.Active {
		t.Fatalf("live selection after focus change: text=%q active=%v", text, f.e.Selection.Active)
	}
	if text := f.d.CopySelection(); text != "new value" || f.e.Selection.Active {
		t.Fatalf("copy live selection: text=%q active=%v", text, f.e.Selection.Active)
	}
	f.e.Selection.Start(0, 0)
	f.e.Cursor.Col = 9
	r := f.d.left.GetRect()
	f.d.HandleEvent(tcell.NewEventMouse(r.X+5, r.Y, tcell.Button1, 0))
	f.d.HandleEvent(tcell.NewEventMouse(r.X+5, r.Y, tcell.ButtonNone, 0))
	if f.e.Selection.Active {
		t.Fatal("starting a base-pane selection retained the live-pane selection")
	}
}

func TestEditableDiffUnifiedSelectionExcludesHiddenBase(t *testing.T) {
	f := newLiveDiffFixture(t, []string{"old value"}, []string{"new value"}, DiffModeSplit, 100, 10)
	f.render()
	f.d.left.Selection.Start(0, 0)
	f.d.left.Cursor.Col = 9
	f.d.focusLeft = true
	f.d.SetMode(DiffModeUnified)
	f.render()
	if text := f.d.SelectedText(); text != "" {
		t.Fatalf("unified selection included hidden base text: %q", text)
	}
	if text := f.d.CopySelection(); text != "" {
		t.Fatalf("unified copy included hidden base text: %q", text)
	}
	f.e.Selection.Start(0, 0)
	f.e.Cursor.Col = 9
	if text := f.d.SelectedText(); text != "new value" {
		t.Fatalf("visible unified selection = %q, want new value", text)
	}
}

func rowWith(rows []string, text string) int {
	for y, r := range rows {
		if strings.Contains(r, text) {
			return y
		}
	}
	return -1
}

func TestEditableChangesOnlyShowsGapLabels(t *testing.T) {
	old, cur := gapFile()
	for _, mode := range []DiffMode{DiffModeUnified, DiffModeSplit} {
		f := newLiveDiffFixture(t, old, cur, mode, 100, 20)
		rows := f.render()
		screen := strings.Join(rows, "\n")
		for _, want := range []string{"⋯ 11 lines ⋯", "⋯ 12 lines ⋯", "line 12", "changed 15", "line 18"} {
			if !strings.Contains(screen, want) {
				t.Fatalf("mode %v: missing %q:\n%s", mode, want, screen)
			}
		}
		for _, hidden := range []string{"line 05", "line 11", "line 19", "line 25"} {
			if strings.Contains(screen, hidden) {
				t.Fatalf("mode %v: %q should be collapsed:\n%s", mode, hidden, screen)
			}
		}
		if mode == DiffModeSplit {
			y := rowWith(rows, "⋯ 11 lines ⋯")
			if strings.Count(rows[y], "⋯ 11 lines ⋯") != 2 {
				t.Fatalf("gap row not aligned across panes: %q", rows[y])
			}
		}
	}
}

func TestEditableGapLabelSingular(t *testing.T) {
	var old, cur []string
	for i := 1; i <= 9; i++ {
		line := fmt.Sprintf("line %02d", i)
		old = append(old, line)
		if i == 1 || i == 9 {
			line = "changed"
		}
		cur = append(cur, line)
	}
	f := newLiveDiffFixture(t, old, cur, DiffModeUnified, 80, 20)
	screen := strings.Join(f.render(), "\n")
	if !strings.Contains(screen, " ⋯ 1 line ⋯") {
		t.Fatalf("missing singular gap label:\n%s", screen)
	}
}

func TestEditableGapClickExpands(t *testing.T) {
	old, cur := gapFile()
	f := newLiveDiffFixture(t, old, cur, DiffModeUnified, 100, 20)
	rows := f.render()
	y := rowWith(rows, "⋯ 12 lines ⋯")
	f.d.HandleEvent(tcell.NewEventMouse(20, y, tcell.Button1, tcell.ModNone))
	f.d.HandleEvent(tcell.NewEventMouse(20, y, tcell.ButtonNone, tcell.ModNone))
	screen := strings.Join(f.render(), "\n")
	if !strings.Contains(screen, "line 25") || strings.Contains(screen, "⋯ 12 lines ⋯") {
		t.Fatalf("click did not expand the gap:\n%s", screen)
	}
	if !strings.Contains(screen, "⋯ 11 lines ⋯") {
		t.Fatalf("click expanded the other gap too:\n%s", screen)
	}
}

func TestEditableGapEnterExpandsAndCursorSkipsHiddenLines(t *testing.T) {
	old, cur := gapFile()
	f := newLiveDiffFixture(t, old, cur, DiffModeUnified, 100, 20)
	f.render()
	if f.e.Cursor.Line != 11 {
		t.Fatalf("initial cursor on line %d, want the first shown line 11", f.e.Cursor.Line)
	}
	f.e.Cursor.Line = 17
	f.render()
	f.key(tcell.KeyDown)
	if f.e.Cursor.Line != 18 {
		t.Fatalf("down onto the gap row = line %d, want 18", f.e.Cursor.Line)
	}
	f.key(tcell.KeyUp)
	f.key(tcell.KeyUp)
	if f.e.Cursor.Line != 16 {
		t.Fatalf("up from the gap row = line %d, want 16", f.e.Cursor.Line)
	}
	f.key(tcell.KeyDown)
	f.key(tcell.KeyDown)
	f.key(tcell.KeyEnter)
	if got := strings.Join(f.e.Buf.Lines, "\n"); got != strings.Join(cur, "\n") {
		t.Fatalf("Enter on a gap row edited the buffer")
	}
	screen := strings.Join(f.render(), "\n")
	if !strings.Contains(screen, "line 25") || strings.Contains(screen, "⋯ 12 lines ⋯") {
		t.Fatalf("Enter did not expand the gap:\n%s", screen)
	}
}

func TestEditableCursorJumpIntoGapExpandsIt(t *testing.T) {
	old, cur := gapFile()
	f := newLiveDiffFixture(t, old, cur, DiffModeUnified, 100, 40)
	f.render()
	f.e.Cursor.Line = 4
	screen := strings.Join(f.render(), "\n")
	if !strings.Contains(screen, "line 05") {
		t.Fatalf("jumping the cursor into a gap did not reveal it:\n%s", screen)
	}
}

func TestEditableJumpBookmarkRevealsTargetInsideHiddenGap(t *testing.T) {
	old, cur := gapFile()
	f := newLiveDiffFixture(t, old, cur, DiffModeUnified, 100, 40)
	f.render()
	f.e.SetBookmark(20, '*', term.StyleDefault)
	f.e.Cursor.Line = 11

	if !f.e.JumpBookmark(1) {
		t.Fatal("jump found no bookmark")
	}
	if f.e.Cursor.Line != 20 {
		t.Fatalf("cursor line = %d, want the bookmarked line 20", f.e.Cursor.Line)
	}
	screen := strings.Join(f.render(), "\n")
	if !strings.Contains(screen, "line 21") {
		t.Fatalf("jump did not reveal the hidden bookmarked line:\n%s", screen)
	}
}

func baseRowForLine(d *DiffEditorWidget, line int) int {
	for row, num := range d.leftBase.Nums {
		if num == line {
			return row
		}
	}
	return -1
}

func TestEditableBasePaneBookmarksFollowBaseLines(t *testing.T) {
	old, cur := gapFile()
	f := newLiveDiffFixture(t, old, cur, DiffModeSplit, 100, 40)
	f.render()
	f.d.focusLeft = true
	row := baseRowForLine(f.d, 15)
	if row < 0 {
		t.Fatal("base line 15 is not projected")
	}
	f.d.left.Cursor.Line = row
	f.d.keyPane().ToggleBookmark()
	if _, ok := f.d.left.GetBookmark(row); !ok {
		t.Fatal("toggle did not bookmark the base pane row")
	}

	f.d.expandContextGap(0)

	moved := baseRowForLine(f.d, 15)
	if moved == row {
		t.Fatalf("expanding the gap left base line 15 on row %d", row)
	}
	if _, ok := f.d.left.GetBookmark(row); ok {
		t.Fatalf("bookmark stayed on row %d, want it moved with base line 15", row)
	}
	if _, ok := f.d.left.GetBookmark(moved); !ok {
		t.Fatalf("bookmark not on row %d, the new row for base line 15", moved)
	}
	if got := f.d.left.Buf.Lines[moved]; got != "line 15" {
		t.Fatalf("bookmarked row %d shows %q, want line 15", moved, got)
	}

	// A base line a collapsed gap hides keeps its bookmark until the gap opens.
	f.d.left.Cursor.Line = baseRowForLine(f.d, 5)
	f.d.keyPane().ToggleBookmark()
	f.d.applyExtended(false)
	for r := range f.d.left.Bookmarks {
		if f.d.leftBase.Nums[r] == 5 {
			t.Fatal("bookmark on a line hidden by the collapsed gap is still projected")
		}
	}
	f.d.expandContextGap(0)
	if _, ok := f.d.left.GetBookmark(baseRowForLine(f.d, 5)); !ok {
		t.Fatal("bookmark did not come back when the gap was expanded again")
	}
}

func TestEditableDiffHasNoFolds(t *testing.T) {
	old, cur := gapFile()
	f := newLiveDiffFixture(t, old, cur, DiffModeUnified, 100, 20)
	f.e.Folds = fold.NewState()
	f.e.Folds.SetRanges(fold.ComputeIndentRanges(f.e.Buf.Lines))
	f.render()
	if f.e.Folds != nil {
		t.Fatal("editable diff pane kept the file's folds")
	}
}

func TestEditableOverlayFollowsEditsAwayFromTheCursor(t *testing.T) {
	old := []string{"a", "b", "c", "d", "gone", "e", "f", "g"}
	cur := []string{"a", "b", "c", "d", "e", "f", "g"}
	f := newLiveDiffFixture(t, old, cur, DiffModeUnified, 40, 20)
	f.d.SetContextMode(DiffContextFullFile)
	f.e.Cursor.Line = 6
	f.render()
	above := func(rows []string) {
		t.Helper()
		g, e := rowWith(rows, "gone"), rowWith(rows, " e")
		if g < 0 || e != g+1 {
			t.Fatalf("deleted row at %d, its anchor line at %d:\n%s", g, e, strings.Join(rows, "\n"))
		}
	}

	f.e.exec(&undo.InsertLineCommand{Idx: 1, Text: "new"})
	above(f.render())
	if k := f.e.DiffOverlay.kind(1); k != diff.Added {
		t.Fatalf("inserted line kind %v before the recompute, want added", k)
	}

	f.e.exec(&undo.PasteCommand{Line: 0, Col: 1, Text: "x\ny\nz"})
	above(f.render())

	for i := 0; i < 5 && strings.Join(f.e.Buf.Lines, ",") != strings.Join(cur, ","); i++ {
		f.e.Undo.Undo(f.e.Buf)
		f.e.bufferDirty = true
		above(f.render())
	}
	if strings.Join(f.e.Buf.Lines, ",") != strings.Join(cur, ",") {
		t.Fatalf("undo left %v", f.e.Buf.Lines)
	}
	f.e.Undo.Redo(f.e.Buf)
	f.e.bufferDirty = true
	above(f.render())
}

func TestEditableSplitWrapDrawsTheSameTextOnBothSides(t *testing.T) {
	long := "The line below is removed in the working tree."
	old := []string{"a", long, "removed", "b"}
	cur := []string{"a", long, "b"}
	f := newLiveDiffFixture(t, old, cur, DiffModeSplit, 98, 12)
	f.d.SetWrapped(true)
	rows := f.render()
	y := rowWith(rows, "The line below")
	if y < 0 {
		t.Fatalf("long line missing:\n%s", strings.Join(rows, "\n"))
	}
	halves := strings.SplitN(rows[y], "│", 2)
	text := func(s string) string { return strings.TrimSpace(s[strings.Index(s, "The"):]) }
	if text(halves[0]) != text(halves[1]) {
		t.Fatalf("split sides wrap differently:\n%q\n%q", halves[0], halves[1])
	}
}

func TestEditableFileEdgesRevealTheEdgeGaps(t *testing.T) {
	old, cur := gapFile()
	f := newLiveDiffFixture(t, old, cur, DiffModeUnified, 100, 40)
	f.render()
	f.e.MoveToFileEdge(true, false)
	screen := strings.Join(f.render(), "\n")
	if f.e.Cursor.Line != len(cur)-1 || !strings.Contains(screen, "line 30") {
		t.Fatalf("ctrl+end left the cursor on line %d:\n%s", f.e.Cursor.Line+1, screen)
	}
	f.e.MoveToFileEdge(false, true)
	screen = strings.Join(f.render(), "\n")
	if f.e.Cursor.Line != 0 || !strings.Contains(screen, "line 01") {
		t.Fatalf("shift+ctrl+home left the cursor on line %d:\n%s", f.e.Cursor.Line+1, screen)
	}
	if !f.e.Selection.Active {
		t.Fatal("shift+ctrl+home did not select")
	}
}

func TestEditableModeSwitchRefiltersTheSearch(t *testing.T) {
	old := []string{"alpha", "beta", "gamma"}
	cur := []string{"alpha", "BETA", "gamma"}
	f := newLiveDiffFixture(t, old, cur, DiffModeSplit, 60, 10)
	f.d.ApplySearchHighlight("a", SearchOptions{})
	split := len(f.d.liveHits)

	f.d.SetMode(DiffModeUnified)
	got := len(f.d.liveHits)
	f.d.ApplySearchHighlight("a", SearchOptions{})
	if want := len(f.d.liveHits); got != want || got >= split {
		t.Fatalf("hits after switching to unified = %d, a fresh unified search finds %d (split had %d)", got, want, split)
	}

	calls := 0
	f.d.OnRecompute = func() { calls++ }
	f.d.SetMode(DiffModeSplit)
	if calls != 1 {
		t.Fatalf("an open find bar was refreshed %d times after a mode switch, want 1", calls)
	}
}

func TestFileEdgeInAPlainPaneLeavesNoGapReveal(t *testing.T) {
	e := newRowsEditor([]string{"a", "b", "c"}, 30, 6)
	e.MoveToFileEdge(true, false)
	e.MoveToFileEdge(false, false)
	if e.revealGapRow {
		t.Fatal("Ctrl+Home/Ctrl+End in a plain pane left the gap-reveal flag set for a later diff")
	}
}
