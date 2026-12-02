package ui

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
)

func cellsOf(s string) []term.Cell {
	var row []term.Cell
	for _, r := range s {
		row = append(row, term.Cell{Ch: r})
	}
	return row
}

func composeRow(outgoing, incoming string, offset, dir int) string {
	grid := makeGrid(len([]rune(incoming)), 1)
	composeSlideRow(NewRenderSurface(grid, Rect{W: len(grid[0]), H: 1}), cellsOf(outgoing), cellsOf(incoming), 0, offset, dir)
	out := make([]rune, len(grid[0]))
	for x, c := range grid[0] {
		out[x] = c.Ch
	}
	return string(out)
}

func TestComposeSlideRow(t *testing.T) {
	for _, tc := range []struct {
		name        string
		offset, dir int
		want        string
	}{
		{"start shows the outgoing frame", 0, 1, "aaaaBB"},
		{"forward enters from the right", 2, 1, "aaBBCD"},
		{"backward enters from the left, right edge first", 2, -1, "GHaaaa"},
		{"end shows the incoming frame", 6, 1, "CDEFGH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := composeRow("aaaaBB", "CDEFGH", tc.offset, tc.dir); got != tc.want {
				t.Fatalf("row = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestComposeSlideRowKeepsWideRunesOffTheSeam(t *testing.T) {
	// 界 lands on the column before the seam, where the terminal would paint
	// its second half over the incoming frame.
	if got := composeRow("abcde界", "xyzwvu", 2, 1); got != "cde xy" {
		t.Fatalf("row = %q, want %q", got, "cde xy")
	}
}

func TestEditorGroupSlidesContentOnTabSwitch(t *testing.T) {
	now := withTransitionClock(t)
	g := NewEditorGroupWidget(nil, 4, false, "compact")
	g.OpenBufferReadOnly("left", "", []string{"LLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLL"})
	g.OpenBufferReadOnly("right", "", []string{"RRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRR"})
	// Index 0 is the group's untitled tab.
	g.SwitchTab(1)
	frame := func() string {
		widgets.BeginAnimationFrame()
		grid := makeGrid(60, 10)
		g.SetRect(Rect{W: 60, H: 10})
		g.Render(NewRenderSurface(grid, Rect{W: 60, H: 10}))
		row := ""
		for _, c := range grid[g.ContentRect().Y] {
			row += string(c.Ch)
		}
		return row
	}
	frame()

	g.NextTab()
	// The slide starts with the first frame drawn after the switch.
	if start := frame(); !strings.HasPrefix(strings.TrimSpace(start), "LLL") {
		t.Fatalf("first frame = %q, want the outgoing tab", start)
	}
	*now = now.Add(TabTransitionDuration / 4)
	mid := frame()
	if !strings.Contains(mid, "LLL") || !strings.Contains(mid, "RRR") || strings.Index(mid, "L") > strings.Index(mid, "R") {
		t.Fatalf("mid-slide row = %q, want the old tab leaving left and the new one entering right", mid)
	}

	*now = now.Add(TabTransitionDuration)
	if settled := frame(); strings.Contains(settled, "L") {
		t.Fatalf("settled row = %q, want only the new tab", settled)
	}
}
