package render

import (
	"unicode/utf8"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
)

// Renderer handles diff-based rendering to the terminal screen.
type Renderer struct {
	prev  [][]term.Cell
	curr  [][]term.Cell
	spare [][]term.Cell
}

// NextFrame returns a cleared w x h grid to draw the next frame into. Frames
// alternate between two grids: one is the previous frame, kept to diff against,
// and the other is drawn into, so a grid is only reallocated when the size changes.
func (r *Renderer) NextFrame(w, h int) [][]term.Cell {
	grid := r.spare
	if len(grid) != h || (h > 0 && len(grid[0]) != w) {
		grid = make([][]term.Cell, h)
		for y := range grid {
			grid[y] = make([]term.Cell, w)
		}
		r.spare = grid
	} else {
		for y := range grid {
			clear(grid[y])
		}
	}
	r.curr = grid
	return grid
}

// Render diffs the grid from NextFrame against the previous frame and emits minimal
// updates to the screen.
func (r *Renderer) Render(screen term.Screen) {
	sanitizeOrphanedWideHeads(r.curr)
	for y, row := range r.curr {
		for x, cell := range row {
			if r.prev == nil || y >= len(r.prev) || x >= len(r.prev[y]) || r.prev[y][x] != cell {
				screen.SetCell(x, y, cell)
			}
		}
	}
	screen.Show()
	r.spare, r.prev = r.prev, r.curr
}

// sanitizeOrphanedWideHeads replaces any wide glyph head whose continuation cell
// was overwritten by non-blank content (e.g. an overlay border) with a space,
// preserving the head cell's style so the terminal does not paint the wide glyph
// across the overwriting cell.
func sanitizeOrphanedWideHeads(grid [][]term.Cell) {
	for _, row := range grid {
		for x := 0; x < len(row)-1; x++ {
			if c := &row[x]; (c.Text == "" && c.Ch < utf8.RuneSelf) || !cellCoversNextColumn(*c) {
				continue
			}
			if !isWideContinuation(row[x+1]) {
				row[x].Ch = ' '
				row[x].Text = ""
			}
		}
	}
}

func cellCoversNextColumn(c term.Cell) bool {
	if c.Text != "" {
		return textwidth.GraphemeWidth(c.Text) > 1
	}
	return c.Ch != 0 && textwidth.Rune(c.Ch) > 1
}

func isWideContinuation(c term.Cell) bool {
	return (c.Ch == 0 || c.Ch == ' ') && (c.Text == "" || c.Text == " ")
}

// Frame returns the grid currently on screen.
func (r *Renderer) Frame() [][]term.Cell {
	return r.prev
}

// Patch updates one on-screen cell without rendering a new frame. The caller
// must call screen.Show.
func (r *Renderer) Patch(screen term.Screen, x, y int, c term.Cell) {
	r.prev[y][x] = c
	screen.SetCell(x, y, c)
}

// Clear resets the renderer's buffers.
func (r *Renderer) Clear() {
	r.prev = nil
	r.curr = nil
	r.spare = nil
}
