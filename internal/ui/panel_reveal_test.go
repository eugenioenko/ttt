package ui

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/anim"
	"github.com/gdamore/tcell/v3"
)

const revealTestDuration = 100 * time.Millisecond

type revealClock struct {
	now    time.Time
	engine *anim.Engine
}

func newRevealClock() *revealClock {
	c := &revealClock{now: time.Unix(1000, 0)}
	c.engine = anim.NewEngine(func() time.Time { return c.now })
	c.engine.BeginFrame()
	return c
}

func (c *revealClock) advance(d time.Duration) {
	c.now = c.now.Add(d)
	c.engine.BeginFrame()
	c.engine.Step()
}

func newRevealSidebar(c *revealClock) *SplitPanelWidget {
	split := NewSplitPanelWidget()
	split.Left, split.Right = &mockWidget{}, &mockWidget{}
	split.DividerPos = 20
	split.ShowLeft = false
	split.Anim = c.engine
	split.SetRect(Rect{W: 80, H: 20})
	return split
}

func newRevealPanel(c *revealClock, pos SplitPosition) *ContentSplitWidget {
	split := NewContentSplitWidget()
	split.Top, split.Bottom = &passThroughWidget{}, &passThroughWidget{}
	split.Position = pos
	split.BottomH, split.RightW = 10, 30
	split.Anim = c.engine
	split.SetRect(Rect{W: 80, H: 30})
	return split
}

func TestSidebarSlidesOpenAndClosed(t *testing.T) {
	c := newRevealClock()
	split := newRevealSidebar(c)
	rest := split.clampedDividerX(80)

	split.AnimateLeft(true, revealTestDuration)
	if !split.ShowLeft || split.leftShown() {
		t.Fatalf("on open: ShowLeft %v, drawn %v; want target shown, nothing drawn yet", split.ShowLeft, split.leftShown())
	}
	c.advance(revealTestDuration / 2)
	mid := split.DividerScreenX()
	if want := revealSize(anim.OutCubic(0.5), 20) + 1; mid != want {
		t.Fatalf("divider midway = %d, want %d", mid, want)
	}
	c.advance(revealTestDuration)
	if split.Animating() || split.DividerScreenX() != rest {
		t.Fatalf("after open: animating %v, divider %d, want resting %d", split.Animating(), split.DividerScreenX(), rest)
	}

	split.AnimateLeft(false, revealTestDuration)
	if split.ShowLeft || !split.leftShown() {
		t.Fatal("closing sidebar must stay drawn until it slides away")
	}
	c.advance(revealTestDuration)
	if split.leftShown() || split.Animating() {
		t.Fatal("sidebar still drawn after closing")
	}
}

func TestSidebarReversalStartsWhereItIs(t *testing.T) {
	c := newRevealClock()
	split := newRevealSidebar(c)
	split.AnimateLeft(true, revealTestDuration)
	c.advance(revealTestDuration / 2)
	before := split.DividerScreenX()

	split.AnimateLeft(false, revealTestDuration)
	if got := split.DividerScreenX(); got != before {
		t.Fatalf("reversal jumped from %d to %d", before, got)
	}
}

func TestSidebarDragStopsSlide(t *testing.T) {
	c := newRevealClock()
	split := newRevealSidebar(c)
	split.OnResize = func(w int) { split.DividerPos = w }
	split.AnimateLeft(true, revealTestDuration)
	c.advance(revealTestDuration / 2)

	x := split.DividerScreenX()
	split.HandleEvent(tcell.NewEventMouse(x, 3, tcell.Button1, 0))
	split.HandleEvent(tcell.NewEventMouse(x+5, 3, tcell.Button1, 0))
	if split.Animating() {
		t.Fatal("dragging the divider left the slide running")
	}
	if got, want := split.DividerScreenX(), x+5; got != want {
		t.Fatalf("divider = %d, want pointer column %d", got, want)
	}
}

func TestSidebarWithoutEnabledEngineShowsAtOnce(t *testing.T) {
	c := newRevealClock()
	c.engine.SetEnabled(false)
	split := newRevealSidebar(c)
	split.AnimateLeft(true, revealTestDuration)
	if split.Animating() || !split.leftShown() {
		t.Fatal("disabled engine must show the sidebar at once")
	}
	split.Anim = nil
	split.AnimateLeft(false, revealTestDuration)
	if split.leftShown() {
		t.Fatal("nil engine must hide the sidebar at once")
	}
}

func TestPanelSlidesFromItsOuterEdge(t *testing.T) {
	for _, pos := range []SplitPosition{SplitBottom, SplitRight} {
		c := newRevealClock()
		split := newRevealPanel(c, pos)
		full := split.BottomRect()

		split.AnimateBottom(true, revealTestDuration)
		if split.bottomShown() {
			t.Fatalf("pos %v: panel drawn before the slide starts", pos)
		}
		c.advance(revealTestDuration / 2)
		shown := split.shownBottomRect(split.GetRect())
		p := anim.OutCubic(0.5)
		if pos == SplitRight {
			if shown.W != revealSize(p, full.W) || shown.X+shown.W != full.X+full.W || split.DividerScreenX() != shown.X-1 {
				t.Fatalf("right midway rect %+v, full %+v, divider %d", shown, full, split.DividerScreenX())
			}
		} else {
			if shown.H != revealSize(p, full.H) || shown.Y+shown.H != full.Y+full.H || split.DividerScreenY() != shown.Y-1 {
				t.Fatalf("bottom midway rect %+v, full %+v, divider %d", shown, full, split.DividerScreenY())
			}
			if got, want := split.TopContentHeight(), shown.Y-1; got != want {
				t.Fatalf("top height midway = %d, want %d", got, want)
			}
		}
		if split.BottomRect() != full {
			t.Fatalf("pos %v: BottomRect changed while sliding; terminals size to it", pos)
		}

		c.advance(revealTestDuration)
		if split.shownBottomRect(split.GetRect()) != full {
			t.Fatalf("pos %v: panel did not settle at its full size", pos)
		}

		split.AnimateBottom(false, revealTestDuration)
		if split.ShowBottom || !split.bottomShown() {
			t.Fatalf("pos %v: closing panel must stay drawn until it slides away", pos)
		}
		c.advance(revealTestDuration)
		if split.bottomShown() {
			t.Fatalf("pos %v: panel still drawn after closing", pos)
		}
	}
}

func TestPanelResizeStopsSlide(t *testing.T) {
	c := newRevealClock()
	split := newRevealPanel(c, SplitBottom)
	split.AnimateBottom(true, revealTestDuration)
	c.advance(revealTestDuration / 2)

	split.ResizePanel(1)
	if split.Animating() {
		t.Fatal("keyboard resize left the slide running")
	}
	if split.shownBottomRect(split.GetRect()) != split.BottomRect() {
		t.Fatal("panel not at its resized size")
	}
}
