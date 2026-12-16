package widgets

import "github.com/eugenioenko/ttt/internal/term"

type windowSurface struct {
	target           Surface
	scrollX, scrollY int
	visible          Rect
	offX, offY, w, h int
}

func newWindowSurface(target Surface, contentW, contentH, scrollX, scrollY, viewW, viewH int) *windowSurface {
	x0, y0 := max(scrollX, 0), max(scrollY, 0)
	x1, y1 := min(scrollX+viewW, contentW), min(scrollY+viewH, contentH)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			target.SetCell(x-scrollX, y-scrollY, term.Cell{Ch: ' '})
		}
	}
	return &windowSurface{
		target:  target,
		scrollX: scrollX,
		scrollY: scrollY,
		visible: Rect{X: x0, Y: y0, W: max(x1-x0, 0), H: max(y1-y0, 0)},
		w:       contentW,
		h:       contentH,
	}
}

func (s *windowSurface) Size() (int, int)   { return s.w, s.h }
func (s *windowSurface) Origin() (int, int) { return s.offX, s.offY }

func (s *windowSurface) ScrollbarStyle(hitTrack Rect) ScrollbarStyle {
	return ScrollbarStyleFor(s.target, hitTrack, false)
}

func (s *windowSurface) VisibleRect() Rect {
	x0, y0 := max(s.visible.X-s.offX, 0), max(s.visible.Y-s.offY, 0)
	x1 := min(s.visible.X+s.visible.W-s.offX, s.w)
	y1 := min(s.visible.Y+s.visible.H-s.offY, s.h)
	return Rect{X: x0, Y: y0, W: max(x1-x0, 0), H: max(y1-y0, 0)}
}

func (s *windowSurface) SetCell(x, y int, c term.Cell) {
	if x < 0 || x >= s.w || y < 0 || y >= s.h {
		return
	}
	rx, ry := s.offX+x, s.offY+y
	v := s.visible
	if rx < v.X || rx >= v.X+v.W || ry < v.Y || ry >= v.Y+v.H {
		return
	}
	s.target.SetCell(rx-s.scrollX, ry-s.scrollY, c)
}

func (s *windowSurface) DrawText(x, y int, text string, maxW int, style term.Style) int {
	return drawTextWidthAware(s, x, y, text, maxW, s.w, style)
}

func (s *windowSurface) DrawBorder(x, y, w, h int, b term.BorderSet, style term.Style) {
	if w < 2 || h < 2 {
		return
	}
	s.SetCell(x, y, term.Cell{Ch: b.TopLeft, Style: style})
	s.SetCell(x+w-1, y, term.Cell{Ch: b.TopRight, Style: style})
	s.SetCell(x, y+h-1, term.Cell{Ch: b.BottomLeft, Style: style})
	s.SetCell(x+w-1, y+h-1, term.Cell{Ch: b.BottomRight, Style: style})
	for i := x + 1; i < x+w-1; i++ {
		s.SetCell(i, y, term.Cell{Ch: b.Horizontal, Style: style})
		s.SetCell(i, y+h-1, term.Cell{Ch: b.Horizontal, Style: style})
	}
	for i := y + 1; i < y+h-1; i++ {
		s.SetCell(x, i, term.Cell{Ch: b.Vertical, Style: style})
		s.SetCell(x+w-1, i, term.Cell{Ch: b.Vertical, Style: style})
	}
}

func (s *windowSurface) ClearRect(x, y, w, h int, style term.Style) {
	v := s.VisibleRect()
	x, y, w, h, ok := ClampRectToBounds(x, y, w, h, v.X, v.Y, v.X+v.W, v.Y+v.H)
	if !ok {
		return
	}
	for dy := range h {
		for dx := range w {
			s.SetCell(x+dx, y+dy, term.Cell{Ch: ' ', Style: style})
		}
	}
}

func (s *windowSurface) Fill(c term.Cell) {
	v := s.VisibleRect()
	for y := v.Y; y < v.Y+v.H; y++ {
		for x := v.X; x < v.X+v.W; x++ {
			s.SetCell(x, y, c)
		}
	}
}

func (s *windowSurface) Sub(r Rect) Surface {
	sub := *s
	sub.offX, sub.offY = s.offX+r.X, s.offY+r.Y
	sub.w, sub.h = r.W, r.H
	return &sub
}
