package widgets

import (
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/gdamore/tcell/v3"
)

type cellPos struct{ x, y int }

func (a cellPos) before(b cellPos) bool {
	return a.y < b.y || (a.y == b.y && a.x < b.x)
}

// TextSelection selects the text a panel last drew, like a terminal does:
// a drag that leaves the cell it pressed on, in reading order.
type TextSelection struct {
	cells    [][]term.Cell
	pressed  bool
	blocked  bool
	dragging bool
	active   bool
	anchor   cellPos
	end      cellPos
}

func (s *TextSelection) Snapshot(surface Surface) {
	reader, ok := surface.(CellReader)
	if !ok {
		s.cells = nil
		return
	}
	w, h := surface.Size()
	if len(s.cells) != h || (h > 0 && len(s.cells[0]) != w) {
		s.cells = make([][]term.Cell, h)
		for y := range s.cells {
			s.cells[y] = make([]term.Cell, w)
		}
	}
	for y := range h {
		for x := range w {
			s.cells[y][x], _ = reader.CellAt(x, y)
		}
	}
}

func (s *TextSelection) bounds() (cellPos, cellPos) {
	if s.end.before(s.anchor) {
		return s.end, s.anchor
	}
	return s.anchor, s.end
}

func (s *TextSelection) each(fn func(y, x0, x1 int)) {
	if !s.active || len(s.cells) == 0 {
		return
	}
	start, end := s.bounds()
	w := len(s.cells[0])
	for y := max(start.y, 0); y <= end.y && y < len(s.cells); y++ {
		x0, x1 := 0, w-1
		if y == start.y {
			x0 = start.x
		}
		if y == end.y {
			x1 = end.x
		}
		fn(y, max(x0, 0), min(x1, w-1))
	}
}

func (s *TextSelection) Highlight(surface Surface, style term.Style) {
	s.each(func(y, x0, x1 int) {
		row := s.cells[y]
		for x := x0; x <= x1; x++ {
			c := row[x]
			c.BgStyle = style
			surface.SetCell(x, y, c)
			if textwidth.Rune(c.Ch) == 2 {
				x++
			}
		}
	})
}

func (s *TextSelection) Text() string {
	var lines []string
	s.each(func(y, x0, x1 int) {
		var b strings.Builder
		row := s.cells[y]
		for x := x0; x <= x1; x++ {
			ch := row[x].Ch
			if ch == 0 {
				ch = ' '
			}
			b.WriteRune(ch)
			if textwidth.Rune(ch) == 2 {
				x++
			}
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	})
	return strings.Join(lines, "\n")
}

func (s *TextSelection) SelectAll() {
	if len(s.cells) == 0 || len(s.cells[0]) == 0 {
		return
	}
	s.anchor = cellPos{}
	s.end = cellPos{x: len(s.cells[0]) - 1, y: len(s.cells) - 1}
	s.active = true
}

// Release forgets a press whose release went elsewhere, such as to a menu
// the press opened, so the next press is not taken for a drag.
func (s *TextSelection) Release() bool {
	was := s.pressed
	s.pressed, s.blocked, s.dragging = false, false, false
	return was
}

func (s *TextSelection) Clear() bool {
	was := s.active
	s.active = false
	return was
}

func (s *TextSelection) Active() bool  { return s.active }
func (s *TextSelection) Pressed() bool { return s.pressed }

// Block keeps the rest of the current press from selecting, for a press a
// widget captured.
func (s *TextSelection) Block() { s.blocked = true }

// Track reports whether the selection consumed a mouse event. A press is left
// to the widgets underneath; the drag that follows it is not, unless a widget
// selects text of its own there or captured the pointer.
func (s *TextSelection) Track(ev *tcell.EventMouse, r Rect, ownsDrag bool) (EventResult, bool) {
	mx, my := ev.Position()
	p := cellPos{x: min(max(mx-r.X, 0), max(r.W-1, 0)), y: min(max(my-r.Y, 0), max(r.H-1, 0))}
	btn := ev.Buttons()
	switch {
	case btn&tcell.Button1 != 0:
		if s.dragging {
			s.end = p
			return EventCaptured, true
		}
		if !s.pressed {
			s.pressed = true
			s.blocked = ownsDrag
			s.active = false
			s.anchor = p
			return EventIgnored, false
		}
		if !s.blocked && p != s.anchor {
			s.dragging, s.active = true, true
			s.end = p
			return EventCaptured, true
		}
	case btn == tcell.ButtonNone:
		was := s.dragging
		s.pressed, s.blocked, s.dragging = false, false, false
		if was {
			return EventConsumed, true
		}
	}
	return EventIgnored, false
}

// OwnsDragAt reports whether the widget under the pointer selects text itself:
// inputs and markdown keep their drags.
func OwnsDragAt(w Widget, x, y int) bool {
	if w == nil {
		return false
	}
	r := w.GetRect()
	if x < r.X || x >= r.X+r.W || y < r.Y || y >= r.Y+r.H {
		return false
	}
	switch w.(type) {
	case *MarkdownWidget, *InputWidget:
		return true
	}
	if c, ok := w.(ContainerWidget); ok {
		for _, child := range c.WidgetChildren() {
			if OwnsDragAt(child, x, y) {
				return true
			}
		}
	}
	return false
}
