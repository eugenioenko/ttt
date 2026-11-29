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
	ViewLabel    func() string
	OnViewMenu   func(int, int)
	viewHit      HitRegion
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

func (b *DebugToolbar) layout() (Rect, string) {
	width := 3
	for _, name := range b.buttons() {
		width += textwidth.Rune(icons.Rune(name)) + 2
	}
	label := ""
	if b.ViewLabel != nil {
		if view := b.ViewLabel(); view != "" {
			label = " " + view + " " + string(icons.Rune(icons.ChevronDown)) + " "
		}
	}
	bounds := b.EditorBounds()
	rect := toolbarRect(bounds, width+textwidth.String(label), b.Corner)
	if rect.W == 0 && label != "" {
		label = " " + string(icons.Rune(icons.ChevronDown)) + " "
		rect = toolbarRect(bounds, width+textwidth.String(label), b.Corner)
	}
	if rect.W == 0 {
		label = ""
		rect = toolbarRect(bounds, width, b.Corner)
	}
	return rect, label
}

func (b *DebugToolbar) render(surface Surface) {
	var label string
	b.rect, label = b.layout()
	b.viewHit = HitRegion{}
	if b.rect.W == 0 {
		return
	}
	drawFloatingBar(surface, b.Borders, b.rect)
	x, y := b.rect.X+1, b.rect.Y+1
	ox, oy := surface.Origin()
	if label != "" {
		end := surface.DrawText(x, y, label, b.rect.X+b.rect.W-1, term.StyleInputAction)
		b.viewHit = HitRegion{X: ox + x, Y: oy + y, W: end - x}
		x = end
	}
	for i, name := range b.buttons() {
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
	if b.viewHit.Contains(x, y) && b.OnViewMenu != nil {
		b.OnViewMenu(b.viewHit.X, b.viewHit.Y+1)
		return
	}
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
