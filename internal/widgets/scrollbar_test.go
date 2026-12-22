package widgets

import (
	"fmt"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestScrollRangeEdgeCases(t *testing.T) {
	tests := []struct {
		name            string
		track           int
		content         int
		offset          int
		wantVisible     bool
		wantOffset      int
		wantThumbStart  int
		wantThumbLength int
	}{
		{name: "zero track", track: 0, content: 10, offset: 4, wantOffset: 0},
		{name: "negative dimensions", track: -2, content: -1, offset: 4, wantOffset: 0},
		{name: "content smaller", track: 10, content: 5, offset: 4, wantOffset: 0, wantThumbLength: 10},
		{name: "content equal", track: 10, content: 10, offset: 4, wantOffset: 0, wantThumbLength: 10},
		{name: "one cell overflow", track: 1, content: 2, offset: 1, wantVisible: true, wantOffset: 1, wantThumbLength: 1},
		{name: "negative offset", track: 10, content: 100, offset: -4, wantVisible: true, wantOffset: 0, wantThumbLength: 1},
		{name: "oversized offset", track: 10, content: 100, offset: 500, wantVisible: true, wantOffset: 90, wantThumbStart: 9, wantThumbLength: 1},
		{name: "middle offset", track: 10, content: 20, offset: 5, wantVisible: true, wantOffset: 5, wantThumbStart: 2, wantThumbLength: 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newScrollRange(tt.track, tt.content, tt.offset)
			if got := r.visible(); got != tt.wantVisible {
				t.Fatalf("visible = %v, want %v", got, tt.wantVisible)
			}
			if r.offset != tt.wantOffset {
				t.Fatalf("offset = %d, want %d", r.offset, tt.wantOffset)
			}
			start, length := r.thumb()
			if start != tt.wantThumbStart || length != tt.wantThumbLength {
				t.Fatalf("thumb = (%d,%d), want (%d,%d)", start, length, tt.wantThumbStart, tt.wantThumbLength)
			}
		})
	}
}

func TestScrollRangeMappingIsMonotonicWithExactEndpoints(t *testing.T) {
	for _, track := range []int{2, 3, 10, 17} {
		r := newScrollRange(track, 101, 0)
		_, thumbLength := r.thumb()
		maxThumbStart := track - thumbLength
		previous := -1
		for position := -3; position <= maxThumbStart+3; position++ {
			offset := r.offsetForThumb(position)
			if offset < previous {
				t.Fatalf("track %d mapping decreased at %d: %d < %d", track, position, offset, previous)
			}
			previous = offset
		}
		if got := r.offsetForThumb(0); got != 0 {
			t.Fatalf("track %d start offset = %d, want 0", track, got)
		}
		if got := r.offsetForThumb(maxThumbStart); got != r.maxOffset() {
			t.Fatalf("track %d end offset = %d, want %d", track, got, r.maxOffset())
		}
		bottom := newScrollRange(track, 101, r.maxOffset())
		start, length := bottom.thumb()
		if start+length != track {
			t.Fatalf("track %d bottom thumb ends at %d, want %d", track, start+length, track)
		}
	}
}

const (
	harnessRenderX = 2
	harnessRenderY = 1
	harnessHitX    = 12
	harnessHitY    = 21
)

type scrollbarHarness struct {
	name       string
	glyph      rune
	render     func(*testSurface) bool
	setRange   func(track, content, offset int)
	handle     func(tcell.Event) (int, EventResult)
	cancel     func() bool
	isDragging func() bool
	mouse      func(position int, buttons tcell.ButtonMask) *tcell.EventMouse
	cell       func(*testSurface, int) term.Cell
}

func newScrollbarHarness(horizontal bool) scrollbarHarness {
	if horizontal {
		bar := &HScrollbar{X: harnessHitX, Y: harnessHitY, Width: 10}
		return scrollbarHarness{
			name:       "horizontal",
			glyph:      '▄',
			render:     func(surface *testSurface) bool { return bar.Render(surface, harnessRenderX, harnessRenderY) },
			setRange:   func(track, content, offset int) { bar.Width, bar.TotalCols, bar.LeftCol = track, content, offset },
			handle:     bar.HandleEvent,
			cancel:     bar.CancelDrag,
			isDragging: bar.IsDragging,
			mouse: func(position int, buttons tcell.ButtonMask) *tcell.EventMouse {
				return tcell.NewEventMouse(harnessHitX+position, harnessHitY, buttons, 0)
			},
			cell: func(surface *testSurface, position int) term.Cell {
				return surface.cells[harnessRenderY][harnessRenderX+position]
			},
		}
	}

	bar := &Scrollbar{X: harnessHitX, Y: harnessHitY, Height: 10}
	return scrollbarHarness{
		name:       "vertical",
		glyph:      '█',
		render:     func(surface *testSurface) bool { return bar.Render(surface, harnessRenderX, harnessRenderY) },
		setRange:   func(track, content, offset int) { bar.Height, bar.TotalItems, bar.TopItem = track, content, offset },
		handle:     bar.HandleEvent,
		cancel:     bar.CancelDrag,
		isDragging: bar.IsDragging,
		mouse: func(position int, buttons tcell.ButtonMask) *tcell.EventMouse {
			return tcell.NewEventMouse(harnessHitX, harnessHitY+position, buttons, 0)
		},
		cell: func(surface *testSurface, position int) term.Cell {
			return surface.cells[harnessRenderY+position][harnessRenderX]
		},
	}
}

