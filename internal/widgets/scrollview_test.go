package widgets

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

// scrollTestChild is a simple scrollable widget for testing.
type scrollTestChild struct {
	BaseWidget
	contentW int
	contentH int
}

func newScrollTestChild(w, h int) *scrollTestChild {
	return &scrollTestChild{contentW: w, contentH: h}
}

func (c *scrollTestChild) Height() int                            { return 0 }
func (c *scrollTestChild) Width() int                             { return 0 }
func (c *scrollTestChild) ScrollSize() (int, int)                 { return c.contentW, c.contentH }
func (c *scrollTestChild) HandleEvent(ev tcell.Event) EventResult { return EventIgnored }

func (c *scrollTestChild) Render(surface Surface) {
	w, h := surface.Size()
	for y := 0; y < h && y < c.contentH; y++ {
		for x := 0; x < w && x < c.contentW; x++ {
			// Fill each row with a letter based on the row number (A, B, C, ...)
			ch := rune('A' + y%26)
			surface.SetCell(x, y, term.Cell{Ch: ch, Style: term.StyleDefault})
		}
	}
}

func TestScrollViewContentSmallerThanViewport(t *testing.T) {
	child := newScrollTestChild(10, 5)
	sv := NewScrollViewWidget(child)

	// Viewport is 20x10 but content is only 10x5: no scrollbar needed
	s := renderWidget(sv, 0, 0, 20, 10)

	// Content should render at top
	if s.cells[0][0].Ch != 'A' {
		t.Errorf("expected 'A' at row 0, got %c", s.cells[0][0].Ch)
	}
	if s.cells[4][0].Ch != 'E' {
		t.Errorf("expected 'E' at row 4, got %c", s.cells[4][0].Ch)
	}

	// No scrollbar in the rightmost column (content fits)
	scrollbarStyle := s.cells[0][19].Style
	if scrollbarStyle == term.StyleScrollbar || scrollbarStyle == term.StyleScrollbarThumb {
		t.Error("should not have scrollbar when content fits in viewport")
	}
}

func TestScrollViewContentTallerThanViewport(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)

	// Viewport is 20x10, content is 15x30: vertical scrollbar needed
	s := renderWidget(sv, 0, 0, 20, 10)

	// Content renders at top
	if s.cells[0][0].Ch != 'A' {
		t.Errorf("expected 'A' at row 0, got %c", s.cells[0][0].Ch)
	}

	// Scrollbar should be visible on the right edge (x=19)
	hasScrollbar := false
	for y := 0; y < 10; y++ {
		style := s.cells[y][19].Style
		if style == term.StyleScrollbar || style == term.StyleScrollbarThumb {
			hasScrollbar = true
			break
		}
	}
	if !hasScrollbar {
		t.Error("should have vertical scrollbar when content is taller than viewport")
	}
}

func TestScrollViewScrollbarCaptureLifecycle(t *testing.T) {
	sv := NewScrollViewWidget(newScrollTestChild(15, 30))
	renderWidget(sv, 0, 0, 20, 10)
	invalidations := 0
	sv.SetPointerCaptureInvalidated(func() { invalidations++ })

	if got := sv.HandleEvent(tcell.NewEventMouse(19, 0, tcell.Button1, 0)); got != EventCaptured {
		t.Fatalf("scrollbar press result = %v, want captured", got)
	}
	if !sv.OwnsPointerCapture() {
		t.Fatal("scroll view did not report scrollbar capture")
	}
	if got := sv.HandleEvent(tcell.NewEventMouse(30, 30, tcell.ButtonNone, 0)); got != EventConsumed {
		t.Fatalf("owned release result = %v, want consumed", got)
	}
	if sv.OwnsPointerCapture() || invalidations != 0 {
		t.Fatalf("normal release retained capture or notified: invalidations=%d", invalidations)
	}

	sv.HandleEvent(tcell.NewEventMouse(19, 0, tcell.Button1, 0))
	if !sv.CancelPointerCapture() || sv.OwnsPointerCapture() {
		t.Fatal("scroll view did not cancel scrollbar capture")
	}
	if invalidations != 1 {
		t.Fatalf("capture invalidations = %d, want 1", invalidations)
	}

	sv.HandleEvent(tcell.NewEventMouse(19, 0, tcell.Button1, 0))
	if !sv.InvalidatePointerInteraction() || sv.OwnsPointerCapture() {
		t.Fatal("scroll view did not invalidate scrollbar capture")
	}
	if invalidations != 2 {
		t.Fatalf("capture invalidations = %d, want 2", invalidations)
	}
}

