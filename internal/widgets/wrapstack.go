package widgets

import "github.com/gdamore/tcell/v3"

type WrapStackWidget struct {
	BaseWidget
	Children []Widget
	Gap      int
}

func (s *WrapStackWidget) WidgetChildren() []Widget { return s.Children }
func (s *WrapStackWidget) Width() int               { return 0 }
func (s *WrapStackWidget) Height() int              { return 0 }
func (s *WrapStackWidget) HeightForWidth(w int) int {
	return s.layout(w-s.BoxOverheadW(), nil) + s.BoxOverheadH()
}
func (s *WrapStackWidget) ScrollSize() (int, int) { w := s.GetRect().W; return w, s.HeightForWidth(w) }

func (s *WrapStackWidget) layout(width int, place func(Widget, Rect)) int {
	if width <= 0 {
		return 0
	}
	x, y, rowHeight := 0, 0, 0
	for _, child := range s.Children {
		w := child.Width()
		if w <= 0 || w > width {
			w = width
		}
		if x > 0 && x+w > width {
			x = 0
			y += rowHeight
			rowHeight = 0
		}
		h := child.Height()
		if fit, ok := child.(HeightForWidther); ok {
			h = fit.HeightForWidth(w)
		}
		if h <= 0 {
			continue
		}
		if place != nil {
			place(child, Rect{X: x, Y: y, W: w, H: h})
		}
		rowHeight = max(rowHeight, h)
		x += w + max(0, s.Gap)
	}
	return y + rowHeight
}

func (s *WrapStackWidget) Render(surface Surface) {
	inner := s.RenderBox(surface)
	w, _ := inner.Size()
	ox, oy := s.contentOrigin()
	s.layout(w, func(child Widget, r Rect) {
		sub := inner.Sub(r)
		r.X += ox
		r.Y += oy
		child.SetRect(r)
		child.Render(sub)
	})
}
func (s *WrapStackWidget) HandleEvent(ev tcell.Event) EventResult {
	for _, child := range s.Children {
		if res := child.HandleEvent(ev); res != EventIgnored {
			return res
		}
	}
	return EventIgnored
}
