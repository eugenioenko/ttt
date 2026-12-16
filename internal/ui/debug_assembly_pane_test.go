package ui

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestDisassemblyRendersAssemblyTokensAndResizesWithinTab(t *testing.T) {
	highlight.SetTimeLimit(10 * time.Second)
	t.Cleanup(func() { highlight.SetTimeLimit(0) })
	g := NewEditorGroupWidget(nil, 4, true, "compact")
	pane := NewDisassemblyPane(0, true)
	defer pane.Close()
	g.SetDisassemblyPane(pane)
	line := "0x401005  mov    $0x2a,%eax"
	pane.SetInstructions([]string{line}, 0)
	g.SetRect(Rect{X: 3, Y: 2, W: 93, H: 24})
	cells := makeGrid(100, 30)
	render := func() { g.Render(NewRenderSurface(cells, g.GetRect())) }
	render()
	r := pane.GetRect()
	if r.Y != g.ContentRect().Y {
		t.Fatal("first instruction has blank space above it")
	}
	if cells[r.Y][r.X].Style != term.StyleDebugExecution {
		t.Fatal("missing instruction marker")
	}
	if pane.Highlighter == nil {
		t.Fatal("missing assembly grammar")
	}
	text := cells[r.Y][r.X+pane.GutterWidth():]
	if text[10].Style == text[9].Style || text[24].Style == text[9].Style {
		t.Fatal("mnemonic or register rendered as plain text")
	}
	x := r.X - 1
	if g.PointerShapeAt(x, r.Y) != term.PointerEWResize {
		t.Fatal("missing resize pointer")
	}
	for _, pos := range []int{x, x + 6} {
		g.HandleEvent(tcell.NewEventMouse(pos, r.Y, tcell.Button1, 0))
	}
	render()
	g.HandleEvent(tcell.NewEventMouse(x+6, r.Y, tcell.ButtonNone, 0))
	if g.OwnsPointerCapture() || pane.GetRect().X != r.X+6 {
		t.Fatal("divider did not resize or release capture")
	}
	g.HandleEvent(tcell.NewEventMouse(r.X+10, r.Y, tcell.Button1, 0))
	g.HandleEvent(tcell.NewEventMouse(r.X+10, r.Y, tcell.ButtonNone, 0))
	if g.keyEditor() != pane.EditorPaneWidget || g.editableKeyEditor() != nil {
		t.Fatal("assembly did not receive read-only focus")
	}
	g.NewFile()
	if g.activeAssembly() != nil {
		t.Fatal("split followed unrelated tab")
	}
	g.SwitchTab(0)
	if g.activeAssembly() != pane {
		t.Fatal("source lost its split")
	}
}

func TestDisassemblyShowsCurrentInstructionOneThirdDown(t *testing.T) {
	pane := NewDisassemblyPane(0, false)
	defer pane.Close()
	rect := Rect{W: 48, H: 10}
	lines := make([]string, 26)
	for i := range lines {
		lines[i] = "nop"
	}
	for _, current := range []int{0, 2, 12} {
		pane.SetRect(rect)
		pane.SetInstructions(lines, current)
		cells := makeGrid(rect.W, rect.H)
		pane.Render(NewRenderSurface(cells, rect))
		if row := min(current, rect.H/3); cells[row][0].Style != term.StyleDebugExecution {
			t.Errorf("instruction %d: expected marker at row %d", current, row)
		}
		for row, line := range cells {
			if line[1].Ch != ' ' || line[2].Ch != 'n' {
				t.Fatalf("row %d: expected one blank column between the marker gutter and instruction", row)
			}
		}
	}
}