func TestScrollbarOrientationRenderAndInteractionParity(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		h := newScrollbarHarness(horizontal)
		t.Run(h.name, func(t *testing.T) {
			surface := newTestSurface(20, 20)
			h.setRange(10, 20, 0)
			h.render(surface)
			thumbStart, thumbLength := newScrollRange(10, 20, 0).thumb()
			for position := range 10 {
				cell := h.cell(surface, position)
				if cell.Ch != h.glyph {
					t.Fatalf("cell %d glyph = %q, want %q", position, cell.Ch, h.glyph)
				}
				wantStyle := term.StyleScrollbar
				if position >= thumbStart && position < thumbStart+thumbLength {
					wantStyle = term.StyleScrollbarThumb
				}
				if cell.Style != wantStyle {
					t.Fatalf("cell %d style = %v, want %v", position, cell.Style, wantStyle)
				}
			}

			if offset, result := h.handle(h.mouse(6, tcell.Button1)); result != EventCaptured || offset != 8 {
				t.Fatalf("centered track press = (%d,%v), want (8,captured)", offset, result)
			}
			if offset, result := h.handle(h.mouse(30, tcell.Button1)); result != EventCaptured || offset != 10 {
				t.Fatalf("outside-track held drag = (%d,%v), want (10,captured)", offset, result)
			}
			if _, result := h.handle(h.mouse(30, tcell.ButtonNone)); result != EventConsumed {
				t.Fatalf("owned release result = %v, want consumed", result)
			}
			if h.isDragging() {
				t.Fatal("owned release retained drag state")
			}
		})
	}
}

func TestScrollbarGrabOffsetPreserved(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		h := newScrollbarHarness(horizontal)
		t.Run(h.name, func(t *testing.T) {
			h.setRange(10, 20, 5)
			h.render(newTestSurface(20, 20))
			if _, result := h.handle(h.mouse(6, tcell.Button1)); result != EventCaptured {
				t.Fatalf("thumb press result = %v, want captured", result)
			}
			if offset, result := h.handle(h.mouse(5, tcell.Button1)); result != EventCaptured || offset != 2 {
				t.Fatalf("grab-offset drag = (%d,%v), want (2,captured)", offset, result)
			}
		})
	}
}

func TestScrollbarCancelAndRangeInvalidationParity(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		h := newScrollbarHarness(horizontal)
		t.Run(h.name, func(t *testing.T) {
			surface := newTestSurface(20, 20)
			h.setRange(10, 20, 0)
			h.render(surface)
			h.handle(h.mouse(0, tcell.Button1))
			if !h.cancel() || h.isDragging() || h.cancel() {
				t.Fatal("explicit cancellation was not stateful and idempotent")
			}

			h.handle(h.mouse(0, tcell.Button1))
			h.setRange(10, 40, 0)
			if invalidated := h.render(surface); invalidated || !h.isDragging() {
				t.Fatal("content growth canceled capture")
			}
			h.setRange(10, 10, 0)
			if invalidated := h.render(surface); !invalidated || h.isDragging() {
				t.Fatal("shrink-to-fit did not invalidate capture")
			}
		})
	}
}

func TestScrollbarOneCellTrackClampsOutsideDragToEndpoints(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		h := newScrollbarHarness(horizontal)
		t.Run(h.name, func(t *testing.T) {
			h.setRange(1, 5, 0)
			h.render(newTestSurface(20, 20))
			if _, result := h.handle(h.mouse(0, tcell.Button1)); result != EventCaptured {
				t.Fatalf("one-cell press result = %v, want captured", result)
			}
			if offset, result := h.handle(h.mouse(2, tcell.Button1)); result != EventCaptured || offset != 4 {
				t.Fatalf("positive outside drag = (%d,%v), want (4,captured)", offset, result)
			}
			if offset, result := h.handle(h.mouse(-2, tcell.Button1)); result != EventCaptured || offset != 0 {
				t.Fatalf("negative outside drag = (%d,%v), want (0,captured)", offset, result)
			}
		})
	}
}

