package widgets

import (
	"math"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

// HorizontalWheelMod reports whether a vertical wheel event should scroll
// sideways. Alt is accepted alongside Shift because many terminals reserve
// Shift+wheel for their own scrollback and never forward it.
func HorizontalWheelMod(mod tcell.ModMask) bool {
	return mod&(tcell.ModShift|tcell.ModAlt) != 0
}

type scrollRange struct {
	trackLength   int
	contentLength int
	offset        int
}

func newScrollRange(trackLength, contentLength, offset int) scrollRange {
	if trackLength < 0 {
		trackLength = 0
	}
	if contentLength < 0 {
		contentLength = 0
	}
	r := scrollRange{trackLength: trackLength, contentLength: contentLength}
	r.offset = r.clampOffset(offset)
	return r
}

func (r scrollRange) visible() bool {
	return r.trackLength > 0 && r.contentLength > r.trackLength
}

func (r scrollRange) maxOffset() int {
	if r.trackLength <= 0 || r.contentLength <= r.trackLength {
		return 0
	}
	return r.contentLength - r.trackLength
}

func (r scrollRange) clampOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	if maxOffset := r.maxOffset(); offset > maxOffset {
		return maxOffset
	}
	return offset
}

func (r scrollRange) thumb() (start, length int) {
	if !r.visible() {
		return 0, r.trackLength
	}
	length = r.trackLength * r.trackLength / r.contentLength
	if length < 1 {
		length = 1
	}
	maxStart := r.trackLength - length
	if r.offset >= r.maxOffset() {
		return maxStart, length
	}
	return r.offset * maxStart / r.maxOffset(), length
}

func (r scrollRange) offsetForThumb(start int) int {
	_, length := r.thumb()
	maxStart := r.trackLength - length
	if start <= 0 {
		return 0
	}
	if maxStart <= 0 {
		return r.maxOffset()
	}
	if start >= maxStart {
		return r.maxOffset()
	}
	return start * r.maxOffset() / maxStart
}

func (r scrollRange) offsetForPointer(position, grabOffset int) int {
	return r.offsetForThumb(position - grabOffset)
}

// ScrollMark highlights Count items starting at Item on the track. Its style
// must set the same color as foreground and background: a marked cell is a
// block glyph whose two colors can each come from either side.
type ScrollMark struct {
	Item  int
	Count int
	Style term.Style
	Rank  int // wins over lower ranks sharing a slot
}

// scrollDrag is the pointer state shared by both scrollbar orientations.
type scrollDrag struct {
	dragging   bool
	grabOffset int
	onMark     bool
}

func (d *scrollDrag) cancel() bool {
	if !d.dragging {
		return false
	}
	d.dragging, d.grabOffset, d.onMark = false, 0, false
	return true
}

// handle applies a pointer event. position is relative to the track start and
// inside reports whether the pointer is over the track. pressOnMark may jump
// the offset for a press on a marked cell and reports whether it handled it.
func (d *scrollDrag) handle(r scrollRange, position int, inside bool, buttons tcell.ButtonMask, pressOnMark func(position int) (int, bool)) (int, EventResult) {
	if d.dragging {
		if buttons == tcell.ButtonNone {
			d.dragging, d.onMark = false, false
			return r.offset, EventConsumed
		}
		if buttons&tcell.Button1 == 0 {
			return r.offset, EventCaptured
		}
		if d.onMark {
			return r.offset, EventCaptured
		}
		return r.offsetForPointer(position, d.grabOffset), EventCaptured
	}

	if !r.visible() || buttons&tcell.Button1 == 0 || !inside {
		return r.offset, EventIgnored
	}

	start, length := r.thumb()
	d.dragging = true
	if position >= start && position < start+length {
		d.grabOffset = position - start
		return r.offset, EventCaptured
	}

	d.grabOffset = length / 2
	if pressOnMark != nil {
		if offset, ok := pressOnMark(position); ok {
			d.onMark = true
			return offset, EventCaptured
		}
	}
	return r.offsetForPointer(position, d.grabOffset), EventCaptured
}

