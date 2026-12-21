package ui

import (
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

const hoverMaxVisibleLines = 12
const hoverMaxWidth = 68

type HoverWidget struct {
	BaseWidget
	md             *widgets.MarkdownWidget
	scroll         *widgets.ScrollViewWidget
	AnchorX        int
	AnchorY        int
	OffsetX        int
	OffsetY        int
	Borders        *term.BorderSet
	BelowToolbar   bool
	Footer         string
	FooterRight    string
	FooterAction   string
	OnFooterAction func()
	maxLineW       int
	numLines       int
	actionHit      HitRegion
}

func NewHoverWidget(text string, x, y int, modifiers ...*tcell.ModMask) *HoverWidget {
	md := widgets.NewMarkdownWidget()
	if len(modifiers) > 0 {
		md.ControlModifiers = modifiers[0]
	}
	md.MaxWidth = hoverMaxWidth
	md.FillStyle = term.StylePaletteItem
	md.Box.PaddingLeft = 1
	md.Box.PaddingRight = 1
	md.SetContent(text)

	scroll := widgets.NewScrollViewWidget(md)
	md.SetScrollParent(scroll)

	maxW, lineCount := md.ContentSize(hoverMaxWidth)

	return &HoverWidget{
		md:       md,
		scroll:   scroll,
		AnchorX:  x,
		AnchorY:  y,
		maxLineW: maxW,
		numLines: lineCount,
	}
}

func (h *HoverWidget) HasContent() bool {
	return h.numLines > 0
}

func (h *HoverWidget) Focusable() bool { return false }

func (h *HoverWidget) visibleLines() int {
	v := h.numLines
	if v > hoverMaxVisibleLines {
		v = hoverMaxVisibleLines
	}
	return v
}

func (h *HoverWidget) Render(surface Surface) {
	if h.numLines == 0 {
		return
	}
	sw, sh := surface.Size()
	h.actionHit = HitRegion{}
	footerH := 0
	if h.Footer != "" {
		footerH = 1
		width := min(hoverMaxWidth, max(1, sw-6))
		h.maxLineW, h.numLines = h.md.ContentSize(width)
		h.maxLineW = max(h.maxLineW, textwidth.String(h.Footer)+4+textwidth.String(h.FooterRight)+2+textwidth.String(h.FooterAction))
	}

	visLines := h.visibleLines()
	if footerH > 0 && h.AnchorY-h.OffsetY == sh-1 {
		visLines = min(visLines, max(0, sh-3-footerH))
	}
	hasVScroll := h.numLines > visLines

	contentW := h.maxLineW + h.md.Box.PaddingLeft + h.md.Box.PaddingRight
	maxContentW := max(20, sw-6)
	if footerH > 0 {
		maxContentW = sw - 4
	}
	if contentW > maxContentW {
		contentW = maxContentW
	}

	menuW := contentW + 2
	if hasVScroll {
		menuW++
	}
	menuH := visLines + 2 + footerH

	localX := h.AnchorX - h.OffsetX
	localY := h.AnchorY - h.OffsetY

	x := localX
	if x+menuW > sw {
		x = sw - menuW
	}
	if x < 0 {
		x = 0
	}

	spaceAbove := localY
	y := localY - menuH
	if y < 0 {
		if spaceAbove < menuH {
			y = localY + 1
			if y+menuH > sh {
				menuH = sh - y
			}
		} else {
			y = 0
		}
	}

	if menuH <= 0 {
		h.SetRect(Rect{})
		return
	}

	if h.BelowToolbar {
		y = localY + 2
		if y+menuH > sh {
			y = max(0, localY-1-menuH)
		}
	}
	b := term.SingleBorderSet()
	if h.Borders != nil {
		b = *h.Borders
	}
	surface.DrawBorder(x, y, menuW, menuH, b, term.StyleBorder)

	innerW := menuW - 2
	innerH := menuH - 2
	if innerW <= 0 || innerH <= 0 {
		h.SetRect(Rect{X: h.OffsetX + x, Y: h.OffsetY + y, W: menuW, H: menuH})
		return
	}

	if footerH > 0 && innerH > 1 {
		innerH--
		row := y + 1 + innerH
		footer := surface.Sub(Rect{X: x + 1, Y: row, W: innerW, H: 1})
		footer.Fill(term.Cell{Ch: ' ', Style: term.StylePaletteItem})
		actionX := max(1, innerW-2-textwidth.String(h.FooterAction))
		rightX := max(1, actionX-1-textwidth.String(h.FooterRight))
		footer.DrawText(1, 0, h.Footer, max(1, rightX-1), term.StyleMuted)
		footer.DrawText(rightX, 0, h.FooterRight, max(1, actionX-1), term.StyleHoverCode)
		end := footer.DrawText(actionX, 0, h.FooterAction, innerW-1, term.StyleHoverBold)
		h.actionHit = HitRegion{X: h.OffsetX + x + actionX, Y: h.OffsetY + row, W: end - actionX + 2}
	}
	sub := surface.Sub(Rect{X: x + 1, Y: y + 1, W: innerW, H: innerH})
	h.scroll.SetRect(Rect{X: h.OffsetX + x + 1, Y: h.OffsetY + y + 1, W: innerW, H: innerH})
	h.scroll.Render(sub)

	h.SetRect(Rect{X: h.OffsetX + x, Y: h.OffsetY + y, W: menuW, H: menuH})
}

func (h *HoverWidget) HandleEvent(ev tcell.Event) EventResult {
	switch tev := ev.(type) {
	case *tcell.EventKey:
		if result := h.scroll.HandleEvent(ev); result == EventConsumed {
			return EventConsumed
		}
		return EventDismissed
	case *tcell.EventMouse:
		mx, my := tev.Position()
		r := h.GetRect()
		inside := mx >= r.X && mx < r.X+r.W && my >= r.Y && my < r.Y+r.H
		btn := tev.Buttons()
		if inside {
			if btn == tcell.Button1 && h.actionHit.Contains(mx, my) && h.OnFooterAction != nil {
				h.OnFooterAction()
				return EventConsumed
			}
			return h.scroll.HandleEvent(ev)
		}
		if btn != tcell.ButtonNone {
			return EventDismissed
		}
	}
	return EventIgnored
}

func (h *HoverWidget) IsDragging() bool {
	return false
}
