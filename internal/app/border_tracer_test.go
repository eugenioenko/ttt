package app

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/render"
	"github.com/eugenioenko/ttt/internal/term"
)

func TestBorderTracerCirclesFrameAndRestoresCells(t *testing.T) {
	screen := term.NewTcellScreenFrom(term.NewSimScreen())
	renderer := &render.Renderer{}
	rows := []string{"╭──╮", "│  │", "╰──╯"}
	cells := renderer.NextFrame(4, len(rows))
	for y, row := range rows {
		for x, ch := range []rune(row) {
			cells[y][x] = term.Cell{Ch: ch, Style: term.StyleBorder}
		}
	}
	original := make([][]term.Cell, len(cells))
	for y := range cells {
		original[y] = append([]term.Cell(nil), cells[y]...)
	}
	renderer.Render(screen)

	tracer := &borderTracer{borderTracerOptions: borderTracerOptions{length: 1}, dir: 1}
	visited := map[borderPos]bool{}
	for range 10 {
		tracer.tick(renderer, screen)
		lit := 0
		for y, row := range renderer.Frame() {
			for x, cell := range row {
				if cell.Style == term.StyleBorderActive {
					lit++
					visited[borderPos{x, y}] = true
				} else if cell != original[y][x] {
					t.Fatalf("cell (%d,%d) was not restored: %+v", x, y, cell)
				}
			}
		}
		if lit != 1 {
			t.Fatalf("%d cells lit after a tick, want 1", lit)
		}
	}
	if len(visited) != 10 {
		t.Fatalf("visited %d of the frame's 10 cells", len(visited))
	}
}
