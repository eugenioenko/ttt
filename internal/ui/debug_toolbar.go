package ui

import (
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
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
	hits         [6]HitRegion
}

func (b *DebugToolbar) Contains(x, y int) bool { return b != nil && b.rect.Contains(x, y) }

type debugToolbarAction struct {
	icon       icons.Name
	command    string
	needsPause bool
}

func (b *DebugToolbar) buttons() [6]debugToolbarAction {
	stop := debugToolbarAction{icons.DebugStop, "debug.stop", false}
	if b.Attached {
		stop = debugToolbarAction{icons.DebugDetach, "debug.detach", false}
	}
	return [6]debugToolbarAction{
		{icons.DebugStepOver, "debug.stepOver", true},
		{icons.DebugStepIn, "debug.stepIn", true},
		{icons.DebugStepOut, "debug.stepOut", true},
		{icons.DebugContinue, "debug.continue", true},
		stop,
		{icons.More, "more", false},
	}
}

func (b *DebugToolbar) layout() (Rect, string) {
	width := 3
	for _, action := range b.buttons() {
		width += textwidth.Rune(icons.Rune(action.icon)) + 2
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
	for i, action := range b.buttons() {
		style := term.StyleInputAction
		if action.needsPause && !b.CanStep() {
			style = term.StyleMuted
		}
		end := surface.DrawText(x, y, " "+string(icons.Rune(action.icon))+" ", b.rect.X+b.rect.W-1, style)
		b.hits[i] = HitRegion{X: ox + x, Y: oy + y, W: end - x}
		x = end
		if i == 2 {
			x++
		}
	}
}

func (b *DebugToolbar) actionAt(x, y int) (string, HitRegion) {
	if b.viewHit.Contains(x, y) && b.OnViewMenu != nil {
		return "view", b.viewHit
	}
	for i, action := range b.buttons() {
		if b.hits[i].Contains(x, y) && (!action.needsPause || b.CanStep()) {
			return action.command, b.hits[i]
		}
	}
	return "", HitRegion{}
}

func (b *DebugToolbar) click(x, y int) {
	action, hit := b.actionAt(x, y)
	switch action {
	case "view":
		b.OnViewMenu(hit.X, hit.Y+1)
	case "more":
		b.OnMenu(hit.X, hit.Y+1)
	case "":
	default:
		b.OnCommand(action)
	}
}
