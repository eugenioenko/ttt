package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/terminal"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/eugenioenko/xterm-go"
	"github.com/gdamore/tcell/v3"
)

// Guards against dragging to the bottom resolving against a stale TotalItems
// snapshot instead of going live against the streaming PTY.
func TestScrollbarDragToBottomGoesLiveDespiteStaleTotalItems(t *testing.T) {
	term, err := terminal.New("/bin/cat", 20, 5, 1000, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Run()

	for i := 0; i < 10; i++ {
		term.WriteString("line\n")
	}
	deadline := time.Now().Add(2 * time.Second)
	for term.ScrollbackLen() <= 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if term.ScrollbackLen() <= 3 {
		t.Fatalf("setup: expected live ScrollbackLen() > 3, got %d", term.ScrollbackLen())
	}

	tw := NewTerminalWidget(term, nil)
	tw.SetRect(Rect{X: 0, Y: 0, W: 20, H: 5})

	// Stale snapshot: only 3 lines of scrollback existed at last Render().
	tw.scrollbar.X = 19
	tw.scrollbar.Y = 0
	tw.scrollbar.Height = 5
	tw.scrollbar.TotalItems = 8 // sbLen(3) + rows(5)
	tw.scrollbar.TopItem = 0
	tw.scrollOffset = 3

	ev := tcell.NewEventMouse(19, 4, tcell.Button1, tcell.ModNone)
	tw.HandleEvent(ev)

	if tw.scrollOffset != 0 {
		t.Errorf("scrollOffset = %d, want 0 after dragging to the scrollbar's bottom", tw.scrollOffset)
	}
}

func TestEscapeCollapsesDraggedTerminalScrollbar(t *testing.T) {
	for _, host := range []string{"tab", "panel"} {
		t.Run(host, func(t *testing.T) {
			const w, h = 30, 8
			dev, err := terminal.New("/bin/cat", 20, 5, 1000, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			defer dev.Close()
			dev.Snapshot(func(xt *xterm.Terminal) {
				xt.WriteString(strings.Repeat("row\r\n", 40))
			})
			tw := NewTerminalWidget(dev, nil)
			var main Widget = NewTerminalTabWidget(tw)
			if host == "panel" {
				panel := NewTerminalPanelWidget()
				panel.AddTerminal(tw)
				bottom := NewBottomPanelWidget(nil)
				bottom.AddPanel("terminal", "Terminal", panel)
				main = bottom
			}
			root := NewRoot(main)
			root.ScrollbarStyle = widgets.ScrollbarMinimal
			root.SetSize(w, h)
			grid := makeGrid(w, h)
			root.Render(grid)
			x, y := tw.scrollbar.X, tw.scrollbar.Y
			root.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			root.HandleEvent(tcell.NewEventMouse(x-2, y+1, tcell.Button1, 0))
			root.Render(grid)
			if !tw.scrollbar.IsDragging() || grid[y][x].Ch != '█' {
				t.Fatal("drag outside track should keep scrollbar expanded")
			}
			root.HandleEvent(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			root.Render(grid)
			if tw.scrollbar.IsDragging() || grid[y][x].Ch == '█' {
				t.Fatal("Escape left terminal scrollbar expanded")
			}
		})
	}
}