func TestScrollViewWheelDown(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)
	renderWidget(sv, 0, 0, 20, 10)

	if sv.scrollY != 0 {
		t.Fatalf("initial scrollY should be 0, got %d", sv.scrollY)
	}

	// Scroll down
	wheelDown := tcell.NewEventMouse(5, 5, tcell.WheelDown, tcell.ModNone)
	result := sv.HandleEvent(wheelDown)
	if result != EventConsumed {
		t.Error("wheel down should be consumed")
	}
	if sv.scrollY != 3 {
		t.Errorf("expected scrollY=3 after wheel down, got %d", sv.scrollY)
	}

	// Scroll down again
	sv.HandleEvent(wheelDown)
	if sv.scrollY != 6 {
		t.Errorf("expected scrollY=6 after second wheel down, got %d", sv.scrollY)
	}
}

func TestScrollViewWheelUp(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)
	renderWidget(sv, 0, 0, 20, 10)

	// Scroll down first
	wheelDown := tcell.NewEventMouse(5, 5, tcell.WheelDown, tcell.ModNone)
	sv.HandleEvent(wheelDown)
	sv.HandleEvent(wheelDown)
	if sv.scrollY != 6 {
		t.Fatalf("scrollY should be 6, got %d", sv.scrollY)
	}

	// Scroll up
	wheelUp := tcell.NewEventMouse(5, 5, tcell.WheelUp, tcell.ModNone)
	result := sv.HandleEvent(wheelUp)
	if result != EventConsumed {
		t.Error("wheel up should be consumed")
	}
	if sv.scrollY != 3 {
		t.Errorf("expected scrollY=3 after wheel up, got %d", sv.scrollY)
	}
}

func TestScrollViewClampsAtTop(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)
	renderWidget(sv, 0, 0, 20, 10)

	// Try to scroll up from 0
	wheelUp := tcell.NewEventMouse(5, 5, tcell.WheelUp, tcell.ModNone)
	sv.HandleEvent(wheelUp)
	if sv.scrollY != 0 {
		t.Errorf("scrollY should clamp at 0, got %d", sv.scrollY)
	}

	// Scroll up multiple times
	for i := 0; i < 10; i++ {
		sv.HandleEvent(wheelUp)
	}
	if sv.scrollY != 0 {
		t.Errorf("scrollY should remain 0 after many wheel ups, got %d", sv.scrollY)
	}
}

func TestScrollViewClampsAtBottom(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)
	renderWidget(sv, 0, 0, 20, 10)

	// Scroll down many times to exceed content
	wheelDown := tcell.NewEventMouse(5, 5, tcell.WheelDown, tcell.ModNone)
	for i := 0; i < 20; i++ {
		sv.HandleEvent(wheelDown)
	}

	// Content height = 30, viewport height = 10, max scrollY = 20
	maxScroll := 30 - 10
	if sv.scrollY > maxScroll {
		t.Errorf("scrollY should clamp at %d, got %d", maxScroll, sv.scrollY)
	}
	if sv.scrollY < 0 {
		t.Errorf("scrollY should not be negative, got %d", sv.scrollY)
	}
}

