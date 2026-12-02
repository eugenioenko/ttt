package ui

import (
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/eugenioenko/ttt/internal/widgets"
)

const TabTransitionDuration = 120 * time.Millisecond

// tabSlide moves the content area sideways when the active tab changes: the
// previous frame leaves on one side while the new tab enters from the other,
// toward the side the new tab sits on in the tab bar.
type tabSlide struct {
	transition widgets.Transition
	tabID      string
	index      int
	dir        int
	// shown is the content area as last displayed, outgoing the frame the
	// slide started from, and fresh this frame's content before compositing.
	shown, outgoing, fresh [][]term.Cell
}

func (g *EditorGroupWidget) slideTabContent(surface Surface) {
	s := &g.tabSlide
	reader, ok := surface.(widgets.CellReader)
	t := g.activeTab()
	if !ok || t == nil || !widgets.TransitionsEnabled() {
		s.transition.Stop()
		s.tabID, s.shown = "", nil
		return
	}
	w, h := surface.Size()
	if s.tabID != "" && s.tabID != t.ID && gridSize(s.shown, w, h) {
		s.dir = 1
		if g.active < s.index {
			s.dir = -1
		}
		s.outgoing, s.shown = s.shown, s.outgoing
		s.transition.Start(0, w, TabTransitionDuration)
	}
	s.tabID, s.index = t.ID, g.active
	if offset, ok := s.transition.Value(); ok && gridSize(s.outgoing, w, h) {
		s.fresh = readGrid(s.fresh, reader, w, h)
		for y := range h {
			composeSlideRow(surface, s.outgoing[y], s.fresh[y], y, offset, s.dir)
		}
	}
	s.shown = readGrid(s.shown, reader, w, h)
}

// composeSlideRow draws one row offset columns into the slide. A wide rune
// whose second column would land across the seam becomes a space: the
// terminal would paint it over the first column of the other frame.
func composeSlideRow(surface Surface, outgoing, incoming []term.Cell, y, offset, dir int) {
	w := len(incoming)
	seam := w - offset
	if dir < 0 {
		seam = offset
	}
	for x := range w {
		var c term.Cell
		switch {
		case dir > 0 && x < seam:
			c = outgoing[x+offset]
		case dir > 0:
			c = incoming[x-seam]
		case x < seam:
			c = incoming[x+w-offset]
		default:
			c = outgoing[x-seam]
		}
		if (x+1 == seam || x+1 == w) && c.Ch != 0 && textwidth.Rune(c.Ch) > 1 {
			c = term.Cell{Ch: ' ', Style: c.Style}
		}
		surface.SetCell(x, y, c)
	}
}

func gridSize(grid [][]term.Cell, w, h int) bool {
	return len(grid) == h && (h == 0 || len(grid[0]) == w)
}

func readGrid(dst [][]term.Cell, reader widgets.CellReader, w, h int) [][]term.Cell {
	if !gridSize(dst, w, h) {
		dst = make([][]term.Cell, h)
		for y := range dst {
			dst[y] = make([]term.Cell, w)
		}
	}
	for y := range h {
		for x := range w {
			dst[y][x], _ = reader.CellAt(x, y)
		}
	}
	return dst
}
