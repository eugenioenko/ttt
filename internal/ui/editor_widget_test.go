package ui

import (
	"github.com/eugenioenko/ttt/internal/core/buffer"
	"github.com/eugenioenko/ttt/internal/core/cursor"
	"github.com/eugenioenko/ttt/internal/core/multicursor"
	"github.com/eugenioenko/ttt/internal/core/selection"
	"github.com/eugenioenko/ttt/internal/core/undo"
	"github.com/eugenioenko/ttt/internal/highlight"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/view"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func newTestEditor() *EditorPaneWidget {
	buf := &buffer.Buffer{Lines: []string{"Hello", "World", "Test"}}
	cur := &cursor.Cursor{Line: 0, Col: 0}
	vp := &view.Viewport{TopLine: 0, LeftCol: 0, Width: 20, Height: 10}
	return NewEditorPaneWidget(buf, cur, vp)
}

func TestEditorRender(t *testing.T) {
	e := newTestEditor()
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})

	grid := makeGrid(20, 10)
	surface := NewRenderSurface(grid, Rect{X: 0, Y: 0, W: 20, H: 10})
	e.Render(surface)

	g := e.GutterWidth()
	if grid[0][g].Ch != 'H' {
		t.Fatalf("expected 'H' at (%d,0), got '%c'", g, grid[0][g].Ch)
	}
	if grid[1][g].Ch != 'W' {
		t.Fatalf("expected 'W' at (%d,1), got '%c'", g, grid[1][g].Ch)
	}
	// Line past buffer should be empty
	if grid[3][g].Ch != ' ' {
		t.Fatalf("expected ' ' at (%d,3), got '%c'", g, grid[3][g].Ch)
	}
}

func TestEditorIndentGuidesFollowIndentationStops(t *testing.T) {
	e := NewEditorPaneWidget(
		&buffer.Buffer{Lines: []string{"        value", "\t\tvalue", "   value"}},
		&cursor.Cursor{},
		&view.Viewport{TopLine: 0, LeftCol: 0, Width: 20, Height: 3},
	)
	e.TabSize = 4
	e.IndentGuides = true
	e.SetRect(Rect{W: 20, H: 3})

	grid := makeGrid(20, 3)
	e.Render(NewRenderSurface(grid, Rect{W: 20, H: 3}))

	g := e.GutterWidth()
	for _, row := range []int{0, 1} {
		for _, col := range []int{0, 4} {
			cell := grid[row][g+col]
			want := term.StyleIndentGuide
			if col == 4 {
				want = term.StyleIndentGuideActive
			}
			if cell.Ch != '│' || cell.Style != want {
				t.Errorf("row %d col %d = %+v, want indent guide", row, col, cell)
			}
		}
	}
	if got := grid[0][g+8].Ch; got != 'v' {
		t.Errorf("content after indentation = %q, want 'v'", got)
	}
	if got := grid[2][g+0].Ch; got != '│' {
		t.Errorf("partial indentation guide = %q, want guide at first stop", got)
	}
	if got := grid[2][g+3].Ch; got != 'v' {
		t.Errorf("content after partial indentation = %q, want 'v'", got)
	}
}

func TestEditorIndentGuidesDisableFirstIndentGuideHighlight(t *testing.T) {
	e := NewEditorPaneWidget(
		&buffer.Buffer{Lines: []string{"    first", "        second"}},
		&cursor.Cursor{Line: 1, Col: 8},
		&view.Viewport{TopLine: 0, LeftCol: 0, Width: 20, Height: 2},
	)
	e.TabSize = 4
	e.IndentGuides = true
	e.DisableFirstIndentGuideHighlight = true
	e.SetRect(Rect{W: 20, H: 2})

	grid := makeGrid(20, 2)
	e.Render(NewRenderSurface(grid, Rect{W: 20, H: 2}))

	g := e.GutterWidth()
	if got := grid[0][g+0]; got.Ch != '│' || got.Style != term.StyleIndentGuide {
		t.Errorf("row 0 col 0 = %+v, want non-active StyleIndentGuide", got)
	}
	if got := grid[1][g+0]; got.Ch != '│' || got.Style != term.StyleIndentGuide {
		t.Errorf("row 1 col 0 = %+v, want non-active StyleIndentGuide", got)
	}
	if got := grid[1][g+4]; got.Ch != '│' || got.Style != term.StyleIndentGuideActive {
		t.Errorf("row 1 col 4 = %+v, want active StyleIndentGuideActive", got)
	}

	e.Cursor.Line, e.Cursor.Col = 0, 4
	for _, disabled := range []bool{false, true} {
		e.DisableFirstIndentGuideHighlight = disabled
		grid := makeGrid(20, 2)
		e.Render(NewRenderSurface(grid, Rect{W: 20, H: 2}))
		want := term.StyleIndentGuideActive
		if disabled {
			want = term.StyleIndentGuide
		}
		if got := grid[0][e.GutterWidth()]; got.Ch != '│' || got.Style != want {
			t.Errorf("disabled=%v: first guide = %+v, want style %v", disabled, got, want)
		}
	}
}