func TestScrollViewContentRendersWithScroll(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)

	// First render at top
	s := renderWidget(sv, 0, 0, 20, 10)
	if s.cells[0][0].Ch != 'A' {
		t.Errorf("expected 'A' at row 0 before scroll, got %c", s.cells[0][0].Ch)
	}

	// Scroll down 3 rows
	wheelDown := tcell.NewEventMouse(5, 5, tcell.WheelDown, tcell.ModNone)
	sv.HandleEvent(wheelDown)

	// Re-render after scroll
	s2 := renderWidget(sv, 0, 0, 20, 10)
	// After scrolling 3, row 0 of viewport shows content row 3 = 'D'
	if s2.cells[0][0].Ch != 'D' {
		t.Errorf("expected 'D' at row 0 after scrolling 3, got %c", s2.cells[0][0].Ch)
	}
}

// keyEatingChild consumes key events when eat is set, to prove the scroll view
// only scrolls on keys the child ignored.
type keyEatingChild struct {
	*scrollTestChild
	eat bool
}

func (c *keyEatingChild) HandleEvent(ev tcell.Event) EventResult {
	if c.eat {
		return EventConsumed
	}
	return c.scrollTestChild.HandleEvent(ev)
}

func TestScrollViewKeyScroll(t *testing.T) {
	key := func(k tcell.Key) *tcell.EventKey {
		return tcell.NewEventKey(k, "", tcell.ModNone)
	}

	// 20x10 viewport over 15x30 content: view height 10, max scroll 20.
	setup := func() *ScrollViewWidget {
		sv := NewScrollViewWidget(newScrollTestChild(15, 30))
		sv.KeyScroll = true
		renderWidget(sv, 0, 0, 20, 10)
		return sv
	}

	t.Run("disabled by default", func(t *testing.T) {
		sv := NewScrollViewWidget(newScrollTestChild(15, 30))
		renderWidget(sv, 0, 0, 20, 10)
		for _, k := range []tcell.Key{tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd} {
			if got := sv.HandleEvent(key(k)); got != EventIgnored || sv.scrollY != 0 {
				t.Fatalf("disabled scroll view handled %v: result=%v scrollY=%d", k, got, sv.scrollY)
			}
		}
	})

	t.Run("up and down one row", func(t *testing.T) {
		sv := setup()
		if got := sv.HandleEvent(key(tcell.KeyDown)); got != EventConsumed || sv.scrollY != 1 {
			t.Fatalf("down: result=%v scrollY=%d, want consumed/1", got, sv.scrollY)
		}
		sv.HandleEvent(key(tcell.KeyDown))
		if got := sv.HandleEvent(key(tcell.KeyUp)); got != EventConsumed || sv.scrollY != 1 {
			t.Fatalf("up: result=%v scrollY=%d, want consumed/1", got, sv.scrollY)
		}
		sv.HandleEvent(key(tcell.KeyUp))
		if got := sv.HandleEvent(key(tcell.KeyUp)); got != EventConsumed || sv.scrollY != 0 {
			t.Fatalf("up clamped at top: result=%v scrollY=%d, want consumed/0", got, sv.scrollY)
		}
	})

	t.Run("page keys scroll a viewport", func(t *testing.T) {
		sv := setup()
		if got := sv.HandleEvent(key(tcell.KeyPgDn)); got != EventConsumed || sv.scrollY != 10 {
			t.Fatalf("pgdn: result=%v scrollY=%d, want consumed/10", got, sv.scrollY)
		}
		if got := sv.HandleEvent(key(tcell.KeyPgUp)); got != EventConsumed || sv.scrollY != 0 {
			t.Fatalf("pgup: result=%v scrollY=%d, want consumed/0", got, sv.scrollY)
		}
	})

	t.Run("home and end jump to the edges", func(t *testing.T) {
		sv := setup()
		if got := sv.HandleEvent(key(tcell.KeyEnd)); got != EventConsumed || sv.scrollY != 20 {
			t.Fatalf("end: result=%v scrollY=%d, want consumed/20", got, sv.scrollY)
		}
		if got := sv.HandleEvent(key(tcell.KeyHome)); got != EventConsumed || sv.scrollY != 0 {
			t.Fatalf("home: result=%v scrollY=%d, want consumed/0", got, sv.scrollY)
		}
	})

	t.Run("clamps at both ends", func(t *testing.T) {
		sv := setup()
		sv.HandleEvent(key(tcell.KeyPgDn))
		sv.HandleEvent(key(tcell.KeyPgDn))
		sv.HandleEvent(key(tcell.KeyPgDn))
		if sv.scrollY != 20 {
			t.Fatalf("pgdn x3: scrollY=%d, want clamped 20", sv.scrollY)
		}
		sv.HandleEvent(key(tcell.KeyPgUp))
		sv.HandleEvent(key(tcell.KeyPgUp))
		sv.HandleEvent(key(tcell.KeyPgUp))
		if sv.scrollY != 0 {
			t.Fatalf("pgup x3: scrollY=%d, want clamped 0", sv.scrollY)
		}
	})

	t.Run("child-consumed keys never scroll", func(t *testing.T) {
		sv := NewScrollViewWidget(&keyEatingChild{scrollTestChild: newScrollTestChild(15, 30), eat: true})
		sv.KeyScroll = true
		renderWidget(sv, 0, 0, 20, 10)
		for _, k := range []tcell.Key{tcell.KeyDown, tcell.KeyPgDn, tcell.KeyEnd} {
			if got := sv.HandleEvent(key(k)); got != EventConsumed || sv.scrollY != 0 {
				t.Fatalf("child consumed %v but view scrolled: result=%v scrollY=%d", k, got, sv.scrollY)
			}
		}
	})

	t.Run("other keys still ignored", func(t *testing.T) {
		sv := setup()
		if got := sv.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "j", tcell.ModNone)); got != EventIgnored || sv.scrollY != 0 {
			t.Fatalf("rune key: result=%v scrollY=%d, want ignored/0", got, sv.scrollY)
		}
	})
}

