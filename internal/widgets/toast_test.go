package widgets

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/term"
)

func TestToastLayoutAndClipping(t *testing.T) {
	toast := NewToastWidget(38, 2)
	toast.Title = "Build completed 界界界界界界界界界界界界界界界界界界界界"
	toast.Content = NewLabelWidget(LabelConfig{Text: "Twelve files compiled"})
	for _, size := range [][2]int{{80, 24}, {12, 6}, {3, 3}} {
		s := newTestSurface(size[0], size[1])
		toast.Render(s)
		r := toast.GetRect()
		if size[0] < 5 {
			if r != (Rect{}) {
				t.Fatalf("tiny screen retained bounds: %+v", r)
			}
			continue
		}
		if r.X+r.W != size[0]-1 || r.Y+r.H != size[1]-1 {
			t.Fatalf("toast must leave the status row and right margin free: %+v", r)
		}
		if s.cells[r.Y][r.X+r.W-1].Ch != toast.Borders.TopRight {
			t.Fatal("title overwrote the right border")
		}
		if s.cells[r.Y][r.X+r.W-1].Style != term.StyleBorder {
			t.Fatal("toast border bypassed theme styles")
		}
		if got := toast.Content.GetRect(); got != (Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}) {
			t.Fatalf("content bounds = %+v", got)
		}
	}
}
