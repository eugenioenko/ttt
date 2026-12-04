package widgets

import "github.com/eugenioenko/ttt/internal/term"

type ToastWidget struct {
	BaseWidget
	Title         string
	Content       Widget
	BoxWidth      int
	ContentHeight int
	Borders       term.BorderSet
}

func NewToastWidget(width, height int) *ToastWidget {
	return &ToastWidget{BoxWidth: width, ContentHeight: height, Borders: term.SingleBorderSet()}
}

func (t *ToastWidget) Width() int  { return t.BoxWidth }
func (t *ToastWidget) Height() int { return t.ContentHeight + 2 }

func (t *ToastWidget) Render(surface Surface) {
	sw, sh := surface.Size()
	w, h := min(t.Width(), sw-1), min(t.Height(), sh-2)
	t.SetRect(Rect{})
	if w < 4 || h < 3 {
		return
	}
	x, y := sw-w-1, sh-h-1
	t.SetRect(Rect{X: x, Y: y, W: w, H: h})
	surface.ClearRect(x, y, w, h, term.StylePaletteItem)
	surface.DrawBorder(x, y, w, h, t.Borders, term.StyleBorder)
	if t.Title != "" {
		surface.DrawText(x+1, y, " "+t.Title+" ", x+w-1, term.StyleBorder)
	}
	if t.Content != nil {
		r := Rect{X: x + 1, Y: y + 1, W: w - 2, H: h - 2}
		t.Content.SetRect(r)
		t.Content.Render(surface.Sub(r))
	}
}