func TestScrollViewFocusable(t *testing.T) {
	child := newScrollTestChild(10, 10)
	sv := NewScrollViewWidget(child)

	if !sv.Focusable() {
		t.Error("scroll view should be focusable")
	}
	sv.SetFocused(true)
	if !sv.IsFocused() {
		t.Error("scroll view should report focused after SetFocused(true)")
	}
	sv.SetFocused(false)
	if sv.IsFocused() {
		t.Error("scroll view should not report focused after SetFocused(false)")
	}
}

func TestScrollViewWidgetChildren(t *testing.T) {
	child := newScrollTestChild(10, 10)
	sv := NewScrollViewWidget(child)

	children := sv.WidgetChildren()
	if len(children) != 1 {
		t.Fatalf("expected 1 child, got %d", len(children))
	}

	sv2 := &ScrollViewWidget{}
	children2 := sv2.WidgetChildren()
	if children2 != nil {
		t.Error("WidgetChildren should return nil when no child")
	}
}

func TestScrollViewHeightWidth(t *testing.T) {
	child := newScrollTestChild(10, 10)
	sv := NewScrollViewWidget(child)

	// ScrollView returns 0 for both (flexible sizing)
	if sv.Height() != 0 {
		t.Errorf("expected Height()=0, got %d", sv.Height())
	}
	if sv.Width() != 0 {
		t.Errorf("expected Width()=0, got %d", sv.Width())
	}
}

func TestScrollViewBoxModelApplied(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)
	sv.SetBoxModel(BoxModel{
		PaddingTop:  1,
		PaddingLeft: 2,
	})

	s := renderWidget(sv, 0, 0, 25, 15)

	// With padding top=1, left=2, the content should start at (2,1)
	// The first content row starts at y=1 (after padding top)
	// and at x=2 (after padding left)
	if s.cells[1][2].Ch != 'A' {
		t.Errorf("expected 'A' at (2,1) after padding, got %c", s.cells[1][2].Ch)
	}
}

