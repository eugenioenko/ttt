package ui

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func TestContentSplitSlidesPanelOpenAndClosed(t *testing.T) {
	for _, tc := range []struct {
		name     string
		position SplitPosition
		size     func(Rect) int
	}{
		{"bottom", SplitBottom, func(r Rect) int { return r.H }},
		{"right", SplitRight, func(r Rect) int { return r.W }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Unix(0, 0)
			restore := widgets.SetAnimationClock(func() time.Time { return now })
			widgets.SetTransitionsEnabled(true)
			t.Cleanup(func() {
				restore()
				widgets.SetTransitionsEnabled(false)
				widgets.TakeAnimationRequest()
			})

			cs := NewContentSplitWidget()
			cs.Position = tc.position
			cs.Top = NewSidebarWidget()
			cs.Bottom = NewSidebarWidget()
			cs.BottomH, cs.RightW = 10, 30
			frame := func() {
				widgets.BeginAnimationFrame()
				cs.SetRect(Rect{W: 100, H: 30})
				cs.Render(NewRenderSurface(makeGrid(100, 30), Rect{W: 100, H: 30}))
			}
			frame()
			settled := tc.size(cs.BottomRect())

			// The editor sat idle long past the duration before the toggle.
			now = now.Add(time.Second)
			cs.ShowBottom = true
			cs.AnimateBottom()
			now = now.Add(PanelTransitionDuration / 3)
			frame()
			drawn := tc.size(cs.drawnBottomRect())
			if !cs.Animating() || drawn <= 0 || drawn >= settled {
				t.Fatalf("drawn size mid-open = %d animating=%v, want between 0 and %d", drawn, cs.Animating(), settled)
			}
			if tc.size(cs.BottomRect()) != settled {
				t.Fatal("BottomRect must stay settled so terminals are sized for the end state")
			}
			if tc.position == SplitBottom && cs.DividerScreenY() != cs.drawnBottomRect().Y-1 {
				t.Fatal("hit testing must follow the drawn divider")
			}

			now = now.Add(PanelTransitionDuration)
			frame()
			if cs.Animating() || tc.size(cs.drawnBottomRect()) != settled {
				t.Fatalf("settled size = %d, want %d", tc.size(cs.drawnBottomRect()), settled)
			}

			cs.ShowBottom = false
			cs.AnimateBottom()
			now = now.Add(PanelTransitionDuration / 3)
			frame()
			if closing := tc.size(cs.drawnBottomRect()); !cs.drawsBottom() || closing <= 0 || closing >= settled {
				t.Fatalf("drawn size mid-close = %d, want a shrinking panel below %d", closing, settled)
			}
			now = now.Add(PanelTransitionDuration)
			frame()
			if cs.drawsBottom() || cs.Animating() {
				t.Fatal("a closed panel should no longer be drawn")
			}
		})
	}
}

func TestContentSplitDoesNotAnimateWithoutTransitions(t *testing.T) {
	cs := NewContentSplitWidget()
	cs.Bottom = NewSidebarWidget()
	cs.SetRect(Rect{W: 100, H: 30})
	cs.ShowBottom = true
	cs.AnimateBottom()
	if cs.Animating() || cs.drawnBottomRect() != cs.BottomRect() {
		t.Fatal("simulated screens and tests must draw the settled layout")
	}
}

type pointerRecorder struct {
	BaseWidget
	events int
}

func (p *pointerRecorder) Render(Surface) {}

func (p *pointerRecorder) HandleEvent(tcell.Event) EventResult {
	p.events++
	return EventConsumed
}

func TestContentSplitSlideStopsForDragAndClosingPanelTakesNoInput(t *testing.T) {
	now := time.Unix(0, 0)
	restore := widgets.SetAnimationClock(func() time.Time { return now })
	widgets.SetTransitionsEnabled(true)
	t.Cleanup(func() {
		restore()
		widgets.SetTransitionsEnabled(false)
		widgets.TakeAnimationRequest()
	})

	top := &pointerRecorder{}
	cs := NewContentSplitWidget()
	cs.Top = top
	cs.Bottom = NewSidebarWidget()
	cs.BottomH = 10
	frame := func() {
		widgets.BeginAnimationFrame()
		cs.SetRect(Rect{W: 100, H: 30})
		cs.Render(NewRenderSurface(makeGrid(100, 30), Rect{W: 100, H: 30}))
	}
	frame()
	cs.ShowBottom = true
	frame()

	cs.ShowBottom = false
	cs.AnimateBottom()
	now = now.Add(PanelTransitionDuration / 3)
	frame()
	closing := cs.drawnBottomRect()
	cs.HandleEvent(tcell.NewEventMouse(10, closing.Y+1, tcell.Button1, tcell.ModNone))
	cs.HandleEvent(tcell.NewEventMouse(10, closing.Y+1, tcell.ButtonNone, tcell.ModNone))
	if top.events != 0 {
		t.Fatal("a click on the closing panel must not reach Top outside its rectangle")
	}

	cs.ShowBottom = true
	cs.AnimateBottom()
	now = now.Add(PanelTransitionDuration / 4)
	frame()
	if !cs.Animating() {
		t.Fatal("the panel should be reopening")
	}
	cs.StopSlide()
	if cs.Animating() || cs.drawnBottomRect() != cs.BottomRect() {
		t.Fatal("a resize must show the settled size at once")
	}
}