// Scrollbar is the vertical scrollbar. Layout sets the fields and calls Render;
// HandleEvent returns the offset the caller should apply.
type Scrollbar struct {
	X          int // absolute screen X for hit testing
	Y          int // absolute screen Y for hit testing
	Height     int
	TotalItems int
	TopItem    int
	Marks      []ScrollMark
	// Symbols for Legacy Computing glyphs are missing from many fonts.
	LegacyGlyphs bool

	drag scrollDrag
}

func (s *Scrollbar) rangeModel() scrollRange {
	return newScrollRange(s.Height, s.TotalItems, s.TopItem)
}

func (s *Scrollbar) Visible() bool { return s.rangeModel().visible() }

func (s *Scrollbar) ThumbPos() (top, height int) { return s.rangeModel().thumb() }

// Render draws the track at (rx, ry) in surface coordinates. It reports whether
// it canceled a drag because the bar no longer has anything to scroll.
func (s *Scrollbar) Render(surface Surface, rx, ry int) bool {
	r := s.rangeModel()
	if !r.visible() {
		return s.drag.cancel()
	}
	thumbTop, thumbH := r.thumb()
	owners := s.slotOwners()
	slots := s.ownerStyles(owners)
	glyphs := blockGlyphs
	if s.LegacyGlyphs {
		glyphs = legacyGlyphs
	}
	for y := 0; y < r.trackLength; y++ {
		onThumb := y >= thumbTop && y < thumbTop+thumbH
		track := term.StyleScrollbar
		if onThumb {
			track = term.StyleScrollbarThumb
		}
		cell := term.Cell{Ch: '█', Style: track}
		if owners != nil {
			if !onThumb {
				cell = markCell(track, slots[y*cellSlots:(y+1)*cellSlots], glyphs)
			} else if top := s.topMark(owners[y*cellSlots : (y+1)*cellSlots]); top >= 0 {
				// Marks never cover the thumb: it keeps the left half of the cell.
				cell = term.Cell{Ch: '▐', Style: s.Marks[top].Style, BgStyle: term.StyleScrollbarThumbFill}
			}
		}
		surface.SetCell(rx, ry+y, cell)
	}
	return false
}

func (s *Scrollbar) HandleEvent(ev tcell.Event) (int, EventResult) {
	mev, ok := ev.(*tcell.EventMouse)
	if !ok {
		return s.TopItem, EventIgnored
	}
	mx, my := mev.Position()
	r := s.rangeModel()
	var pressedMark func(int) (int, bool)
	if len(s.Marks) > 0 {
		pressedMark = func(position int) (int, bool) {
			item, ok := s.markTarget(position)
			if !ok {
				return 0, false
			}
			return min(max(item-markClickContext, 0), r.maxOffset()), true
		}
	}
	offset, result := s.drag.handle(r, my-s.Y, mx == s.X && my >= s.Y && my < s.Y+s.Height, mev.Buttons(), pressedMark)
	if result != EventIgnored {
		s.TopItem = offset
	}
	return offset, result
}

func (s *Scrollbar) HitTest(mx, my int) bool {
	return s.Visible() && mx == s.X && my >= s.Y && my < s.Y+s.Height
}

func (s *Scrollbar) IsDragging() bool { return s.drag.dragging }

func (s *Scrollbar) CancelDrag() bool { return s.drag.cancel() }

// Hide removes the bar and reports whether it ended an active drag.
func (s *Scrollbar) Hide() bool {
	s.Height = 0
	return s.drag.cancel()
}

// cellSlots is how many marks fit in one track cell, one per eighth.
const cellSlots = 8

const markClickContext = 3

// markSlots returns the mark style for every slot of the track, zero where
// there is none. Every mark keeps at least one slot however many items share
// it, so a single changed line in a huge file stays visible.
func (s *Scrollbar) markSlots() []term.Style {
	return s.ownerStyles(s.slotOwners())
}