func TestScrollViewEnsureVisible(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)
	sv.SetRect(Rect{X: 0, Y: 0, W: 20, H: 10})

	// Initially scrollY=0, viewport shows rows 0-9
	// Ensure row 15 is visible: should scroll down
	sv.EnsureVisible(0, 15)
	if sv.scrollY <= 0 {
		t.Error("EnsureVisible to row 15 should scroll down")
	}
	// Row 15 should be within [scrollY, scrollY+viewH)
	// viewH is 10 (no scrollbar on x since 15 < 20)
	if sv.scrollY > 15 {
		t.Errorf("scrollY should be <= 15 to show row 15, got %d", sv.scrollY)
	}

	// Ensure row 0 is visible: should scroll back up
	sv.EnsureVisible(0, 0)
	if sv.scrollY != 0 {
		t.Errorf("EnsureVisible to row 0 should set scrollY=0, got %d", sv.scrollY)
	}
}

func TestScrollViewNoChildRender(t *testing.T) {
	sv := &ScrollViewWidget{}

	// Should not panic when rendering with nil child
	s := renderWidget(sv, 0, 0, 20, 10)
	_ = s
}

func TestScrollViewHorizontalWheelRight(t *testing.T) {
	child := newScrollTestChild(60, 5)
	sv := NewScrollViewWidget(child)
	renderWidget(sv, 0, 0, 20, 10)

	ev := tcell.NewEventMouse(5, 5, tcell.WheelRight, tcell.ModNone)
	result := sv.HandleEvent(ev)
	if result != EventConsumed {
		t.Error("WheelRight should be consumed")
	}
	if sv.scrollX != 3 {
		t.Errorf("expected scrollX=3 after WheelRight, got %d", sv.scrollX)
	}
}

func TestScrollViewModifiedWheelScrollsSideways(t *testing.T) {
	for _, mod := range []tcell.ModMask{tcell.ModShift, tcell.ModAlt} {
		child := newScrollTestChild(60, 60)
		sv := NewScrollViewWidget(child)
		renderWidget(sv, 0, 0, 20, 10)

		sv.HandleEvent(tcell.NewEventMouse(5, 5, tcell.WheelDown, mod))
		if sv.scrollX != 3 || sv.scrollY != 0 {
			t.Fatalf("mod %v wheel down: scrollX=%d scrollY=%d, want 3 and 0", mod, sv.scrollX, sv.scrollY)
		}
		sv.HandleEvent(tcell.NewEventMouse(5, 5, tcell.WheelUp, mod))
		if sv.scrollX != 0 || sv.scrollY != 0 {
			t.Fatalf("mod %v wheel up: scrollX=%d scrollY=%d, want 0 and 0", mod, sv.scrollX, sv.scrollY)
		}
	}
}

func TestScrollViewHorizontalWheelLeft(t *testing.T) {
	child := newScrollTestChild(60, 5)
	sv := NewScrollViewWidget(child)
	sv.scrollX = 10
	renderWidget(sv, 0, 0, 20, 10)

	ev := tcell.NewEventMouse(5, 5, tcell.WheelLeft, tcell.ModNone)
	result := sv.HandleEvent(ev)
	if result != EventConsumed {
		t.Error("WheelLeft should be consumed")
	}
	if sv.scrollX != 7 {
		t.Errorf("expected scrollX=7 after WheelLeft, got %d", sv.scrollX)
	}
}

func TestScrollViewHorizontalWheelLeftClampsAtZero(t *testing.T) {
	child := newScrollTestChild(60, 5)
	sv := NewScrollViewWidget(child)
	sv.scrollX = 1
	renderWidget(sv, 0, 0, 20, 10)

	ev := tcell.NewEventMouse(5, 5, tcell.WheelLeft, tcell.ModNone)
	sv.HandleEvent(ev)
	if sv.scrollX != 0 {
		t.Errorf("expected scrollX=0 after WheelLeft clamp, got %d", sv.scrollX)
	}
}

