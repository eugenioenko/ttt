package e2e

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/gdamore/tcell/v3"
)

func TestPanelDragPersistsVisibilityOnlyOnRelease(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()

	cs := h.app.ContentSplit
	r := cs.GetRect()
	edge := r.Y + r.H
	mouse := func(y int, btn tcell.ButtonMask) {
		h.app.Root.HandleEvent(tcell.NewEventMouse(60, y, btn, tcell.ModNone))
		h.redraw()
	}
	if cs.ShowBottom {
		t.Fatal("panel should start closed")
	}

	mouse(edge, tcell.Button1)
	for _, y := range []int{edge - 5, edge - 10} {
		mouse(y, tcell.Button1)
		if got := config.LoadState(); got.PanelVisible {
			t.Fatalf("visibility saved mid-drag at y=%d: %+v", y, got)
		}
	}
	if !cs.Dragging() {
		t.Fatal("drag was canceled mid-drag")
	}
	mouse(edge-10, tcell.ButtonNone)

	if !cs.ShowBottom {
		t.Fatal("panel should be open after dragging it open")
	}
	if got := config.LoadState(); !got.PanelVisible {
		t.Fatalf("state after drag-open = %+v, want panel visible", got)
	}
}