func TestEditorIndentGuidesStayConnectedAcrossBlankLines(t *testing.T) {
	e := NewEditorPaneWidget(
		&buffer.Buffer{Lines: []string{"        outer", "", "  ", "    inner", "", "        tail"}},
		&cursor.Cursor{},
		&view.Viewport{TopLine: 0, LeftCol: 0, Width: 20, Height: 6},
	)
	e.TabSize = 4
	e.IndentGuides = true
	e.SetRect(Rect{W: 20, H: 6})

	grid := makeGrid(20, 6)
	e.Render(NewRenderSurface(grid, Rect{W: 20, H: 6}))

	g := e.GutterWidth()
	for _, row := range []int{1, 2} {
		for _, col := range []int{0, 4} {
			cell := grid[row][g+col]
			want := term.StyleIndentGuide
			if col == 4 {
				want = term.StyleIndentGuideActive
			}
			if cell.Ch != '│' || cell.Style != want {
				t.Errorf("blank row %d col %d = %+v, want connected indent guide", row, col, cell)
			}
		}
	}
	// Row 4 sits outside the cursor's block, after its header line.
	for _, col := range []int{0, 4} {
		if cell := grid[4][g+col]; cell.Ch != '│' || cell.Style != term.StyleIndentGuide {
			t.Errorf("blank row 4 col %d = %+v, want plain indent guide", col, cell)
		}
	}
}

func TestIndentGuideBlankScanIsBounded(t *testing.T) {
	lines := make([]string, 3*indentGuideMaxScanLines)
	lines[0] = "    top"
	lines[len(lines)-1] = "    bottom"
	line := len(lines) / 2

	var spans []indentGuideBlankSpan
	if width := indentGuideBlankWidth(lines, line, 4, &spans); width != 0 {
		t.Fatalf("blank line %d far from any non-blank line = %d, want 0", line, width)
	}
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	if spans[0].start < line-indentGuideMaxScanLines || spans[0].end > line+indentGuideMaxScanLines {
		t.Fatalf("span [%d,%d] exceeds the %d-line scan bound around line %d",
			spans[0].start, spans[0].end, indentGuideMaxScanLines, line)
	}
}

func TestIndentGuideBlankScanUsesNearestSideWithinBound(t *testing.T) {
	lines := make([]string, 2000)
	lines[0] = "        top"

	var spans []indentGuideBlankSpan
	// Exactly indentGuideMaxScanLines above the non-blank first line.
	if got := indentGuideBlankWidth(lines, indentGuideMaxScanLines, 4, &spans); got != 8 {
		t.Fatalf("blank line at the scan bound = %d, want 8", got)
	}
	// One line further: the top is out of reach and no other side resolves.
	spans = nil
	if got := indentGuideBlankWidth(lines, indentGuideMaxScanLines+1, 4, &spans); got != 0 {
		t.Fatalf("blank line past the scan bound = %d, want 0", got)
	}
}

func TestIndentGuideBlankScanDoesNotExtendWidthsPastTheBound(t *testing.T) {
	// One indented non-blank line, then a blank run longer than the scan
	// bound: lines within reach keep the width, lines past it resolve to 0,
	// and cached spans must not leak the width across the boundary no matter
	// which line is scanned first.
	lines := make([]string, 2*indentGuideMaxScanLines+3)
	lines[0] = "    top"

	want := map[int]int{
		1:                           4,
		2:                           4,
		indentGuideMaxScanLines - 1: 4,
		indentGuideMaxScanLines:     4,
		indentGuideMaxScanLines + 1: 0,
	}
	for _, order := range [][]int{
		{1, 2, indentGuideMaxScanLines - 1, indentGuideMaxScanLines, indentGuideMaxScanLines + 1},
		{indentGuideMaxScanLines + 1, indentGuideMaxScanLines, indentGuideMaxScanLines - 1, 2, 1},
	} {
		var spans []indentGuideBlankSpan
		for _, line := range order {
			if got := indentGuideBlankWidth(lines, line, 4, &spans); got != want[line] {
				t.Fatalf("order %v: blank line %d = %d, want %d", order, line, got, want[line])
			}
		}
	}
}

func TestIndentGuideBlankScanSplitsLongRunsByNearestSide(t *testing.T) {
	lines := make([]string, 601)
	lines[0] = "    top"
	lines[600] = "  bottom"

	var spans []indentGuideBlankSpan
	cases := []struct{ line, want int }{
		{1, 4},   // only the top is in reach
		{88, 4},  // both sides in reach, the wider top wins
		{512, 4}, // the top is exactly at the scan bound
		{513, 2}, // the top is out of reach, the bottom wins
		{599, 2}, // only the bottom is in reach
	}
	for _, c := range cases {
		if got := indentGuideBlankWidth(lines, c.line, 4, &spans); got != c.want {
			t.Fatalf("blank line %d = %d, want %d", c.line, got, c.want)
		}
	}
}

