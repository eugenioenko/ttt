package ui

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

var conflictedLines = []string{
	"line1",
	"<<<<<<< HEAD",
	"current",
	"||||||| base",
	"base",
	"=======",
	"incoming",
	">>>>>>> other",
	"line3",
}

func actionX(e *EditorPaneWidget, action int) int {
	span := conflictActionSpans(e.Viewport.Width)[action]
	return e.GetRect().X + e.GutterWidth() + span.start + 1
}

func TestMergeConflictActionRowAboveHeader(t *testing.T) {
	e := newRowsEditor(append([]string(nil), conflictedLines...), 70, 10)
	rows := renderRows(e)
	want := "[Accept Current]  [Accept Incoming]  [Accept Both]"
	if rows[0] != "line1" || rows[1] != want || rows[2] != "<<<<<<< HEAD" {
		t.Fatalf("rows = %q", rows[:4])
	}
	if row := e.rowAt(1); !row.conflict || row.bufLine != 1 {
		t.Fatalf("row 1 = %+v, want the conflict action row of line 1", row)
	}
	if row := e.rowAt(2); row.isPhantom() || row.bufLine != 1 {
		t.Fatalf("row 2 = %+v, want the header line", row)
	}
}

func TestConflictActionSpansFitWidth(t *testing.T) {
	if full := conflictActionSpans(80); full[0].text != "[Accept Current]" {
		t.Fatalf("wide layout = %q, want the full labels", full[0].text)
	}
	for _, width := range []int{50, 29, 28, 11, 3} {
		spans := conflictActionSpans(width)
		if spans[2].end > width {
			t.Errorf("width %d: last button ends at %d", width, spans[2].end)
		}
		for i := 1; i < len(spans); i++ {
			if spans[i].start < spans[i-1].end {
				t.Errorf("width %d: buttons %d and %d overlap", width, i-1, i)
			}
		}
	}
}

func TestMergeConflictActionsFitNarrowPane(t *testing.T) {
	e := newRowsEditor(append([]string(nil), conflictedLines...), 20, 10)
	rows := renderRows(e)
	if rows[1] != "[C] [I] [B]" {
		t.Fatalf("narrow action row = %q", rows[1])
	}
	clickAt(e, actionX(e, 2), e.GetRect().Y+1)
	if got := strings.Join(e.Buf.Lines, "\n"); got != "line1\ncurrent\nincoming\nline3" {
		t.Fatalf("lines = %q", got)
	}
}

func TestMergeConflictResolveActions(t *testing.T) {
	tests := []struct {
		name   string
		action int
		want   []string
	}{
		{"current", 0, []string{"line1", "current", "line3"}},
		{"incoming", 1, []string{"line1", "incoming", "line3"}},
		{"both", 2, []string{"line1", "current", "incoming", "line3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newRowsEditor(append([]string(nil), conflictedLines...), 70, 10)
			renderRows(e)
			clickAt(e, actionX(e, tt.action), e.GetRect().Y+1)
			if got := e.Buf.Lines; strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("lines = %q, want %q", got, tt.want)
			}
			if e.Cursor.Line != 1 || e.Cursor.Col != 0 {
				t.Fatalf("cursor = (%d,%d), want (1,0)", e.Cursor.Line, e.Cursor.Col)
			}
			if _, ok := conflictAt(e.Buf.Lines, 1); ok {
				t.Fatal("conflict survived resolution")
			}
			if rows := renderRows(e); strings.Contains(strings.Join(rows, "\n"), "Accept") {
				t.Fatalf("action row survived resolution: %q", rows)
			}
		})
	}
}

func TestMergeConflictWithoutBaseSection(t *testing.T) {
	lines := []string{"<<<<<<< HEAD", "current", "=======", "incoming", ">>>>>>> other"}
	e := newRowsEditor(append([]string(nil), lines...), 70, 8)
	renderRows(e)
	clickAt(e, actionX(e, 0), e.GetRect().Y)
	if got := strings.Join(e.Buf.Lines, "\n"); got != "current" {
		t.Fatalf("current side = %q", got)
	}

	e = newRowsEditor(append([]string(nil), lines...), 70, 8)
	renderRows(e)
	clickAt(e, actionX(e, 1), e.GetRect().Y)
	if got := strings.Join(e.Buf.Lines, "\n"); got != "incoming" {
		t.Fatalf("incoming side = %q", got)
	}
}

func TestMergeConflictEmptySideKeepsOneLine(t *testing.T) {
	e := newRowsEditor([]string{"<<<<<<< HEAD", "=======", "incoming", ">>>>>>> other"}, 70, 8)
	renderRows(e)
	clickAt(e, actionX(e, 0), e.GetRect().Y)
	if len(e.Buf.Lines) != 1 || e.Buf.Lines[0] != "" {
		t.Fatalf("lines = %q, want one empty line", e.Buf.Lines)
	}
}

