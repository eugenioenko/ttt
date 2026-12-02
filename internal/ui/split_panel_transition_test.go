package ui

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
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

func TestSplitPanelDragDuringSlideFollowsThePointer(t *testing.T) {
	now := time.Unix(0, 0)
	restore := widgets.SetAnimationClock(func() time.Time { return now })
	widgets.SetTransitionsEnabled(true)
	t.Cleanup(func() {
		restore()
		widgets.SetTransitionsEnabled(false)
		widgets.TakeAnimationRequest()
	})

	sidebar := NewSidebarWidget()
	right := &pointerRecorder{}
	s := NewSplitPanelWidget()
	s.Left, s.Right = sidebar, right
	s.DividerPos = 30
	s.OnResize = func(w int) { s.DividerPos = w }
	frame := func() {
		widgets.BeginAnimationFrame()
		s.SetRect(Rect{W: 100, H: 20})
		s.Render(NewRenderSurface(makeGrid(100, 20), Rect{W: 100, H: 20}))
	}
	frame()

	sidebar.Visible, s.ShowLeft = false, false
	s.AnimateLeft()
	now = now.Add(SidebarTransitionDuration / 3)
	frame()
	s.HandleEvent(tcell.NewEventMouse(3, 5, tcell.Button1, tcell.ModNone))
	s.HandleEvent(tcell.NewEventMouse(3, 5, tcell.ButtonNone, tcell.ModNone))
	if right.events != 0 {
		t.Fatal("a click on the closing sidebar must not reach the right side")
	}

	sidebar.Visible, s.ShowLeft = true, true
	s.AnimateLeft()
	now = now.Add(SidebarTransitionDuration / 4)
	frame()
	drawn := s.DividerScreenX()
	s.HandleEvent(tcell.NewEventMouse(drawn, 5, tcell.Button1, tcell.ModNone))
	if !s.Dragging() || s.Animating() {
		t.Fatalf("pressing the drawn divider should start a drag and stop the slide (dragging=%v animating=%v)", s.Dragging(), s.Animating())
	}
	s.HandleEvent(tcell.NewEventMouse(20, 5, tcell.Button1, tcell.ModNone))
	frame()
	if s.Animating() || s.DividerScreenX() != s.DividerPos+1 {
		t.Fatalf("divider at %d after dragging to 20, want it to follow the pointer", s.DividerScreenX())
	}
}

func TestOpeningSlideRoutesInputByTheDrawnFrame(t *testing.T) {
	now := time.Unix(0, 0)
	restore := widgets.SetAnimationClock(func() time.Time { return now })
	widgets.SetTransitionsEnabled(true)
	t.Cleanup(func() {
		restore()
		widgets.SetTransitionsEnabled(false)
		widgets.TakeAnimationRequest()
	})

	sidebar := NewSidebarWidget()
	sidebar.Visible = false
	right := &pointerRecorder{}
	s := NewSplitPanelWidget()
	s.Left, s.Right, s.ShowLeft = sidebar, right, false
	s.DividerPos = 30
	frame := func() {
		widgets.BeginAnimationFrame()
		s.SetRect(Rect{W: 100, H: 20})
		s.Render(NewRenderSurface(makeGrid(100, 20), Rect{W: 100, H: 20}))
	}
	frame()

	sidebar.Visible, s.ShowLeft = true, true
	s.AnimateLeft()
	frame()
	if s.OverDivider(s.settledDividerX(100), 5) {
		t.Fatal("the settled divider is not drawn on the collapsed first frame")
	}
	s.HandleEvent(tcell.NewEventMouse(10, 5, tcell.Button1, tcell.ModNone))
	if right.events != 1 {
		t.Fatal("a click where the first frame draws the right side should reach it")
	}

	bottom := &pointerRecorder{}
	top := &pointerRecorder{}
	cs := NewContentSplitWidget()
	cs.Top, cs.Bottom, cs.BottomH = top, bottom, 10
	csFrame := func() {
		widgets.BeginAnimationFrame()
		cs.SetRect(Rect{W: 100, H: 30})
		cs.Render(NewRenderSurface(makeGrid(100, 30), Rect{W: 100, H: 30}))
	}
	csFrame()
	cs.ShowBottom = true
	cs.AnimateBottom()
	csFrame()
	if cs.OverDivider(10, cs.BottomRect().Y-1) || cs.DividerScreenY() != -1 {
		t.Fatal("the panel divider is not drawn on the first opening frame")
	}
	cs.HandleEvent(tcell.NewEventMouse(10, 28, tcell.Button1, tcell.ModNone))
	if top.events != 1 || bottom.events != 0 {
		t.Fatalf("a click on the first opening frame went to top=%d bottom=%d, want the drawn Top", top.events, bottom.events)
	}
}