func TestEditorIndentGuidesDisabledByDefault(t *testing.T) {
	e := NewEditorPaneWidget(
		&buffer.Buffer{Lines: []string{"    value"}},
		&cursor.Cursor{},
		&view.Viewport{TopLine: 0, LeftCol: 0, Width: 20, Height: 1},
	)
	e.TabSize = 4
	e.SetRect(Rect{W: 20, H: 1})

	grid := makeGrid(20, 1)
	e.Render(NewRenderSurface(grid, Rect{W: 20, H: 1}))

	if got := grid[0][e.GutterWidth()].Ch; got != ' ' {
		t.Fatalf("first indentation cell = %q, want unchanged whitespace", got)
	}
}

func TestEditorIndentGuidesSkipSecondaryCursor(t *testing.T) {
	e := newRowsEditor([]string{"    a", "    b"}, 20, 2)
	e.TabSize = 4
	e.IndentGuides = true
	e.Cursor.Line, e.Cursor.Col = 0, 4
	e.ensureMulti()
	e.Multi.Add(1, 0)
	e.syncFromMulti()

	grid := renderGrid(e)
	g := e.GutterWidth()

	// Line 0 col 0 is the active guide of the cursor's block.
	if c := grid[0][g+0]; c.Ch != '│' || c.Style != term.StyleIndentGuideActive {
		t.Fatalf("row 0 col 0 = %+v, want active indent guide", c)
	}
	// Line 1 col 0 has a secondary cursor and must preserve StyleReverse
	if c := grid[1][g+0]; c.Style != term.StyleReverse {
		t.Fatalf("row 1 col 0 = %+v, want secondary cursor with StyleReverse", c)
	}
}

func TestEditorIndentGuidesSkipSearchMatches(t *testing.T) {
	e := newRowsEditor([]string{"    a", "    b"}, 20, 2)
	e.TabSize = 4
	e.IndentGuides = true
	e.SearchMatches = []FindMatch{
		{Line: 1, Col: 0, Len: 1},
	}
	e.SearchActive = -1
	e.buildSearchIndex()
	grid := renderGrid(e)
	g := e.GutterWidth()

	if c := grid[1][g+0]; c.Style != term.StyleSearchMatch {
		t.Fatalf("row 1 col 0 = %+v, want search match style, got %+v", c, c.Style)
	}
}

func TestEditorActiveIndentGuideSpansCursorBlock(t *testing.T) {
	e := newRowsEditor([]string{
		"    before",
		"func f() {",
		"    a",
		"    b",
		"}",
		"    after",
	}, 20, 6)
	e.TabSize = 4
	e.IndentGuides = true
	e.Cursor.Line, e.Cursor.Col = 3, 4

	grid := renderGrid(e)
	g := e.GutterWidth()
	for _, row := range []int{2, 3} {
		if c := grid[row][g]; c.Ch != '│' || c.Style != term.StyleIndentGuideActive {
			t.Errorf("row %d col 0 = %+v, want active indent guide", row, c)
		}
	}
	for _, row := range []int{0, 5} {
		if c := grid[row][g]; c.Ch != '│' || c.Style != term.StyleIndentGuide {
			t.Errorf("row %d col 0 = %+v, want guide outside the cursor block", row, c)
		}
	}
}

func TestEditorActiveIndentGuideHighlightsInnermostBlock(t *testing.T) {
	e := newRowsEditor([]string{
		"func f() {",
		"    if x {",
		"        one",
		"        two",
		"    }",
		"    tail",
		"}",
	}, 20, 7)
	e.TabSize = 4
	e.IndentGuides = true
	e.Cursor.Line, e.Cursor.Col = 3, 8

	grid := renderGrid(e)
	g := e.GutterWidth()
	for _, row := range []int{2, 3} {
		if c := grid[row][g+4]; c.Ch != '│' || c.Style != term.StyleIndentGuideActive {
			t.Errorf("row %d col 4 = %+v, want active indent guide", row, c)
		}
		if c := grid[row][g]; c.Style != term.StyleIndentGuide {
			t.Errorf("row %d col 0 = %+v, want plain indent guide", row, c)
		}
	}
	if c := grid[5][g]; c.Style != term.StyleIndentGuide {
		t.Errorf("row 5 col 0 = %+v, want plain indent guide outside the cursor block", c)
	}
}

func TestActiveIndentGuideBlockBounds(t *testing.T) {
	lines := []string{
		"class A:",
		"    def f():",
		"        one",
		"        two",
		"    def g():",
		"        three",
	}
	level, start, end, ok := activeIndentGuide(lines, 3, 4)
	if !ok || level != 4 || start != 2 || end != 3 {
		t.Fatalf("activeIndentGuide = level %d [%d,%d] ok %v, want 4 [2,3]", level, start, end, ok)
	}
	if _, _, _, ok := activeIndentGuide([]string{"plain"}, 0, 4); ok {
		t.Fatal("an unindented line has no active indent guide")
	}
}