func TestScrollViewHorizontalWheelRightClampsAtMax(t *testing.T) {
	child := newScrollTestChild(60, 5)
	sv := NewScrollViewWidget(child)
	sv.scrollX = 38
	renderWidget(sv, 0, 0, 20, 10)

	ev := tcell.NewEventMouse(5, 5, tcell.WheelRight, tcell.ModNone)
	sv.HandleEvent(ev)
	if sv.scrollX > 40 {
		t.Errorf("scrollX should be clamped, got %d", sv.scrollX)
	}
}

func TestScrollViewHorizontalBarClick(t *testing.T) {
	child := newScrollTestChild(60, 15)
	sv := NewScrollViewWidget(child)
	renderWidget(sv, 0, 0, 20, 10)

	// hbar is at bottom row (y=9), click in the middle
	ev := tcell.NewEventMouse(10, 9, tcell.Button1, tcell.ModNone)
	result := sv.HandleEvent(ev)
	if result != EventCaptured {
		t.Error("click on horizontal scrollbar should capture")
	}
	if sv.scrollX == 0 {
		t.Error("clicking in middle of hbar should scroll horizontally")
	}
}

func TestReleaseHorizontalBarCreatedByVerticalBarCanBeClicked(t *testing.T) {
	child := newScrollTestChild(20, 15)
	sv := NewScrollViewWidget(child)
	renderWidget(sv, 0, 0, 20, 10)

	result := sv.HandleEvent(tcell.NewEventMouse(18, 9, tcell.Button1, tcell.ModNone))
	if result != EventCaptured || sv.scrollX == 0 {
		t.Fatalf("rendered horizontal bar was not interactive: result=%v scrollX=%d", result, sv.scrollX)
	}
}

func TestScrollViewHorizontalBarRendersHalfBlock(t *testing.T) {
	child := newScrollTestChild(60, 5)
	sv := NewScrollViewWidget(child)
	s := renderWidget(sv, 0, 0, 20, 10)

	// No hbar needed since content height (5) fits in viewport (10)
	// but content width (60) > viewport width (20), so hbar at y=9
	foundHBar := false
	for x := range 20 {
		if s.cells[9][x].Ch == '▄' {
			foundHBar = true
			break
		}
	}
	if !foundHBar {
		t.Error("expected horizontal scrollbar with '▄' character")
	}
}

func TestScrollViewSimultaneousBarsRespectBoxAndScreenGeometry(t *testing.T) {
	child := newScrollTestChild(8, 5)
	sv := NewScrollViewWidget(child)
	sv.SetBoxModel(BoxModel{
		MarginTop: 1, MarginBottom: 1, MarginLeft: 1, MarginRight: 1,
		BorderTop: true, BorderBottom: true, BorderLeft: true, BorderRight: true,
		PaddingTop: 1, PaddingBottom: 1, PaddingLeft: 1, PaddingRight: 1,
		Borders: term.RoundedBorderSet(),
	})
	surface := renderWidget(sv, 7, 4, 14, 10)

	if sv.viewport != (Rect{X: 10, Y: 7, W: 7, H: 3}) {
		t.Fatalf("viewport = %+v, want x=10 y=7 w=7 h=3", sv.viewport)
	}
	for y := 3; y < 6; y++ {
		if surface.cells[y][10].Ch != '█' {
			t.Fatalf("vertical bar missing at local (10,%d)", y)
		}
	}
	for x := 3; x < 10; x++ {
		if surface.cells[6][x].Ch != '▄' {
			t.Fatalf("horizontal bar missing at local (%d,6)", x)
		}
	}
	if surface.cells[6][10].Ch != ' ' {
		t.Fatalf("bottom-right corner = %q, want blank", surface.cells[6][10].Ch)
	}

	if got := sv.HandleEvent(tcell.NewEventMouse(16, 10, tcell.Button1, 0)); got != EventCaptured || sv.scrollX != 1 {
		t.Fatalf("induced horizontal endpoint press: result=%v scrollX=%d", got, sv.scrollX)
	}
	if got := sv.HandleEvent(tcell.NewEventMouse(40, 40, tcell.ButtonNone, 0)); got != EventConsumed {
		t.Fatalf("boxed off-widget release result = %v, want consumed", got)
	}
	if got := sv.HandleEvent(tcell.NewEventMouse(9, 6, tcell.Button1, 0)); got != EventIgnored {
		t.Fatalf("coordinate outside stored inner geometry = %v, want ignored", got)
	}
}