func TestReleaseInvisibleScrollbarDoesNotCapture(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		h := newScrollbarHarness(horizontal)
		t.Run(h.name, func(t *testing.T) {
			h.setRange(10, 2, 0)
			h.render(newTestSurface(20, 20))
			if _, result := h.handle(h.mouse(0, tcell.Button1)); result != EventIgnored || h.isDragging() {
				t.Fatal("invisible scrollbar intercepted a pointer press")
			}

			h.setRange(10, 20, 0)
			h.render(newTestSurface(20, 20))
			if _, result := h.handle(h.mouse(-1, tcell.Button1)); result != EventIgnored || h.isDragging() {
				t.Fatal("idle scrollbar captured a press outside its stored hit track")
			}
		})
	}
}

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

func markClickScrollbar() *Scrollbar {
	return &Scrollbar{Height: 10, TotalItems: 1000, Marks: []ScrollMark{
		{Item: 700, Count: 1, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 715, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
	}}
}

func pressScrollbar(s *Scrollbar, y int, btn tcell.ButtonMask) (int, EventResult) {
	return s.HandleEvent(tcell.NewEventMouse(s.X, s.Y+y, btn, tcell.ModNone))
}

func TestScrollbarClickOnMarkScrollsToItAndStaysThere(t *testing.T) {
	s := markClickScrollbar()
	// Both marks share row 7 (slots 56 and 57); the deleted one ranks higher.
	top, result := pressScrollbar(s, 7, tcell.Button1)
	if result != EventCaptured || top != 715-markClickContext {
		t.Fatalf("click on the marked row = (%d, %v), want (%d, captured)", top, result, 715-markClickContext)
	}
	if top, _ := pressScrollbar(s, 2, tcell.Button1); top != 715-markClickContext {
		t.Fatalf("moving with the button held scrolled to %d, want to stay at %d", top, 715-markClickContext)
	}
	pressScrollbar(s, 2, tcell.ButtonNone)
	proportional := s.rangeModel().offsetForThumb(2)
	if top, _ := pressScrollbar(s, 2, tcell.Button1); top != proportional {
		t.Fatalf("a new click on an unmarked row after release = %d, want the proportional %d", top, proportional)
	}
}

func TestScrollbarClickOnThumbOverMarkStillDrags(t *testing.T) {
	s := markClickScrollbar()
	s.TopItem = 770
	if thumbTop, _ := s.ThumbPos(); thumbTop != 7 {
		t.Fatalf("thumb top = %d, want 7 so it covers the marks", thumbTop)
	}
	top, result := pressScrollbar(s, 7, tcell.Button1)
	if result != EventCaptured || top != 770 || !s.IsDragging() {
		t.Fatalf("click on the thumb = (%d, %v), dragging %v; want (770, captured) and a drag", top, result, s.IsDragging())
	}
}

func TestScrollbarThumbStaysVisibleOverMarks(t *testing.T) {
	s := &Scrollbar{Height: 10, TotalItems: 20, Marks: []ScrollMark{
		{Item: 0, Count: 2, Style: term.StyleScrollMarkAdded, Rank: 1},
		{Item: 1, Count: 1, Style: term.StyleScrollMarkDeleted, Rank: 3},
	}}
	grid := newTestSurface(1, 10)
	s.Render(grid, 0, 0)
	want := term.Cell{Ch: '▐', Style: term.StyleScrollMarkDeleted, BgStyle: term.StyleScrollbarThumbFill}
	if grid.cells[0][0] != want {
		t.Fatalf("thumb row over marks = %+v, want %+v", grid.cells[0][0], want)
	}
	if want := (term.Cell{Ch: '█', Style: term.StyleScrollbarThumb}); grid.cells[1][0] != want {
		t.Fatalf("unmarked thumb row = %+v, want %+v", grid.cells[1][0], want)
	}
}

func TestScrollbarClickOnUnmarkedTrackScrollsProportionally(t *testing.T) {
	s := markClickScrollbar()
	top, result := pressScrollbar(s, 3, tcell.Button1)
	proportional := s.rangeModel().offsetForThumb(3)
	if result != EventCaptured || top != proportional || !s.IsDragging() {
		t.Fatalf("click on an unmarked row = (%d, %v), dragging %v; want (%d, captured) and a drag", top, result, s.IsDragging(), proportional)
	}
}
