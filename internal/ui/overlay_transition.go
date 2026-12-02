package ui

import (
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
)

const OverlayTransitionDuration = 100 * time.Millisecond

// overlayProgressScale is the transition's integer range: 0 is fully rolled
// up, overlayProgressScale fully shown.
const overlayProgressScale = 1000

// overlayFrame holds what an overlay changed in its last frame, so it can roll
// closed after the widget is gone. Overlays draw over the whole screen, so the
// box is found by comparing the frame before and after the overlay drew.
type overlayFrame struct {
	box   Rect
	cells [][]term.Cell
	drawn [][]bool
}

type overlayAnimation struct {
	transition widgets.Transition
	last       overlayFrame
}

type closingOverlay struct {
	frame      overlayFrame
	transition widgets.Transition
}

func (r *Root) startOverlayOpen(w Widget) {
	// A new overlay replaces whatever is rolling closed, for example when the
	// menu bar moves from one menu to the next.
	r.closingOverlays = nil
	if !widgets.TransitionsEnabled() {
		return
	}
	if r.overlayAnimations == nil {
		r.overlayAnimations = map[Widget]*overlayAnimation{}
	}
	anim := &overlayAnimation{}
	anim.transition.Start(0, overlayProgressScale, OverlayTransitionDuration)
	r.overlayAnimations[w] = anim
}

func (r *Root) startOverlayClose(w Widget) {
	anim := r.overlayAnimations[w]
	if anim == nil {
		return
	}
	delete(r.overlayAnimations, w)
	if anim.last.box.W <= 0 || anim.last.box.H <= 0 {
		return
	}
	from := overlayProgressScale
	if p, ok := anim.transition.Peek(); ok {
		from = p
	}
	closing := &closingOverlay{frame: anim.last}
	closing.transition.Start(from, 0, OverlayTransitionDuration)
	r.closingOverlays = append(r.closingOverlays, closing)
}

func (r *Root) renderOverlay(cells [][]term.Cell, surface Surface, w Widget) {
	anim := r.overlayAnimations[w]
	if anim == nil || !widgets.TransitionsEnabled() {
		w.Render(surface)
		return
	}
	r.overlaySnapshot = copyGrid(r.overlaySnapshot, cells)
	w.Render(surface)
	before := r.overlaySnapshot
	box := changedBox(before, cells)
	anim.last.capture(before, cells, box)
	p, ok := anim.transition.Value()
	if !ok {
		return
	}
	shown := shownRows(box.H, p)
	for y := box.Y + shown; y < box.Y+box.H; y++ {
		copy(cells[y][box.X:box.X+box.W], before[y][box.X:box.X+box.W])
	}
}

func (r *Root) drawsClosingOverlay() bool {
	for _, closing := range r.closingOverlays {
		if _, ok := closing.transition.Peek(); ok {
			return true
		}
	}
	return false
}

func (r *Root) renderClosingOverlays(cells [][]term.Cell) {
	kept := r.closingOverlays[:0]
	for _, closing := range r.closingOverlays {
		p, ok := closing.transition.Value()
		if !ok {
			continue
		}
		kept = append(kept, closing)
		f := closing.frame
		for dy := range shownRows(f.box.H, p) {
			y := f.box.Y + dy
			if y >= len(cells) {
				break
			}
			for dx, drawn := range f.drawn[dy] {
				if x := f.box.X + dx; drawn && x < len(cells[y]) {
					cells[y][x] = f.cells[dy][dx]
				}
			}
		}
	}
	clear(r.closingOverlays[len(kept):])
	r.closingOverlays = kept
}

// shownRows rolls from the top down: a partly open overlay shows its first rows.
func shownRows(h, progress int) int {
	return min(max((h*progress+overlayProgressScale-1)/overlayProgressScale, 0), h)
}

func (f *overlayFrame) capture(before, after [][]term.Cell, box Rect) {
	f.box = box
	f.cells = f.cells[:0]
	f.drawn = f.drawn[:0]
	for y := box.Y; y < box.Y+box.H; y++ {
		row := append([]term.Cell(nil), after[y][box.X:box.X+box.W]...)
		drawn := make([]bool, box.W)
		for dx := range drawn {
			drawn[dx] = before[y][box.X+dx] != row[dx]
		}
		f.cells = append(f.cells, row)
		f.drawn = append(f.drawn, drawn)
	}
}

func changedBox(before, after [][]term.Cell) Rect {
	x0, y0, x1, y1 := -1, -1, -1, -1
	for y, row := range after {
		for x, c := range row {
			if c == before[y][x] {
				continue
			}
			if y0 < 0 {
				y0 = y
			}
			y1 = y
			if x0 < 0 || x < x0 {
				x0 = x
			}
			x1 = max(x1, x)
		}
	}
	if y0 < 0 {
		return Rect{}
	}
	return Rect{X: x0, Y: y0, W: x1 - x0 + 1, H: y1 - y0 + 1}
}

func copyGrid(dst, src [][]term.Cell) [][]term.Cell {
	if len(dst) != len(src) {
		dst = make([][]term.Cell, len(src))
	}
	for y, row := range src {
		if len(dst[y]) != len(row) {
			dst[y] = make([]term.Cell, len(row))
		}
		copy(dst[y], row)
	}
	return dst
}
