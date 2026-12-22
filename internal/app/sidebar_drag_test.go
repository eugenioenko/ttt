package app

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

type sidebarDragProbe struct {
	ui.Widget
	widths []int
}

func (p *sidebarDragProbe) Render(surface ui.Surface) {
	p.widths = append(p.widths, p.GetRect().W)
	p.Widget.Render(surface)
}

func TestSidebarDragDrawsLatestQueuedWidth(t *testing.T) {
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })

	a := prepareListenTestApp(t)
	a.ShowSidebar()
	probe := &sidebarDragProbe{Widget: a.SplitPanel.Left}
	a.SplitPanel.Left = probe
	const distance = 10
	start := a.SplitPanel.DividerPos
	end := start + distance
	RunEventLoop(a.Screen, a.Renderer, a, a.Running, a.CloseTerminal, func() {
		a.anim.engine.SetEnabled(true)
		x := a.SplitPanel.DividerScreenX()
		y := a.SplitPanel.GetRect().Y + 3
		for dx := 0; dx <= distance; dx++ {
			requireNoError(t, a.Screen.PostEvent(tcell.NewEventMouse(x+dx, y, tcell.Button1, 0)))
		}
		requireNoError(t, a.Screen.PostEvent(tcell.NewEventMouse(x+distance, y, tcell.ButtonNone, 0)))
		requireNoError(t, a.Screen.PostEvent(tcell.NewEventInterrupt(eventLoopShutdown{})))
	})

	for _, w := range probe.widths {
		if w != start && w != end {
			t.Fatalf("replayed stale drag positions, rendered widths %v", probe.widths)
		}
	}
	if a.Sidebar.GetRect().W != end || config.LoadState().SidebarWidth != end {
		t.Fatalf("release should draw and save width %d, rendered widths %v", end, probe.widths)
	}
}

func TestSidebarEdgeClickDuringOpeningKeepsSidebarVisible(t *testing.T) {
	for _, side := range []string{config.SidebarPositionLeft, config.SidebarPositionRight} {
		t.Run(side, func(t *testing.T) {
			previous := config.OverrideConfigDir
			config.OverrideConfigDir = t.TempDir()
			t.Cleanup(func() { config.OverrideConfigDir = previous })
			a := prepareListenTestApp(t)
			t.Cleanup(a.CloseTasks)
			a.SetSidebarPosition(side)
			a.anim.engine.SetEnabled(true)
			a.beginAnimationFrame()
			a.ShowSidebar()
			a.Root.Render(a.Renderer.NextFrame(80, 24))
			r := a.SplitPanel.GetRect()
			x := r.X
			if side == config.SidebarPositionRight {
				x += r.W - 1
			}
			a.Root.HandleEvent(tcell.NewEventMouse(x, r.Y+3, tcell.Button1, 0))
			if !a.SplitPanel.Dragging() {
				t.Fatal("edge press did not capture the pointer")
			}
			a.Root.HandleEvent(tcell.NewEventMouse(x, r.Y+3, tcell.ButtonNone, 0))
			if !a.Sidebar.Visible || config.LoadState().SidebarHidden {
				t.Fatal("stationary edge click closed the opening sidebar")
			}
		})
	}
}