func TestScrollViewOneCellTracksAndZeroViewport(t *testing.T) {
	sv := NewScrollViewWidget(newScrollTestChild(3, 3))
	surface := renderWidget(sv, 0, 0, 2, 2)
	if sv.viewport.W != 1 || sv.viewport.H != 1 {
		t.Fatalf("one-cell viewport = %+v, want 1x1", sv.viewport)
	}
	if surface.cells[0][1].Ch != '█' || surface.cells[1][0].Ch != '▄' || surface.cells[1][1].Ch != ' ' {
		t.Fatalf("one-cell bar geometry = %q %q corner=%q", surface.cells[0][1].Ch, surface.cells[1][0].Ch, surface.cells[1][1].Ch)
	}

	zero := NewScrollViewWidget(newScrollTestChild(3, 3))
	zeroSurface := renderWidget(zero, 0, 0, 1, 1)
	if zero.viewport.W != 0 || zero.viewport.H != 0 || zeroSurface.cells[0][0].Ch != ' ' {
		t.Fatalf("zero viewport geometry = %+v cell=%q", zero.viewport, zeroSurface.cells[0][0].Ch)
	}
}

func TestScrollViewDragGrowthAndShrinkToFit(t *testing.T) {
	child := newScrollTestChild(10, 30)
	sv := NewScrollViewWidget(child)
	renderWidget(sv, 0, 0, 20, 10)
	invalidations := 0
	sv.SetPointerCaptureInvalidated(func() { invalidations++ })

	if got := sv.HandleEvent(tcell.NewEventMouse(19, 0, tcell.Button1, 0)); got != EventCaptured {
		t.Fatalf("initial press result = %v, want captured", got)
	}
	child.contentH = 60
	renderWidget(sv, 0, 0, 20, 10)
	if !sv.OwnsPointerCapture() || invalidations != 0 {
		t.Fatalf("growth changed capture: owns=%v invalidations=%d", sv.OwnsPointerCapture(), invalidations)
	}

	child.contentH = 5
	renderWidget(sv, 0, 0, 20, 10)
	if sv.OwnsPointerCapture() || invalidations != 1 {
		t.Fatalf("shrink-to-fit failed to invalidate: owns=%v invalidations=%d", sv.OwnsPointerCapture(), invalidations)
	}
	if got := sv.HandleEvent(tcell.NewEventMouse(19, 0, tcell.Button1, 0)); got != EventIgnored {
		t.Fatalf("stale hidden geometry result = %v, want ignored", got)
	}
}

func TestScrollViewHorizontalDragReachesExactEnd(t *testing.T) {
	sv := NewScrollViewWidget(newScrollTestChild(60, 15))
	renderWidget(sv, 0, 0, 20, 10)
	if got := sv.HandleEvent(tcell.NewEventMouse(0, 9, tcell.Button1, 0)); got != EventCaptured {
		t.Fatalf("thumb press result = %v, want captured", got)
	}
	if got := sv.HandleEvent(tcell.NewEventMouse(200, 9, tcell.Button1, 0)); got != EventCaptured {
		t.Fatalf("off-track drag result = %v, want captured", got)
	}
	if sv.scrollX != 41 {
		t.Fatalf("horizontal end offset = %d, want 41", sv.scrollX)
	}
	if got := sv.HandleEvent(tcell.NewEventMouse(200, 9, tcell.ButtonNone, 0)); got != EventConsumed {
		t.Fatalf("horizontal release result = %v, want consumed", got)
	}
}