func (s *Scrollbar) ownerStyles(owners []int) []term.Style {
	if owners == nil {
		return nil
	}
	slots := make([]term.Style, len(owners))
	for slot, owner := range owners {
		if owner >= 0 {
			slots[slot] = s.Marks[owner].Style
		}
	}
	return slots
}

// topMark returns the highest ranked of owners, -1 when there is none.
func (s *Scrollbar) topMark(owners []int) int {
	best := -1
	for _, owner := range owners {
		if owner >= 0 && (best < 0 || s.Marks[owner].Rank > s.Marks[best].Rank) {
			best = owner
		}
	}
	return best
}

// slotOwners returns the index in Marks of the mark drawn in every slot of
// the track, -1 where there is none.
func (s *Scrollbar) slotOwners() []int {
	if len(s.Marks) == 0 || s.TotalItems <= 0 || s.Height <= 0 {
		return nil
	}
	total := cellSlots * s.Height
	owners := make([]int, total)
	for slot := range owners {
		owners[slot] = -1
	}
	slotOf := func(item int) int {
		return max(0, min(item*total/s.TotalItems, total-1))
	}
	for i, mark := range s.Marks {
		first := slotOf(mark.Item)
		last := slotOf(mark.Item + max(mark.Count, 1) - 1)
		for slot := first; slot <= last; slot++ {
			if owners[slot] < 0 || mark.Rank > s.Marks[owners[slot]].Rank {
				owners[slot] = i
			}
		}
	}
	return owners
}

// markTarget returns the item of the highest ranked mark drawn in track cell y.
func (s *Scrollbar) markTarget(y int) (int, bool) {
	owners := s.slotOwners()
	if owners == nil || y < 0 || y >= s.Height {
		return 0, false
	}
	best := s.topMark(owners[y*cellSlots : (y+1)*cellSlots])
	if best < 0 {
		return 0, false
	}
	return s.Marks[best].Item, true
}

// scrollGlyph paints eighths top through bottom (0 is the top of the cell) in
// its foreground and the rest in its background.
type scrollGlyph struct {
	ch          rune
	top, bottom int
}

func (glyph scrollGlyph) draw(fg, bg term.Style) [cellSlots]term.Style {
	var drawn [cellSlots]term.Style
	for slot := range drawn {
		drawn[slot] = bg
		if slot >= glyph.top && slot <= glyph.bottom {
			drawn[slot] = fg
		}
	}
	return drawn
}

var blockGlyphs = []scrollGlyph{
	{'█', 0, 7},
	{'▀', 0, 3}, {'▄', 4, 7},
	{'▔', 0, 0}, {'▁', 7, 7}, {'▂', 6, 7}, {'▃', 5, 7},
	{'▅', 3, 7}, {'▆', 2, 7}, {'▇', 1, 7},
}

// Symbols for Legacy Computing: thin bars at every eighth and the upper blocks
// that Block Elements lacks.
var legacyGlyphs = append(slices.Clone(blockGlyphs),
	scrollGlyph{'\U0001FB76', 1, 1}, scrollGlyph{'\U0001FB77', 2, 2},
	scrollGlyph{'\U0001FB78', 3, 3}, scrollGlyph{'\U0001FB79', 4, 4},
	scrollGlyph{'\U0001FB7A', 5, 5}, scrollGlyph{'\U0001FB7B', 6, 6},
	scrollGlyph{'\U0001FB82', 0, 1}, scrollGlyph{'\U0001FB83', 0, 2},
	scrollGlyph{'\U0001FB84', 0, 4}, scrollGlyph{'\U0001FB85', 0, 5},
	scrollGlyph{'\U0001FB86', 0, 6},
)