func TestEditorArrowKeys(t *testing.T) {
	e := newTestEditor()
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})

	e.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", 0))
	if e.Cursor.Line != 1 {
		t.Fatalf("expected line 1, got %d", e.Cursor.Line)
	}

	e.HandleEvent(tcell.NewEventKey(tcell.KeyRight, "", 0))
	if e.Cursor.Col != 1 {
		t.Fatalf("expected col 1, got %d", e.Cursor.Col)
	}

	e.HandleEvent(tcell.NewEventKey(tcell.KeyUp, "", 0))
	if e.Cursor.Line != 0 {
		t.Fatalf("expected line 0, got %d", e.Cursor.Line)
	}
}

func TestEditorTypeCharacter(t *testing.T) {
	e := newTestEditor()
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})

	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "X", 0))
	if e.Buf.Lines[0] != "XHello" {
		t.Fatalf("expected 'XHello', got '%s'", e.Buf.Lines[0])
	}
	if e.Cursor.Col != 1 {
		t.Fatalf("expected col 1, got %d", e.Cursor.Col)
	}
}

func TestEditorCursorPosition(t *testing.T) {
	e := newTestEditor()
	e.SetRect(Rect{X: 5, Y: 3, W: 20, H: 10})
	e.Cursor.Line = 1
	e.Cursor.Col = 2

	grid := makeGrid(25, 13)
	surface := NewRenderSurface(grid, Rect{X: 5, Y: 3, W: 20, H: 10})
	e.Render(surface)

	expectedX := 5 + e.GutterWidth() + 2
	if e.CursorX != expectedX {
		t.Fatalf("expected CursorX %d, got %d", expectedX, e.CursorX)
	}
	if e.CursorY != 4 {
		t.Fatalf("expected CursorY 4, got %d", e.CursorY)
	}
}

func TestEditorFocusable(t *testing.T) {
	e := newTestEditor()
	if !e.Focusable() {
		t.Fatal("editor should be focusable")
	}
}

func TestEditorHomeEnd(t *testing.T) {
	e := newTestEditor()
	e.Cursor.Col = 3

	e.HandleEvent(tcell.NewEventKey(tcell.KeyHome, "", 0))
	if e.Cursor.Col != 0 {
		t.Fatalf("Home: expected col 0, got %d", e.Cursor.Col)
	}

	e.HandleEvent(tcell.NewEventKey(tcell.KeyEnd, "", 0))
	if e.Cursor.Col != 5 {
		t.Fatalf("End: expected col 5, got %d", e.Cursor.Col)
	}
}

func TestEditorBackspace(t *testing.T) {
	e := newTestEditor()
	e.Cursor.Col = 2

	e.HandleEvent(tcell.NewEventKey(tcell.KeyBackspace2, "", 0))
	if e.Buf.Lines[0] != "Hllo" {
		t.Fatalf("expected 'Hllo', got '%s'", e.Buf.Lines[0])
	}
}

func TestEditorEnter(t *testing.T) {
	e := newTestEditor()
	e.Cursor.Col = 3

	e.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	if e.Buf.Lines[0] != "Hel" {
		t.Fatalf("expected 'Hel', got '%s'", e.Buf.Lines[0])
	}
	if e.Buf.Lines[1] != "lo" {
		t.Fatalf("expected 'lo', got '%s'", e.Buf.Lines[1])
	}
	if e.Cursor.Line != 1 || e.Cursor.Col != 0 {
		t.Fatalf("expected cursor at (1,0), got (%d,%d)", e.Cursor.Line, e.Cursor.Col)
	}
}

func TestEditorSelectionHighlight(t *testing.T) {
	e := newTestEditor()
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})
	e.Selection = &selection.Selection{}

	// Select "ell" in "Hello" via Shift+Right from col 1
	e.Cursor.Col = 1
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))

	if !e.Selection.Active {
		t.Fatal("selection should be active")
	}

	grid := makeGrid(20, 10)
	surface := NewRenderSurface(grid, Rect{X: 0, Y: 0, W: 20, H: 10})
	e.Render(surface)

	// Cols 1,2,3 (offset by gutter) should have BgStyle=StyleSelection
	g := e.GutterWidth()
	for col := 1; col <= 3; col++ {
		if grid[0][g+col].BgStyle != term.StyleSelection {
			t.Errorf("col %d: expected BgStyle=StyleSelection, got %d", col, grid[0][g+col].BgStyle)
		}
	}
	// Col 0 and col 4 should NOT be selected
	if grid[0][g+0].BgStyle == term.StyleSelection {
		t.Error("col 0 should not be selected")
	}
	if grid[0][g+4].BgStyle == term.StyleSelection {
		t.Error("col 4 should not be selected")
	}
}

