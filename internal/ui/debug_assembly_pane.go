package ui

import (
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/cursor"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

type DisassemblyPane struct {
	*EditorPaneWidget

	PreviousTab   string
	revealCurrent bool
	lastHeight    int
	source        *buffer.Buffer
	divider       mergeDivider
	focused       bool
	current       int
}

func NewDisassemblyPane(fraction float64, syntax bool) *DisassemblyPane {
	if fraction <= 0 || fraction >= 1 {
		fraction = 0.5
	}
	p := &DisassemblyPane{EditorPaneWidget: newReadOnlyPane(), divider: mergeDivider{fraction: fraction}, current: -1}
	p.LineNumbers = false
	p.markerGutterPadding = 1
	if syntax {
		p.Highlighter = highlight.NewForLanguage("asm")
	}
	p.BookmarkOverlay = func(line int) (Bookmark, bool) {
		return Bookmark{Icon: icons.Rune(icons.DebugExecution), Style: term.StyleDebugExecution}, line == p.current
	}
	return p
}

func (p *DisassemblyPane) SetInstructions(lines []string, current int) {
	if len(lines) == 0 {
		lines = []string{""}
	}
	p.current = current
	p.revealCurrent = current >= 0
	p.Buf.SetLines(lines)
	p.Selection.Clear()
	*p.Cursor = cursor.Cursor{Line: max(0, current)}
	p.Viewport.TopLine, p.Viewport.LeftCol = 0, 0
}

func (p *DisassemblyPane) ClearInstructionPointer() { p.current = -1 }

func (p *DisassemblyPane) Render(surface Surface) {
	r := p.GetRect()
	if p.current >= 0 && (p.revealCurrent || p.lastHeight != r.H) {
		p.Viewport.TopLine = max(0, p.current-r.H/3)
		p.revealCurrent = false
	}
	p.lastHeight = r.H
	p.EditorPaneWidget.Render(surface)
}

func (p *DisassemblyPane) Close() {
	p.CancelPointerCapture()
	p.Highlighter.Close()
}

func (p *DisassemblyPane) Fraction() float64 { return p.divider.fraction }
func (g *EditorGroupWidget) SetDisassemblyPane(p *DisassemblyPane) {
	if g.assembly == p && (p == nil || p.source == g.ActiveBuffer()) {
		return
	}
	if old := g.assembly; old != nil {
		old.cancelSplit()
		old.source = nil
	}
	g.assembly = p
	if p != nil {
		p.source = g.ActiveBuffer()
	}
}

func (g *EditorGroupWidget) SplitDisassemblyPane() *DisassemblyPane { return g.assembly }
func (g *EditorGroupWidget) ActiveDisassemblyPane() *DisassemblyPane {
	if pane, ok := g.activeContent().(*DisassemblyPane); ok {
		return pane
	}
	return g.activeAssembly()
}

func (g *EditorGroupWidget) activeAssembly() *DisassemblyPane {
	if p := g.assembly; p != nil && p.source != nil && p.source == g.ActiveBuffer() && g.activeTab().Diff == nil && g.visualMerge() == nil {
		return p
	}
	return nil
}

func (p *DisassemblyPane) renderSplit(g *EditorGroupWidget, s Surface) {
	w, h := s.Size()
	x, y := s.Origin()
	gap := min(1, w/3)
	span := w - gap
	m := min(10, span/2)
	left := p.divider.cut(x, span, m, span-m)
	right := left + gap
	b := term.SingleBorderSet()
	if g.Borders != nil {
		b = *g.Borders
	}
	p.divider.draw(s, Rect{X: left, W: gap, H: h}, b.Vertical)
	g.Editor.SetRect(Rect{X: x, Y: y, W: left, H: h})
	passive := g.Editor.Passive
	g.Editor.Passive = passive || p.focused
	g.Editor.Render(s.Sub(Rect{W: left, H: h}))
	p.SetRect(Rect{X: x + right, Y: y, W: w - right, H: h})
	p.Passive = passive || !p.focused
	p.Render(s.Sub(Rect{X: right, W: w - right, H: h}))
}

func (p *DisassemblyPane) cancelSplit() bool {
	drag := p.divider.dragging
	p.divider.dragging = false
	return p.CancelPointerCapture() || drag
}

func (p *DisassemblyPane) handleSplit(e *EditorPaneWidget, ev tcell.Event) EventResult {
	if m, ok := ev.(*tcell.EventMouse); ok {
		x, y := m.Position()
		held := m.Buttons()&tcell.Button1 != 0
		if p.divider.dragging {
			if held {
				p.divider.move(x, y)
				return EventCaptured
			}
			p.divider.dragging = false
			return EventConsumed
		}
		if e.OwnsPointerCapture() {
			return e.HandleEvent(ev)
		}
		if p.OwnsPointerCapture() {
			return p.HandleEvent(ev)
		}
		if p.divider.OverDivider(x, y) {
			if held {
				p.divider.dragging = true
				return EventCaptured
			}
			return EventConsumed
		}
		right := p.GetRect().Contains(x, y)
		if held {
			p.focused = right
		}
		if right {
			p.HandleEvent(ev)
			if p.OwnsPointerCapture() {
				return EventCaptured
			}
			return EventConsumed
		}
		return e.HandleEvent(ev)
	}
	if p.focused {
		return p.HandleEvent(ev)
	}
	return e.HandleEvent(ev)
}