// markCell draws one track cell holding up to cellSlots marks (zero means no
// mark). A cell shows only two colors, so it tries every glyph with every
// color pair and keeps the one that looks closest to the marks.
func markCell(track term.Style, marks []term.Style, glyphs []scrollGlyph) term.Cell {
	var want [cellSlots]term.Style
	colors := []term.Style{track}
	for slot, style := range marks {
		if style == term.StyleDefault {
			style = track
		}
		want[slot] = style
		if !slices.Contains(colors, style) {
			colors = append(colors, style)
		}
	}
	if len(colors) == 1 {
		return term.Cell{Ch: '█', Style: track}
	}

	var best term.Cell
	bestCost := math.MaxInt
	for _, glyph := range glyphs {
		for _, fg := range colors {
			for _, bg := range colors {
				if cost := drawCost(want, glyph.draw(fg, bg), track); cost < bestCost {
					best = term.Cell{Ch: glyph.ch, Style: fg, BgStyle: trackFill(bg)}
					bestCost = cost
				}
			}
		}
	}
	return best
}

// Hiding a mark costs more than painting over some track, and a mark whose
// color is missing from the cell entirely is never worth it.
const (
	costTrackAsMark = 1
	costMarkAsOther = 1
	costMarkAsTrack = 3
	costMarkHidden  = 100
)

func drawCost(want, drawn [cellSlots]term.Style, track term.Style) int {
	cost := 0
	for slot := range want {
		switch {
		case drawn[slot] == want[slot]:
		case want[slot] == track:
			cost += costTrackAsMark
		case drawn[slot] == track:
			cost += costMarkAsTrack
		default:
			cost += costMarkAsOther
		}
		if want[slot] != track && !slices.Contains(drawn[:], want[slot]) {
			cost += costMarkHidden
		}
	}
	return cost
}

// Track styles only set a foreground, so they cannot serve as BgStyle.
func trackFill(style term.Style) term.Style {
	switch style {
	case term.StyleScrollbar:
		return term.StyleScrollbarFill
	case term.StyleScrollbarThumb:
		return term.StyleScrollbarThumbFill
	}
	return style
}

// HScrollbar is the horizontal scrollbar, sharing scrollDrag and scrollRange
// with Scrollbar.
type HScrollbar struct {
	X         int
	Y         int
	Width     int
	TotalCols int
	LeftCol   int

	drag scrollDrag
}

func (s *HScrollbar) rangeModel() scrollRange {
	return newScrollRange(s.Width, s.TotalCols, s.LeftCol)
}

func (s *HScrollbar) Visible() bool { return s.rangeModel().visible() }

func (s *HScrollbar) ThumbPos() (left, width int) { return s.rangeModel().thumb() }

func (s *HScrollbar) Render(surface Surface, rx, ry int) bool {
	r := s.rangeModel()
	if !r.visible() {
		return s.drag.cancel()
	}
	thumbLeft, thumbW := r.thumb()
	for x := 0; x < r.trackLength; x++ {
		style := term.StyleScrollbar
		if x >= thumbLeft && x < thumbLeft+thumbW {
			style = term.StyleScrollbarThumb
		}
		surface.SetCell(rx+x, ry, term.Cell{Ch: '▄', Style: style})
	}
	return false
}

func (s *HScrollbar) HandleEvent(ev tcell.Event) (int, EventResult) {
	mev, ok := ev.(*tcell.EventMouse)
	if !ok {
		return s.LeftCol, EventIgnored
	}
	mx, my := mev.Position()
	r := s.rangeModel()
	offset, result := s.drag.handle(r, mx-s.X, my == s.Y && mx >= s.X && mx < s.X+s.Width, mev.Buttons(), nil)
	if result != EventIgnored {
		s.LeftCol = offset
	}
	return offset, result
}

func (s *HScrollbar) HitTest(mx, my int) bool {
	return s.Visible() && my == s.Y && mx >= s.X && mx < s.X+s.Width
}

func (s *HScrollbar) IsDragging() bool { return s.drag.dragging }

func (s *HScrollbar) CancelDrag() bool { return s.drag.cancel() }

func (s *HScrollbar) Hide() bool {
	s.Width = 0
	return s.drag.cancel()
}