func TestEditorSyntaxSearchAndSelectionLayering(t *testing.T) {
	e := NewEditorPaneWidget(
		&buffer.Buffer{Lines: []string{"func main() {}"}},
		&cursor.Cursor{Line: 0, Col: 0},
		&view.Viewport{TopLine: 0, LeftCol: 0, Width: 20, Height: 10},
	)
	e.Highlighter = highlight.New("main.go")
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 0}}
	e.Cursor.Line = 0
	e.Cursor.Col = 4
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 4})

	grid := makeGrid(20, 4)
	e.Render(NewRenderSurface(grid, Rect{X: 0, Y: 0, W: 20, H: 4}))
	cell := grid[0][e.GutterWidth()]
	if cell.Style != term.StyleSyntaxKeyword || cell.BgStyle != term.StyleSelection {
		t.Fatalf("selected syntax cell = %+v, want keyword foreground with selection background", cell)
	}

	e.Selection.Active = false
	e.SearchMatches = []FindMatch{{Line: 0, Col: 0, Len: 4}}
	e.SearchActive = 0
	e.buildSearchIndex()
	grid = makeGrid(20, 4)
	e.Render(NewRenderSurface(grid, Rect{X: 0, Y: 0, W: 20, H: 4}))
	cell = grid[0][e.GutterWidth()]
	if cell.Style != term.StyleSearchActive || cell.BgStyle != 0 {
		t.Fatalf("searched syntax cell = %+v, want active search style with no layered background", cell)
	}
}

func TestHighlightActiveLine(t *testing.T) {
	e := newTestEditor()
	e.LineNumbers = true
	e.SetRect(Rect{W: 20, H: 3})
	grid := makeGrid(20, 3)
	surface := NewRenderSurface(grid, e.GetRect())
	g := e.GutterWidth()
	e.SearchMatches = []FindMatch{{Line: 0, Col: 2, Len: 1}}
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 1}}

	e.Render(surface)
	if grid[0][g+3].BgStyle != term.StyleActiveLine {
		t.Fatal("expected active line background by default")
	}
	e.HighlightActiveLine = false
	e.Render(surface)
	if grid[0][g-3].Style != term.StyleLineNumber || grid[0][g+3].BgStyle != 0 || grid[0][g+8].BgStyle != 0 {
		t.Fatal("highlight remained in the gutter, text or padding")
	}
	if grid[0][g].BgStyle != term.StyleSelection || grid[0][g+2].Style != term.StyleSearchActive {
		t.Fatal("disabling the highlight affected selection or search")
	}

	e.Multi = multicursor.New(0, 0)
	e.Multi.Add(1, 0)
	for _, enabled := range []bool{false, true} {
		e.HighlightActiveLine = enabled
		e.Render(surface)
		for y := range 2 {
			if got := grid[y][g+3].BgStyle == term.StyleActiveLine; got != enabled {
				t.Errorf("cursor row %d highlighted = %v, want %v", y, got, enabled)
			}
		}
	}
}

func TestEditorLineNumbers(t *testing.T) {
	e := newTestEditor()
	e.LineNumbers = true
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})

	grid := makeGrid(20, 10)
	surface := NewRenderSurface(grid, Rect{X: 0, Y: 0, W: 20, H: 10})
	e.Render(surface)

	g := e.GutterWidth()
	// First col should be gutter padding
	if grid[0][0].Ch != ' ' {
		t.Fatalf("expected left pad space at (0,0), got '%c'", grid[0][0].Ch)
	}
	// Line number "1" is right-aligned before the right padding
	numCol := g - 3 // 1 left pad + digits, number ends at gutterW - 2 (right pad)
	if grid[0][numCol].Ch != '1' {
		t.Fatalf("expected '1' at (0,%d), got '%c'", numCol, grid[0][numCol].Ch)
	}
	// Text starts after gutter
	if grid[0][g].Ch != 'H' {
		t.Fatalf("expected 'H' at (0,%d), got '%c'", g, grid[0][g].Ch)
	}
	// Line 2
	if grid[1][numCol].Ch != '2' {
		t.Fatalf("expected '2' at (1,%d), got '%c'", numCol, grid[1][numCol].Ch)
	}
	// Gutter style on non-active line
	if grid[1][numCol].Style != term.StyleLineNumber {
		t.Errorf("expected StyleLineNumber for gutter, got %d", grid[1][numCol].Style)
	}
	// Active line gutter gets StyleActiveLine
	if grid[0][numCol].Style != term.StyleActiveLine {
		t.Errorf("expected StyleActiveLine for active line gutter, got %d", grid[0][numCol].Style)
	}
}

func TestEditorLineNumbersCursorOffset(t *testing.T) {
	e := newTestEditor()
	e.LineNumbers = true
	e.SetRect(Rect{X: 5, Y: 3, W: 20, H: 10})
	e.Cursor.Line = 0
	e.Cursor.Col = 2

	grid := makeGrid(25, 13)
	surface := NewRenderSurface(grid, Rect{X: 5, Y: 3, W: 20, H: 10})
	e.Render(surface)

	expectedX := 5 + e.GutterWidth() + 2
	if e.CursorX != expectedX {
		t.Fatalf("expected CursorX %d, got %d", expectedX, e.CursorX)
	}
}

func TestHorizontalScrollClampNoOverflow(t *testing.T) {
	e := newTestEditor()
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})
	e.Viewport.Width = 20

	ev := tcell.NewEventMouse(10, 5, tcell.WheelRight, tcell.ModNone)
	e.HandleEvent(ev)

	if e.Viewport.LeftCol != 0 {
		t.Errorf("expected LeftCol 0 when content fits, got %d", e.Viewport.LeftCol)
	}
}