func TestMergeConflictHoverFeedback(t *testing.T) {
	e := newRowsEditor(append([]string(nil), conflictedLines...), 70, 10)
	renderGrid(e)
	x := actionX(e, 1)
	e.HandleEvent(tcell.NewEventMouse(x, e.GetRect().Y+1, tcell.ButtonNone, tcell.ModNone))
	grid := renderGrid(e)
	if cell := grid[1][x-e.GetRect().X]; cell.Style != term.StyleMergeIncomingFocused {
		t.Fatalf("hovered button style = %v, want focused", cell.Style)
	}
	if shape := e.PointerShapeAt(x, e.GetRect().Y+1); shape != term.PointerHand {
		t.Fatalf("pointer shape = %q, want hand", shape)
	}
	if e.conflictHover != [2]int{1, 1} {
		t.Fatalf("conflictHover = %v", e.conflictHover)
	}
}

func TestMergeConflictRowsFollowEdits(t *testing.T) {
	e := newRowsEditor([]string{"line1", "line2"}, 70, 10)
	if rows := renderRows(e); strings.Contains(strings.Join(rows, "\n"), "Accept") {
		t.Fatalf("unexpected action row: %q", rows)
	}

	e.Buf.Splice(1, 1, "<<<<<<< HEAD", "current", "=======", "incoming", ">>>>>>> other")
	rows := renderRows(e)
	if !strings.HasPrefix(rows[1], "[Accept Current]") || rows[2] != "<<<<<<< HEAD" {
		t.Fatalf("rows after inserting a conflict = %q", rows[:3])
	}

	e.Buf.Splice(1, 5, "line2")
	rows = renderRows(e)
	if strings.Contains(strings.Join(rows, "\n"), "Accept") || rows[1] != "line2" {
		t.Fatalf("rows after removing the conflict = %q", rows)
	}
}

func TestMergeConflictCompletesAfterMarkerInsert(t *testing.T) {
	e := newRowsEditor([]string{"line1", "<<<<<<< HEAD", "current"}, 70, 10)
	if rows := renderRows(e); strings.Contains(strings.Join(rows, "\n"), "Accept") {
		t.Fatalf("incomplete conflict rendered: %q", rows)
	}

	e.Buf.Splice(3, 0, "=======", "incoming", ">>>>>>> other")
	rows := renderRows(e)
	if !strings.HasPrefix(rows[1], "[Accept Current]") || rows[2] != "<<<<<<< HEAD" {
		t.Fatalf("rows after completing the conflict = %q", rows[:3])
	}
}

func TestConflictDiscoveryMapsInsertThroughLaterEdits(t *testing.T) {
	e := newRowsEditor([]string{"line1", "line2"}, 70, 10)
	renderRows(e)

	e.Buf.Splice(1, 0, "<<<<<<< HEAD", "current", "=======", "incoming", ">>>>>>> other")
	e.Buf.Splice(6, 0, "line3")
	e.Buf.Splice(0, 0, "line0")
	rows := renderRows(e)
	if !strings.HasPrefix(rows[2], "[Accept Current]") || rows[3] != "<<<<<<< HEAD" {
		t.Fatalf("rows after edits around the conflict = %q", rows[:4])
	}
}

func TestConflictDiscoverySkipsOrdinaryEdits(t *testing.T) {
	e := newRowsEditor([]string{"<<<<<<< HEAD", "current"}, 70, 10)
	renderRows(e)
	gen := e.conflictGen

	e.Buf.Splice(1, 1, "changed text")
	renderRows(e)
	if e.conflictGen != gen {
		t.Fatalf("ordinary edit rescanned conflicts (gen %d -> %d)", gen, e.conflictGen)
	}
}

func TestMergeConflictResolutionUndoesBackToMarkers(t *testing.T) {
	e := newRowsEditor(append([]string(nil), conflictedLines...), 70, 10)
	e.Undo = &undo.UndoStack{}
	renderRows(e)
	clickAt(e, actionX(e, 2), e.GetRect().Y+1)
	if got := strings.Join(e.Buf.Lines, "\n"); got != "line1\ncurrent\nincoming\nline3" {
		t.Fatalf("lines = %q", got)
	}
	e.Undo.Undo(e.Buf)
	rows := renderRows(e)
	if !strings.HasPrefix(rows[1], "[Accept Current]") || rows[2] != "<<<<<<< HEAD" {
		t.Fatalf("rows after undo = %q", rows[:3])
	}
	if got := strings.Join(e.Buf.Lines, "\n"); got != strings.Join(conflictedLines, "\n") {
		t.Fatalf("lines after undo = %q", got)
	}
}

