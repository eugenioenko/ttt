package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/render"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/gdamore/tcell/v3"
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

func TestBorderTracerContinuesAfterPasteConsumesTick(t *testing.T) {
	a := prepareListenTestApp(t)
	tracer := &borderTracer{borderTracerOptions: borderTracerOptions{
		delayMS: int(time.Hour.Milliseconds()), length: 1,
	}, dir: 1}
	a.borderTracer = tracer
	tick := tcell.NewEventInterrupt(&borderTracerTick{tracer: tracer})
	for _, event := range []tcell.Event{
		tcell.NewEventPaste(true),
		tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone),
		tick,
		tcell.NewEventPaste(false),
	} {
		requireNoError(t, a.Screen.PostEvent(event))
	}
	startListenTestEventLoop(t, a)
	requireNoError(t, runExecMain(a, func() error {
		if tracer.timer == nil || !tracer.timer.Stop() {
			return fmt.Errorf("paste consumed the tracer tick without scheduling its successor")
		}
		if tracer.hue != 0 {
			return fmt.Errorf("tracer advanced during paste: hue = %v", tracer.hue)
		}
		if buf := a.EditorGroup.ActiveBuffer(); buf == nil || len(buf.Lines) == 0 || buf.Lines[0] != "x" {
			return fmt.Errorf("paste did not insert its text")
		}
		// Deliver the scheduled successor without waiting for the wall clock.
		return a.Screen.PostEvent(tcell.NewEventInterrupt(&borderTracerTick{tracer: tracer}))
	}))
	requireNoError(t, runExecMain(a, func() error {
		if tracer.hue != borderTracerHueStep || len(tracer.trail) != 1 {
			return fmt.Errorf("tracer did not advance after paste: hue = %v, trail = %v", tracer.hue, tracer.trail)
		}
		if tracer.timer == nil || !tracer.timer.Stop() {
			return fmt.Errorf("post-paste tick did not schedule its successor")
		}
		a.stopBorderTracer()
		return nil
	}))
}

func TestPasteDeliversInterruptsAfterCollecting(t *testing.T) {
	a := prepareListenTestApp(t)
	var ranDuringPaste, ran bool
	pasting := true
	task := tcell.NewEventInterrupt(&taskDelivery{run: func() { ran, ranDuringPaste = true, pasting }})
	for _, event := range []tcell.Event{
		tcell.NewEventPaste(true),
		tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone),
		task,
		tcell.NewEventPaste(false),
	} {
		requireNoError(t, a.Screen.PostEvent(event))
	}
	startListenTestEventLoop(t, a)
	requireNoError(t, runExecMain(a, func() error {
		pasting = false
		return nil
	}))
	requireNoError(t, runExecMain(a, func() error {
		if !ran || ranDuringPaste {
			return fmt.Errorf("interrupt from paste: ran = %v, during paste = %v", ran, ranDuringPaste)
		}
		return nil
	}))
}