func TestHorizontalScrollClampShiftWheel(t *testing.T) {
	e := newTestEditor()
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})
	e.Viewport.Width = 20

	ev := tcell.NewEventMouse(10, 5, tcell.WheelDown, tcell.ModShift)
	e.HandleEvent(ev)

	if e.Viewport.LeftCol != 0 {
		t.Errorf("expected LeftCol 0 when content fits with shift+wheel, got %d", e.Viewport.LeftCol)
	}
}

func TestHorizontalScrollAllowedWhenOverflow(t *testing.T) {
	buf := &buffer.Buffer{Lines: []string{"a]very long line that definitely overflows the viewport width of twenty chars"}}
	cur := &cursor.Cursor{Line: 0, Col: 0}
	vp := &view.Viewport{TopLine: 0, LeftCol: 0, Width: 20, Height: 10}
	e := NewEditorPaneWidget(buf, cur, vp)
	e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})

	ev := tcell.NewEventMouse(10, 5, tcell.WheelRight, tcell.ModNone)
	e.HandleEvent(ev)

	if e.Viewport.LeftCol == 0 {
		t.Error("expected LeftCol > 0 when content overflows")
	}
}

func TestModifiedWheelScrollsSidewaysWhenOverflow(t *testing.T) {
	for _, mod := range []tcell.ModMask{tcell.ModShift, tcell.ModAlt} {
		buf := &buffer.Buffer{Lines: []string{"a very long line that definitely overflows the viewport width of twenty chars"}}
		cur := &cursor.Cursor{Line: 0, Col: 0}
		vp := &view.Viewport{TopLine: 0, LeftCol: 0, Width: 20, Height: 10}
		e := NewEditorPaneWidget(buf, cur, vp)
		e.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})

		e.HandleEvent(tcell.NewEventMouse(10, 5, tcell.WheelDown, mod))
		if e.Viewport.LeftCol != 4 || e.Viewport.TopLine != 0 {
			t.Fatalf("mod %v wheel down: LeftCol=%d TopLine=%d, want 4 and 0", mod, e.Viewport.LeftCol, e.Viewport.TopLine)
		}
		e.HandleEvent(tcell.NewEventMouse(10, 5, tcell.WheelUp, mod))
		if e.Viewport.LeftCol != 0 {
			t.Fatalf("mod %v wheel up: LeftCol=%d, want 0", mod, e.Viewport.LeftCol)
		}
	}
}

// ensure term import is used
var _ = term.Cell{}

func TestTransformSelectionStaleAnchorBeyondLine(t *testing.T) {
	// Regression (chaos crash): anchor column beyond the line length must not panic.
	e := newTestEditor()
	e.Selection = &selection.Selection{}
	e.Selection.Start(0, 34) // anchor past end of "Hello" (5 runes)
	e.Cursor.Line = 1
	e.Cursor.Col = 2

	e.UpperCase() // must not panic

	if e.Buf.Lines[1][:2] != "WO" {
		t.Errorf("expected transformed text, got %q", e.Buf.Lines[1])
	}
}

func TestTransformSelectionAppliesAtEveryCursor(t *testing.T) {
	e := newMultiCursorEditor([]string{"ab ab", "ab"}, [][2]int{{0, 2}, {0, 5}, {1, 2}})
	e.Undo = &undo.UndoStack{}
	for i := range e.Multi.Cursors {
		cs := &e.Multi.Cursors[i]
		cs.Sel.Start(cs.Line, cs.Col-2)
	}
	e.syncFromMulti()

	// A length-changing transform checks that later selections on the same line shift.
	e.transformSelection(func(s string) string { return s + s })

	if got, want := strings.Join(e.Buf.Lines, "\n"), "abab abab\nabab"; got != want {
		t.Fatalf("buffer = %q, want %q", got, want)
	}
	for i, want := range [][4]int{{0, 0, 0, 4}, {0, 5, 0, 9}, {1, 0, 1, 4}} {
		cs := e.Multi.Cursors[i]
		got := [4]int{cs.Sel.Anchor.Line, cs.Sel.Anchor.Col, cs.Line, cs.Col}
		if !cs.Sel.Active || got != want {
			t.Fatalf("cursor %d = %v (active %v), want %v", i, got, cs.Sel.Active, want)
		}
	}
	e.Undo.Undo(e.Buf)
	if got := strings.Join(e.Buf.Lines, "\n"); got != "ab ab\nab" {
		t.Fatalf("one undo = %q, want original text", got)
	}
}

func TestScrollLineWithWrapKeepsCursor(t *testing.T) {
	e := newTestEditor()
	e.Buf.Lines = []string{"0123456789abcdefghijklmnopqrstuvwxyz", "next"}
	e.Cursor.Line, e.Cursor.Col = 0, 3
	e.WordWrap = true
	e.Viewport.Width = 10
	e.Viewport.Height = 5

	before := e.topRow(e.layout())
	e.scrollDown(1)
	if after := e.topRow(e.layout()); after != before+1 {
		t.Fatalf("scrollDown moved the viewport from row %d to %d, want %d", before, after, before+1)
	}
	if e.Cursor.Line != 0 || e.Cursor.Col != 3 {
		t.Fatalf("scrollDown moved the cursor to (%d,%d), want (0,3)", e.Cursor.Line, e.Cursor.Col)
	}
}

