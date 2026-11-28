package ui

import (
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
)

type DebugToolbar struct {
	Corner       ToolbarCorner
	EditorBounds func() Rect
	Borders      *term.BorderSet
	CanStep      func() bool
	Attached     bool
	OnCommand    func(string)
	OnMenu       func(int, int)
	rect         Rect
	hits         [5]HitRegion
}

func (b *DebugToolbar) Contains(x, y int) bool { return b != nil && b.rect.Contains(x, y) }

func (b *DebugToolbar) buttons() [5]icons.Name {
	stop := icons.DebugStop
	if b.Attached {
		stop = icons.DebugDetach
	}
	return [5]icons.Name{icons.DebugStepOver, icons.DebugStepIn, icons.DebugStepOut, stop, icons.More}
}

func (b *DebugToolbar) render(surface Surface) {
	buttons := b.buttons()
	width := 3
	for _, name := range buttons {
		width += textwidth.Rune(icons.Rune(name)) + 2
	}
	b.rect = toolbarRect(b.EditorBounds(), width, b.Corner)
	if b.rect.W == 0 {
		return
	}
	drawFloatingBar(surface, b.Borders, b.rect)
	x, y := b.rect.X+1, b.rect.Y+1
	ox, oy := surface.Origin()
	for i, name := range buttons {
		style := term.StyleInputAction
		if i < 3 && !b.CanStep() {
			style = term.StyleMuted
		}
		end := surface.DrawText(x, y, " "+string(icons.Rune(name))+" ", b.rect.X+b.rect.W-1, style)
		b.hits[i] = HitRegion{X: ox + x, Y: oy + y, W: end - x}
		x = end
		if i == 2 {
			x++
		}
	}
}

func (b *DebugToolbar) click(x, y int) {
	if hit := b.hits[4]; hit.Contains(x, y) {
		b.OnMenu(hit.X, hit.Y+1)
		return
	}
	commands := [4]string{"debug.stepOver", "debug.stepIn", "debug.stepOut", "debug.stop"}
	if b.Attached {
		commands[3] = "debug.detach"
	}
	for i, cmd := range commands {
		if b.hits[i].Contains(x, y) && (i >= 3 || b.CanStep()) {
			b.OnCommand(cmd)
			return
		}
	}
}
