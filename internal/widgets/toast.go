package widgets

import (
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

type ToastWidget struct {
	BaseWidget
	Title         string
	Content       Widget
	BoxWidth      int
	ContentHeight int
	Borders       term.BorderSet
	OnClose       func()
	Interactive   bool
	closeRect     Rect
}

func NewToastWidget(width, height int) *ToastWidget {
	return &ToastWidget{BoxWidth: width, ContentHeight: height, Borders: term.SingleBorderSet()}
}

func (t *ToastWidget) Width() int  { return t.BoxWidth }
func (t *ToastWidget) Height() int { return t.ContentHeight + 2 + t.closeHeaderHeight() }

func (t *ToastWidget) closeHeaderHeight() int {
	if t.OnClose != nil {
		return 1
	}
	return 0
}

func (t *ToastWidget) Layout(sw, sh int) {
	w, h := min(t.Width(), sw-2), min(t.Height(), sh-3)
	if t.Interactive {
		if content, ok := t.Content.(HeightForWidther); ok {
			h = min(content.HeightForWidth(max(1, w-2))+t.closeHeaderHeight()+2, sh-3)
		}
	}
	t.SetRect(Rect{})
	t.closeRect = Rect{}
	if w < 4 || h < 3 {
		return
	}
	x, y := sw-w-2, sh-h-2
	t.SetRect(Rect{X: x, Y: y, W: w, H: h})
	if t.OnClose != nil {
		t.closeRect = Rect{X: x + w - 3, Y: y + 1, W: 2, H: 1}
	}
}

func (t *ToastWidget) Render(surface Surface) {
	t.Layout(surface.Size())
	r := t.GetRect()
	if r.W == 0 || r.H == 0 {
		return
	}
	x, y, w, h := r.X, r.Y, r.W, r.H
	surface.ClearRect(x, y, w, h, term.StylePaletteItem)
	surface.DrawBorder(x, y, w, h, t.Borders, term.StyleBorder)
	titleEnd := x + w - 1
	if t.Title != "" {
		surface.DrawText(x+1, y, " "+t.Title+" ", titleEnd, term.StyleBorder)
	}
	if t.OnClose != nil {
		surface.DrawText(t.closeRect.X, t.closeRect.Y, icons.Active(icons.Close), x+w-1, term.StyleButton)
	}
	if t.Content != nil {
		r := Rect{X: x + 1, Y: y + 1 + t.closeHeaderHeight(), W: w - 2, H: max(0, h-2-t.closeHeaderHeight())}
		t.Content.SetRect(r)
		t.Content.Render(surface.Sub(r))
	}
}

func (t *ToastWidget) HandleEvent(ev tcell.Event) EventResult {
	e, ok := ev.(*tcell.EventMouse)
	if !ok {
		return EventIgnored
	}
	x, y := e.Position()
	if !t.GetRect().Contains(x, y) {
		return EventIgnored
	}
	if t.OnClose != nil && t.closeRect.Contains(x, y) {
		if e.Buttons()&tcell.Button1 != 0 {
			t.OnClose()
		}
	} else if t.Interactive && t.Content != nil && t.Content.GetRect().Contains(x, y) {
		t.Content.HandleEvent(ev)
	}
	return EventConsumed
}

func (t *ToastWidget) PointerShapeAt(x, y int) string {
	if t.OnClose != nil && t.closeRect.Contains(x, y) {
		return term.PointerHand
	}
	if t.Interactive && t.Content != nil && t.Content.GetRect().Contains(x, y) {
		if shape := PointerShapeAt(t.Content, x, y); shape != "" {
			return shape
		}
	}
	return term.PointerDefault
}