func TestSelectLineSingleNoSelection(t *testing.T) {
	e := newEditorWithLines("foobar", "baz")
	e.Selection = &selection.Selection{}
	e.Cursor.Line, e.Cursor.Col = 0, 0

	e.SelectLine()

	if e.Cursor.Line != 1 || e.Cursor.Col != 0 {
		t.Fatalf("cursor = (%d,%d), want (1,0)", e.Cursor.Line, e.Cursor.Col)
	}
	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("selection = %+v, want active anchor (0,0)", e.Selection)
	}
}

func TestSelectLineReplaceUndoRestoresBuffer(t *testing.T) {
	e := newEditorWithLines("foobar", "baz")
	e.Selection = &selection.Selection{}
	e.Cursor.Line, e.Cursor.Col = 0, 0
	e.Undo = &undo.UndoStack{}

	e.SelectLine()

	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("selection = %+v, want active anchor (0,0)", e.Selection)
	}
	if e.Cursor.Line != 1 || e.Cursor.Col != 0 {
		t.Fatalf("cursor = (%d,%d), want (1,0)", e.Cursor.Line, e.Cursor.Col)
	}

	// Typing over the selected "foobar\n" must be a single undoable replace
	// (delete + insert grouped), not separate deletion and insertion entries.
	e.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))

	if got := strings.Join(e.Buf.Lines, "\n"); got != "xbaz" {
		t.Fatalf("after replacement = %q, want %q", got, "xbaz")
	}

	e.Undo.Undo(e.Buf)
	if got := strings.Join(e.Buf.Lines, "\n"); got != "foobar\nbaz" {
		t.Fatalf("one undo = %q, want original buffer %q", got, "foobar\nbaz")
	}
}

func TestSelectLineSingleExpandsPartialToWholeLine(t *testing.T) {
	e := newEditorWithLines("foobar", "baz")
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 2}}
	e.Cursor.Line, e.Cursor.Col = 0, 4

	e.SelectLine()

	if e.Cursor.Line != 1 || e.Cursor.Col != 0 {
		t.Fatalf("cursor = (%d,%d), want (1,0)", e.Cursor.Line, e.Cursor.Col)
	}
	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("selection = %+v, want active anchor (0,0) covering whole line 0", e.Selection)
	}
}

func TestSelectLineSingleBackwardCoversAllSelectedLines(t *testing.T) {
	e := newEditorWithLines("foobar", "bazqux", "quux")
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 2, Col: 3}}
	e.Cursor.Line, e.Cursor.Col = 0, 1

	e.SelectLine()

	if e.Cursor.Line != 2 || e.Cursor.Col != 4 {
		t.Fatalf("cursor = (%d,%d), want (2,4)", e.Cursor.Line, e.Cursor.Col)
	}
	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("selection = %+v, want active anchor (0,0) covering lines 0-2", e.Selection)
	}
}

func TestSelectLineSingleExtendsExistingWholeLine(t *testing.T) {
	e := newEditorWithLines("a", "b", "c", "d", "e")
	e.Selection = &selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 0}}
	e.Cursor.Line, e.Cursor.Col = 3, 0

	e.SelectLine()

	if e.Cursor.Line != 4 || e.Cursor.Col != 0 {
		t.Fatalf("cursor = (%d,%d), want (4,0)", e.Cursor.Line, e.Cursor.Col)
	}
	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("selection = %+v, want active anchor (0,0) extended to line 4", e.Selection)
	}
}

func TestSelectLineMultiStartsAtColumnZero(t *testing.T) {
	e := newEditorWithLines("aaaa", "bbbb", "cccc")
	e.Cursor.Line, e.Cursor.Col = 0, 2
	e.Multi = multicursor.New(0, 2)
	e.Multi.Add(1, 2)
	e.Selection = &selection.Selection{}

	e.SelectLine()

	if e.Cursor.Line != 1 || e.Cursor.Col != 0 {
		t.Fatalf("primary cursor = (%d,%d), want (1,0)", e.Cursor.Line, e.Cursor.Col)
	}
	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("primary selection = %+v, want active anchor (0,0)", e.Selection)
	}
	want := [][3]int{
		{0, 0, 1},
		{1, 0, 2},
	}
	for i, w := range want {
		cs := &e.Multi.Cursors[i]
		if !cs.Sel.Active || cs.Sel.Anchor.Line != w[0] || cs.Sel.Anchor.Col != w[1] || cs.Line != w[2] || cs.Col != 0 {
			t.Fatalf("cursor %d = line:%d col:%d anchor:(%d,%d) active:%v, want line:%d col:%d anchor:(%d,%d) active:true",
				i, cs.Line, cs.Col, cs.Sel.Anchor.Line, cs.Sel.Anchor.Col, cs.Sel.Active, w[2], 0, w[0], w[1])
		}
	}
}

