package ui

import (
	"math"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

type mergeDivider struct {
	fraction                float64
	horizontal              bool
	line                    Rect
	origin, span, low, high int
	dragging                bool
}

func (d *mergeDivider) cut(origin, span, low, high int) int {
	d.origin, d.span, d.low, d.high = origin, span, low, high
	return max(low, min(high, int(math.Round(d.fraction*float64(span)))))
}

func (d *mergeDivider) move(x, y int) {
	pos := x
	if d.horizontal {
		pos = y
	}
	if d.span > 0 {
		d.fraction = float64(max(d.low, min(d.high, pos-d.origin))) / float64(d.span)
	}
}

func (d *mergeDivider) draw(s Surface, line Rect, glyph rune) {
	x, y := s.Origin()
	d.line = Rect{X: x + line.X, Y: y + line.Y, W: line.W, H: line.H}
	if line.W == 0 || line.H == 0 {
		return
	}
	for row := line.Y; row < line.Y+line.H; row++ {
		for col := line.X; col < line.X+line.W; col++ {
			s.SetCell(col, row, term.Cell{Ch: glyph, Style: term.StyleBorder})
		}
	}
	registerDivider(s, d)
}
func (d *mergeDivider) OverDivider(x, y int) bool               { return d.line.Contains(x, y) }
func (d *mergeDivider) Dragging() bool                          { return d.dragging }
func (d *mergeDivider) dividerLine() Rect                       { return d.line }
func (d *mergeDivider) dividerJunction() (int, int, rune, bool) { return 0, 0, 0, false }
func (d *mergeDivider) pointerShape() string {
	if d.horizontal {
		return term.PointerNSResize
	}
	return term.PointerEWResize
}

type mergeSplits struct {
	sources, rows, left, right mergeDivider
	drag                       *mergeDivider
	pressed                    bool
}

func newMergeSplits() mergeSplits {
	return mergeSplits{
		sources: mergeDivider{fraction: 0.5}, rows: mergeDivider{fraction: 0.5, horizontal: true},
		left: mergeDivider{fraction: 1.0 / 3}, right: mergeDivider{fraction: 2.0 / 3},
	}
}

func (m *MergeEditorWidget) layoutPanes(s Surface) [3]Rect {
	w, h := s.Size()
	x, y := s.Origin()
	b := term.SingleBorderSet()
	if m.borders != nil {
		b = *m.borders
	}
	sp := &m.splits
	if m.View == config.MergeThree {
		gap := 1
		if w < 5 {
			gap = 0
		}
		span := w - 2*gap
		minW := min(10, span/3)
		right := sp.right.cut(x+gap, span, 2*minW, span-minW)
		left := sp.left.cut(x, span, minW, right-minW)
		sp.right.low = left + minW
		sp.left.draw(s, Rect{X: left, W: gap, H: h}, b.Vertical)
		sp.right.draw(s, Rect{X: right + gap, W: gap, H: h}, b.Vertical)
		return [3]Rect{{W: left, H: h}, {X: right + 2*gap, W: span - right, H: h}, {X: left + gap, W: right - left, H: h}}
	}
	colGap, rowGap := 1, 1
	if w < 3 {
		colGap = 0
	}
	if h < 5 {
		rowGap = 0
	}
	cols, rows := w-colGap, h-rowGap
	minW, minH := min(10, cols/2), min(2, rows/2)
	left := sp.sources.cut(x, cols, minW, cols-minW)
	top := sp.rows.cut(y, rows, minH, rows-minH)
	sp.sources.draw(s, Rect{X: left, W: colGap, H: top}, b.Vertical)
	sp.rows.draw(s, Rect{Y: top, W: w, H: rowGap}, b.Horizontal)
	if colGap > 0 && rowGap > 0 {
		s.SetCell(left, top, term.Cell{Ch: b.BottomTee, Style: term.StyleBorder})
	}
	return [3]Rect{{W: left, H: top}, {X: left + colGap, W: cols - left, H: top}, {Y: top + rowGap, W: w, H: rows - top}}
}

func (m *MergeEditorWidget) dividerAt(x, y int) *mergeDivider {
	a, b := &m.splits.sources, &m.splits.rows
	if m.View == config.MergeThree {
		a, b = &m.splits.left, &m.splits.right
	}
	if a.OverDivider(x, y) {
		return a
	}
	if b.OverDivider(x, y) {
		return b
	}
	return nil
}

func (m *MergeEditorWidget) handleDividerMouse(me *tcell.EventMouse) EventResult {
	sp := &m.splits
	x, y := me.Position()
	held := me.Buttons()&tcell.Button1 != 0
	fresh := held && !sp.pressed
	sp.pressed = held
	if sp.drag != nil {
		if held {
			sp.drag.move(x, y)
			return EventCaptured
		}
		sp.drag.dragging = false
		sp.drag = nil
		return EventConsumed
	}
	if fresh && m.captured == nil {
		if d := m.dividerAt(x, y); d != nil {
			// Freeze the opposite cut at its rendered position, even if the
			// terminal was shrunk since the last manual resize.
			if d == &sp.left {
				sp.right.move(sp.right.line.X, y)
			}
			if d == &sp.right {
				sp.left.move(sp.left.line.X, y)
			}
			d.dragging = true
			sp.drag = d
			return EventCaptured
		}
	}
	return EventIgnored
}

func (m *MergeEditorWidget) CancelPointerCapture() bool {
	owned := m.captured != nil || m.splits.drag != nil
	if m.captured != nil {
		m.captured.CancelPointerCapture()
		m.captured = nil
	}
	if d := m.splits.drag; d != nil {
		d.dragging = false
		m.splits.drag = nil
	}
	m.splits.pressed = false
	return owned
}

func (m *MergeEditorWidget) PointerShapeAt(x, y int) string {
	if d := m.splits.drag; d != nil {
		return d.pointerShape()
	}
	if m.captured != nil {
		return m.captured.PointerShapeAt(x, y)
	}
	if d := m.dividerAt(x, y); d != nil {
		return d.pointerShape()
	}
	if b, _ := m.headerButtonAt(x, y); b != nil && !b.Disabled {
		return term.PointerHand
	}
	for k := range 3 {
		if p := m.pane(k); p.GetRect().Contains(x, y) {
			return p.PointerShapeAt(x, y)
		}
	}
	return ""
}
