package widgets

import (
	"github.com/gdamore/tcell/v3"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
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
		if r.X+r.W != size[0]-2 || r.Y+r.H != size[1]-2 {
			t.Fatalf("toast must leave a gap above the status row and right edge: %+v", r)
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

func TestToastActionsAreOptInAndCloseStaysInsideBorder(t *testing.T) {
	calls := 0
	toast := NewToastWidget(38, 1)
	toast.Title = "A very long title 界界界界界界界界"
	toast.Content = NewButtonWidget(ButtonConfig{Label: "Action", OnClick: func() { calls++ }})
	for _, width := range []int{80, 12} {
		s := newTestSurface(width, 24)
		toast.OnClose = func() { calls++ }
		toast.Render(s)
		r := toast.GetRect()
		if s.cells[r.Y][r.X+r.W-1].Ch != toast.Borders.TopRight || toast.closeRect.Y != r.Y+1 || toast.Content.GetRect().Y <= toast.closeRect.Y {
			t.Fatal("close button or title crossed the border")
		}
	}
	r := toast.Content.GetRect()
	event := tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0)
	toast.HandleEvent(event)
	if calls != 0 {
		t.Fatal("display-only toast dispatched a click")
	}
	toast.Interactive = true
	toast.HandleEvent(event)
	if calls != 1 {
		t.Fatal("interactive toast did not dispatch its action")
	}
	toast.HandleEvent(tcell.NewEventMouse(toast.closeRect.X, toast.closeRect.Y, tcell.Button1, 0))
	if calls != 2 {
		t.Fatal("close action did not run")
	}
}