func TestSelectLineMultiExpandsExistingPartialSelections(t *testing.T) {
	e := newEditorWithLines("foobar", "bazqux", "quux")
	e.Cursor.Line, e.Cursor.Col = 0, 4
	e.Multi = multicursor.New(0, 4)
	e.Multi.Add(1, 2)
	e.Selection = &selection.Selection{}
	e.Multi.Cursors[0].Sel = selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 2}}
	e.Multi.Cursors[1].Sel = selection.Selection{Active: true, Anchor: selection.Position{Line: 1, Col: 2}}
	e.syncFromMulti()

	e.SelectLine()

	if e.Cursor.Line != 1 || e.Cursor.Col != 0 {
		t.Fatalf("primary cursor = (%d,%d), want (1,0)", e.Cursor.Line, e.Cursor.Col)
	}
	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("primary selection = %+v, want active anchor (0,0)", e.Selection)
	}
	// Each cursor selects its whole line starting at column 0.
	want := [][3]int{{0, 0, 1}, {1, 0, 2}}
	for i, w := range want {
		cs := &e.Multi.Cursors[i]
		if !cs.Sel.Active || cs.Sel.Anchor.Line != w[0] || cs.Sel.Anchor.Col != w[1] || cs.Line != w[2] || cs.Col != 0 {
			t.Fatalf("cursor %d = line:%d col:%d anchor:(%d,%d) active:%v, want line:%d col:%d anchor:(%d,%d) active:true",
				i, cs.Line, cs.Col, cs.Sel.Anchor.Line, cs.Sel.Anchor.Col, cs.Sel.Active, w[2], 0, w[0], w[1])
		}
	}
}

func TestSelectLineMultiExtendsExistingWholeLineSelections(t *testing.T) {
	e := newEditorWithLines("a", "b", "c", "d", "e", "f")
	e.Multi = multicursor.New(1, 0)
	e.Multi.Add(3, 0)
	e.Selection = &selection.Selection{}
	e.Multi.Cursors[0].Sel = selection.Selection{Active: true, Anchor: selection.Position{Line: 0, Col: 0}}
	e.Multi.Cursors[1].Sel = selection.Selection{Active: true, Anchor: selection.Position{Line: 2, Col: 0}}
	e.syncFromMulti()

	e.SelectLine()

	if e.Cursor.Line != 2 || e.Cursor.Col != 0 {
		t.Fatalf("primary cursor = (%d,%d), want (2,0)", e.Cursor.Line, e.Cursor.Col)
	}
	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("primary selection = %+v, want active anchor (0,0)", e.Selection)
	}
	want := [][3]int{{0, 0, 2}, {2, 0, 4}}
	for i, w := range want {
		cs := &e.Multi.Cursors[i]
		if !cs.Sel.Active || cs.Sel.Anchor.Line != w[0] || cs.Sel.Anchor.Col != w[1] || cs.Line != w[2] || cs.Col != 0 {
			t.Fatalf("cursor %d = line:%d col:%d anchor:(%d,%d) active:%v, want line:%d col:%d anchor:(%d,%d) active:true",
				i, cs.Line, cs.Col, cs.Sel.Anchor.Line, cs.Sel.Anchor.Col, cs.Sel.Active, w[2], 0, w[0], w[1])
		}
	}
}

func TestSelectLineMultiBackwardCoversAllSelectedLines(t *testing.T) {
	e := newEditorWithLines("foobar", "bazqux", "quux", "corge", "grault")
	e.Multi = multicursor.New(0, 1)
	e.Multi.Add(3, 1)
	e.Selection = &selection.Selection{}
	e.Multi.Cursors[0].Sel = selection.Selection{Active: true, Anchor: selection.Position{Line: 2, Col: 3}}
	e.Multi.Cursors[1].Sel = selection.Selection{Active: true, Anchor: selection.Position{Line: 4, Col: 2}}
	e.syncFromMulti()

	e.SelectLine()

	if e.Cursor.Line != 3 || e.Cursor.Col != 0 {
		t.Fatalf("primary cursor = (%d,%d), want (3,0)", e.Cursor.Line, e.Cursor.Col)
	}
	if !e.Selection.Active || e.Selection.Anchor.Line != 0 || e.Selection.Anchor.Col != 0 {
		t.Fatalf("primary selection = %+v, want active anchor (0,0)", e.Selection)
	}
	want := []struct {
		anchorLine, anchorCol, line, col int
	}{
		{0, 0, 3, 0},
		{3, 0, 4, 6},
	}
	for i, w := range want {
		cs := &e.Multi.Cursors[i]
		if !cs.Sel.Active || cs.Sel.Anchor.Line != w.anchorLine || cs.Sel.Anchor.Col != w.anchorCol || cs.Line != w.line || cs.Col != w.col {
			t.Fatalf("cursor %d = line:%d col:%d anchor:(%d,%d) active:%v, want line:%d col:%d anchor:(%d,%d) active:true",
				i, cs.Line, cs.Col, cs.Sel.Anchor.Line, cs.Sel.Anchor.Col, cs.Sel.Active, w.line, w.col, w.anchorLine, w.anchorCol)
		}
	}
}
