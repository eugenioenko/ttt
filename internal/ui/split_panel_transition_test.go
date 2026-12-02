package ui

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/widgets"
)

func TestSplitPanelSlidesSidebarClosedAndOpen(t *testing.T) {
	now := time.Unix(0, 0)
	restore := widgets.SetAnimationClock(func() time.Time { return now })
	widgets.SetTransitionsEnabled(true)
	t.Cleanup(func() {
		restore()
		widgets.SetTransitionsEnabled(false)
		widgets.TakeAnimationRequest()
	})

	sidebar := NewSidebarWidget()
	s := NewSplitPanelWidget()
	s.Left = sidebar
	s.DividerPos = 30
	render := func() {
		grid := makeGrid(100, 20)
		s.SetRect(Rect{W: 100, H: 20})
		s.Render(NewRenderSurface(grid, Rect{W: 100, H: 20}))
	}
	render()
	open := s.DividerScreenX()

	sidebar.Visible = false
	s.ShowLeft = false
	s.AnimateLeft()
	now = now.Add(SidebarTransitionDuration / 3)
	render()
	if !s.Animating() {
		t.Fatal("closing should draw the sidebar mid-slide")
	}
	if x := s.DividerScreenX(); x <= 1 || x >= open {
		t.Fatalf("divider mid-close at %d, want between 1 and %d", x, open)
	}
	if s.OverDivider(open, 5) {
		t.Fatal("hit testing must follow the drawn divider, not the settled one")
	}

	sidebar.Visible = true
	s.ShowLeft = true
	reversedFrom := s.DividerScreenX()
	s.AnimateLeft()
	render()
	if x := s.DividerScreenX(); x != reversedFrom {
		t.Fatalf("reopening mid-close should start from the drawn edge %d, got %d", reversedFrom, x)
	}

	now = now.Add(SidebarTransitionDuration)
	render()
	if s.Animating() || s.DividerScreenX() != open {
		t.Fatalf("settled divider at %d animating=%v, want %d", s.DividerScreenX(), s.Animating(), open)
	}
}