func TestScrollViewFollowKeepsTheEndInView(t *testing.T) {
	child := newScrollTestChild(15, 30)
	sv := NewScrollViewWidget(child)
	sv.Follow = true
	renderWidget(sv, 0, 0, 20, 10)
	if sv.scrollY != 20 {
		t.Fatalf("scrollY = %d, want 20 (the end)", sv.scrollY)
	}
	child.contentH = 40
	renderWidget(sv, 0, 0, 20, 10)
	if sv.scrollY != 30 {
		t.Fatalf("scrollY = %d after growth, want 30", sv.scrollY)
	}

	sv.HandleEvent(tcell.NewEventMouse(5, 5, tcell.WheelUp, tcell.ModNone))
	child.contentH = 50
	renderWidget(sv, 0, 0, 20, 10)
	if sv.scrollY != 27 {
		t.Fatalf("scrollY = %d, want 27: scrolling up stops following", sv.scrollY)
	}

	for range 10 {
		sv.HandleEvent(tcell.NewEventMouse(5, 5, tcell.WheelDown, tcell.ModNone))
	}
	child.contentH = 60
	renderWidget(sv, 0, 0, 20, 10)
	if sv.scrollY != 50 {
		t.Fatalf("scrollY = %d, want 50: back at the end it follows again", sv.scrollY)
	}
}

func TestScrollViewFitsStackToItsWidth(t *testing.T) {
	stack := NewVStackWidget(NewLabelWidget(LabelConfig{Text: "row"}))
	sv := NewScrollViewWidget(stack)
	renderWidget(sv, 0, 0, 120, 10)
	if got := stack.GetRect().W; got != 120 {
		t.Errorf("stack width = %d, want the scroll view's 120", got)
	}

	tall := NewVStackWidget()
	for range 20 {
		tall.Children = append(tall.Children, NewLabelWidget(LabelConfig{Text: "row"}))
	}
	sv = NewScrollViewWidget(tall)
	renderWidget(sv, 0, 0, 120, 10)
	if got := tall.GetRect().W; got != 119 {
		t.Errorf("overflowing stack width = %d, want 119 beside the scrollbar", got)
	}
}

func TestScrollViewRewrapsParagraphWhenItNarrows(t *testing.T) {
	para := NewParagraphWidget(strings.Repeat("word ", 30))
	sv := NewScrollViewWidget(NewVStackWidget(para))
	renderWidget(sv, 0, 0, 120, 5)
	s := renderWidget(sv, 0, 0, 20, 5)
	if got := para.GetRect().H; got <= 1 {
		t.Fatalf("paragraph height = %d after narrowing, want it rewrapped", got)
	}
	if got := s.cells[0][19].Ch; got == ' ' {
		t.Fatal("no scrollbar once the rewrapped paragraph overflows")
	}
}

func TestScrollViewFocusedDoesNotForwardKeysToUnfocusedTable(t *testing.T) {
	var selections []int
	tbl := NewTableWidget(TableConfig{
		Columns:  []TableColumn{{Label: "Name", Width: 10}},
		Rows:     [][]string{{"a"}, {"b"}, {"c"}},
		OnSelect: func(i int) { selections = append(selections, i) },
	})
	sv := NewScrollViewWidget(NewVStackWidget(tbl))
	sv.KeyScroll = true
	renderWidget(sv, 0, 0, 40, 10)

	sv.SetFocused(true)
	sv.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	if tbl.selected != 0 || len(selections) != 0 {
		t.Fatalf("focused scroll view moved unfocused table: selected=%d selections=%v", tbl.selected, selections)
	}

	sv.SetFocused(false)
	tbl.SetFocused(true)
	sv.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	if tbl.selected != 1 {
		t.Fatalf("focused table did not navigate through scroll view: selected=%d", tbl.selected)
	}
}