func TestMergeConflictReadOnlyPaneHidesActions(t *testing.T) {
	e := newRowsEditor(append([]string(nil), conflictedLines...), 70, 10)
	e.ReadOnly = true
	rows := renderRows(e)
	if rows[1] != "<<<<<<< HEAD" {
		t.Fatalf("rows = %q", rows[:3])
	}
}

func TestConflictAtRequiresCompleteBlock(t *testing.T) {
	if _, ok := conflictAt([]string{"<<<<<<< HEAD", "current"}, 0); ok {
		t.Fatal("unterminated conflict accepted")
	}
	if _, ok := conflictAt([]string{"current"}, 0); ok {
		t.Fatal("line without a header accepted")
	}
	c, ok := conflictAt([]string{"<<<<<<< HEAD", "current", "||||||| b", "base", "=======", "incoming", ">>>>>>> x"}, 0)
	if !ok || c.start != 0 || c.base != 2 || c.separator != 4 || c.end != 6 {
		t.Fatalf("conflict = %+v, %v", c, ok)
	}
}

func TestIncompleteShortConflictRecognizesInsertedMarkers(t *testing.T) {
	for _, tc := range []struct {
		lines  []string
		at     int
		marker string
	}{
		{[]string{"<<< HEAD", "==="}, 2, ">>> branch"},
		{[]string{"<<< HEAD", ">>> branch"}, 1, "==="},
	} {
		e := newRowsEditor(tc.lines, 70, 10)
		if len(e.conflictBlocks()) != 0 {
			t.Fatal("incomplete block detected")
		}
		e.Buf.Splice(tc.at, 0, tc.marker)
		if len(e.conflictBlocks()) != 1 {
			t.Fatal("stale cached conflict", e.Buf.Lines)
		}
	}
}

func TestMergeTextColors(t *testing.T) {
	e := newRowsEditor(append([]string(nil), conflictedLines...), 70, 12)
	grid := renderGrid(e)
	for i, want := range []term.Style{term.StyleMergeCurrentMarker, term.StyleMergeIncomingMarker, term.StyleButton} {
		if got := grid[1][actionX(e, i)-e.GetRect().X].Style; got != want {
			t.Fatalf("button %d style %v, want %v", i, got, want)
		}
	}
	for row, want := range map[int]term.Style{
		2: term.StyleMergeCurrentMarker,
		3: term.StyleMergeCurrent,
		4: term.StyleDefault,
		5: term.StyleDefault,
		6: term.StyleDefault,
		7: term.StyleMergeIncoming,
		8: term.StyleMergeIncomingMarker,
		9: term.StyleDefault,
	} {
		if got := grid[row][e.GutterWidth()].BgStyle; got != want {
			t.Fatalf("row %d background %v, want %v", row, got, want)
		}
	}
	clickAt(e, actionX(e, 0), e.GetRect().Y+1)
	if got := renderGrid(e)[1][e.GutterWidth()].BgStyle; got != term.StyleActiveLine {
		t.Fatalf("resolved text background = %v, want active line", got)
	}
}

func TestMergeTextColorsPreserveLineDecorations(t *testing.T) {
	e := newRowsEditor(append([]string(nil), conflictedLines...), 70, 12)
	o := NewAnnotationOverlay()
	o.LineBg[2] = term.StyleHide
	o.LineBg[6] = term.StyleReverse
	e.SetDiffOverlay(o)
	e.Selection.Start(2, 0)
	e.Cursor.Line, e.Cursor.Col = 2, 1
	e.SearchMatches = []FindMatch{{Line: 2, Col: 1, Len: 1}}
	e.buildSearchIndex()
	grid := renderGrid(e)
	x := e.GutterWidth()
	if c := grid[3][x]; c.BgStyle != term.StyleSelection || c.Attrs&term.CellAttrHide != 0 {
		t.Errorf("selection over hidden text = %+v", c)
	}
	if c := grid[3][x+1]; c.Style != term.StyleSearchActive || c.Attrs&term.CellAttrHide != 0 {
		t.Errorf("search over hidden text = %+v", c)
	}
	if c := grid[3][x+2]; c.BgStyle != term.StyleMergeCurrent || c.Attrs&term.CellAttrHide == 0 {
		t.Errorf("hidden current text = %+v", c)
	}
	if c := grid[7][x]; c.BgStyle != term.StyleMergeIncoming || c.Attrs&term.CellAttrReverse == 0 {
		t.Errorf("reversed incoming text = %+v", c)
	}
	if c := grid[7][x+9]; c.BgStyle != term.StyleMergeIncoming || c.Attrs != 0 {
		t.Errorf("padding after reversed text = %+v", c)
	}
}
