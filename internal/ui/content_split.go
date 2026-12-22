package ui

import (
	"time"

	"github.com/eugenioenko/ttt/v2/internal/anim"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

// The zero value must stay SplitBottom: the changes panel reuses this widget.
type SplitPosition int

const (
	SplitBottom SplitPosition = iota
	SplitRight
)

type ContentSplitWidget struct {
	BaseWidget
	Top               Widget
	Bottom            Widget
	Position          SplitPosition
	FullHeightRight   bool
	HideBottomDivider bool
	// ShowBottom is the state the panel is in or heading to; while it
	// animates, bottomShown and shownBottomRect say what is drawn.
	ShowBottom                bool
	Anim                      *anim.Engine
	reveal                    panelReveal
	BottomH                   int
	RightW                    int
	BottomRatio               float64
	MinTopH                   int
	MinBottomH                int
	MinRightW                 int
	Borders                   *term.BorderSet
	OnResize                  func(height int)
	OnResizeEnd               func()
	DividerHitTest            func(x, y int) bool
	OnBottomClick             func()
	OnTopClick                func()
	dragging                  bool
	dragOffset                int
	bottomDividerOffset       int
	wasPressed                bool
	capturedChild             Widget
	pointerCaptureInvalidated func()
	cancelingPointerCapture   bool
}

func (cs *ContentSplitWidget) WidgetChildren() []Widget {
	children := make([]Widget, 0, 2)
	if cs.Top != nil {
		children = append(children, cs.Top)
	}
	if cs.Bottom != nil {
		children = append(children, cs.Bottom)
	}
	return children
}

const (
	DefaultPanelWidth  = 60
	DefaultPanelHeight = 15
)

// Panel sizes below these are never saved or restored: the panel can be
// dragged through them on its way closed, and reopening at one would leave
// a sliver.
const (
	MinPanelHeight = 5
	MinPanelWidth  = 30
)

func NewContentSplitWidget() *ContentSplitWidget {
	return &ContentSplitWidget{
		ShowBottom: false,
		BottomH:    DefaultPanelHeight,
		RightW:     DefaultPanelWidth,
	}
}

func (cs *ContentSplitWidget) Focusable() bool { return false }

// AnimateBottom shows or hides the panel, sliding it when Anim is enabled.
func (cs *ContentSplitWidget) AnimateBottom(show bool, duration time.Duration) {
	cs.reveal.start(cs.Anim, cs.bottomShown(), show, duration)
	cs.ShowBottom = show
}

// StopAnimation jumps a running slide to its end, as a drag must.
func (cs *ContentSplitWidget) StopAnimation() { cs.reveal.stop() }

func (cs *ContentSplitWidget) Animating() bool {
	_, ok := cs.reveal.progress()
	return ok
}

func (cs *ContentSplitWidget) bottomShown() bool {
	if cs.Bottom == nil {
		return false
	}
	if _, ok := cs.reveal.progress(); ok {
		r := cs.shownBottomRect(cs.GetRect())
		return r.W > 0 && r.H > 0
	}
	return cs.ShowBottom
}

// shownBottomRect is the panel's rectangle as drawn this frame: bottomRect
// while it rests, and a slice of it at the outer edge while it slides.
func (cs *ContentSplitWidget) shownBottomRect(r Rect) Rect {
	full := cs.bottomRect(r)
	p, ok := cs.reveal.progress()
	if !ok {
		return full
	}
	if cs.Position == SplitRight {
		w := revealSize(p, full.W)
		full.X += full.W - w
		full.W = w
		return full
	}
	h := revealSize(p, full.H)
	full.Y += full.H - h
	full.H = h
	return full
}

func (cs *ContentSplitWidget) TopBorder() (int, bool) {
	if cs.bottomShown() && cs.Position == SplitRight {
		return 0, true
	}
	return cs.LeftTopBorder()
}

func (cs *ContentSplitWidget) LeftTopBorder() (int, bool) {
	offset, corner := 2, true
	if provider, ok := cs.Top.(topBorderProvider); ok {
		offset, corner = provider.TopBorder()
	}
	return min(offset, cs.TopContentHeight()), corner
}

func (cs *ContentSplitWidget) constrainedBottomHeight(totalH, requested int) int {
	if totalH <= 1 {
		return 0
	}
	maxBottom := max(totalH-1-max(cs.MinTopH, 0), 0)
	minBottom := min(max(cs.MinBottomH, 0), maxBottom)
	return min(max(requested, minBottom), maxBottom)
}

const minTopW = 20

func (cs *ContentSplitWidget) constrainedRightWidth(totalW, requested int) int {
	if totalW <= 1 {
		return 0
	}
	maxRight := max(totalW-1-minTopW, 0)
	minRight := min(max(cs.MinRightW, 0), maxRight)
	return min(max(requested, minRight), maxRight)
}

func (cs *ContentSplitWidget) requestedRightWidth(totalW int) int {
	if cs.RightW <= 0 && cs.BottomRatio > 0 {
		return int(float64(totalW) * cs.BottomRatio)
	}
	return cs.RightW
}

func (cs *ContentSplitWidget) requestedBottomHeight(totalH int) int {
	if cs.BottomH <= 0 && cs.BottomRatio > 0 {
		return int(float64(totalH) * cs.BottomRatio)
	}
	return cs.BottomH
}

// BottomRect returns the panel's outer rectangle, including headers, separators and padding.
// Hidden panels use the dimensions they would have when shown.
func (cs *ContentSplitWidget) BottomRect() Rect {
	return cs.bottomRect(cs.GetRect())
}

func (cs *ContentSplitWidget) bottomRect(r Rect) Rect {
	if cs.Position == SplitRight {
		width := cs.constrainedRightWidth(r.W, cs.requestedRightWidth(r.W))
		header := 1
		if cs.FullHeightRight {
			header = 0
		}
		return Rect{X: r.X + r.W - width, Y: r.Y + header, W: width, H: max(r.H-header, 0)}
	}
	height := cs.constrainedBottomHeight(r.H, cs.requestedBottomHeight(r.H))
	return Rect{X: r.X, Y: r.Y + r.H - height, W: max(r.W, 0), H: height}
}

func (cs *ContentSplitWidget) ResizePanel(delta int) {
	cs.reveal.stop()
	r := cs.GetRect()
	if cs.Position == SplitRight {
		size := cs.requestedRightWidth(r.W)
		if r.W > 1 {
			size = cs.constrainedRightWidth(r.W, cs.constrainedRightWidth(r.W, size)+delta)
		} else {
			size += delta
		}
		cs.RightW = max(size, 1)
		return
	}
	size := cs.requestedBottomHeight(r.H)
	if r.H > 1 {
		size = cs.constrainedBottomHeight(r.H, cs.constrainedBottomHeight(r.H, size)+delta)
	} else {
		size += delta
	}
	cs.BottomH = max(size, 1)
}

func (cs *ContentSplitWidget) Render(surface Surface) {
	w, h := surface.Size()
	r := cs.GetRect()
	if w <= 0 || h <= 0 {
		cs.InvalidatePointerInteraction()
		return
	}

	if !cs.bottomShown() {
		widgets.InvalidatePointerInteraction(cs.Bottom)
		if cs.capturedChild == cs.Bottom {
			cs.capturedChild = nil
		}
		if cs.Top != nil && w > 0 && h > 0 {
			cs.Top.SetRect(Rect{X: r.X, Y: r.Y, W: r.W, H: r.H})
			cs.Top.Render(surface)
		} else {
			widgets.InvalidatePointerInteraction(cs.Top)
		}
		return
	}

	b := term.SingleBorderSet()
	if cs.Borders != nil {
		b = *cs.Borders
	}
	bs := term.StyleBorder
	registerDivider(surface, cs)

	if cs.Position == SplitRight {
		cs.renderRight(surface, r, w, h, b, bs)
		return
	}

	bottomRect := cs.shownBottomRect(Rect{X: r.X, Y: r.Y, W: w, H: h})
	bottomH := bottomRect.H
	divY := h - bottomH - 1
	topH := divY
	if cs.HideBottomDivider {
		topH++
	}

	// Top content
	if cs.Top != nil && topH > 0 {
		cs.Top.SetRect(Rect{X: r.X, Y: r.Y, W: r.W, H: topH})
		topSurface := surface.Sub(Rect{X: 0, Y: 0, W: w, H: topH})
		cs.Top.Render(topSurface)
	} else {
		widgets.InvalidatePointerInteraction(cs.Top)
		if cs.capturedChild == cs.Top {
			cs.capturedChild = nil
		}
	}

	// Horizontal divider
	if !cs.HideBottomDivider {
		for x := 0; x < w; x++ {
			surface.SetCell(x, divY, term.Cell{Ch: b.Horizontal, Style: bs})
		}
	}

	// Bottom content
	bottomContentH := bottomH
	if cs.Bottom != nil && bottomContentH > 0 {
		cs.Bottom.SetRect(bottomRect)
		bottomSurface := surface.Sub(Rect{X: 0, Y: divY + 1, W: w, H: bottomContentH})
		cs.Bottom.Render(bottomSurface)
		cs.bottomDividerOffset = 0
		if cs.HideBottomDivider {
			if provider, ok := cs.Bottom.(topBorderProvider); ok {
				cs.bottomDividerOffset, _ = provider.TopBorder()
			}
		}
	} else {
		widgets.InvalidatePointerInteraction(cs.Bottom)
		if cs.capturedChild == cs.Bottom {
			cs.capturedChild = nil
		}
	}
}

func (cs *ContentSplitWidget) renderRight(surface Surface, r Rect, w, h int, b term.BorderSet, bs term.Style) {
	bottomRect := cs.shownBottomRect(Rect{X: r.X, Y: r.Y, W: w, H: h})
	rightW := bottomRect.W
	divX := w - rightW - 1
	topW := divX

	if cs.Top != nil && topW > 0 {
		cs.Top.SetRect(Rect{X: r.X, Y: r.Y, W: topW, H: r.H})
		cs.Top.Render(surface.Sub(Rect{X: 0, Y: 0, W: topW, H: h}))
	} else {
		widgets.InvalidatePointerInteraction(cs.Top)
		if cs.capturedChild == cs.Top {
			cs.capturedChild = nil
		}
	}

	startY := 0
	if !cs.FullHeightRight {
		surface.SetCell(divX, 0, term.Cell{Ch: b.TopLeft, Style: bs})
		for x := divX + 1; x < w; x++ {
			surface.SetCell(x, 0, term.Cell{Ch: b.Horizontal, Style: bs})
		}
		startY = 1
	}
	for y := startY; y < h; y++ {
		surface.SetCell(divX, y, term.Cell{Ch: b.Vertical, Style: bs})
	}

	if cs.Bottom != nil && rightW > 0 && bottomRect.H > 0 {
		cs.Bottom.SetRect(bottomRect)
		cs.Bottom.Render(surface.Sub(Rect{X: divX + 1, Y: bottomRect.Y - r.Y, W: rightW, H: bottomRect.H}))
		if divider, ok := cs.Bottom.(dividerYProvider); ok {
			y := divider.DividerScreenY() - r.Y
			if y >= 0 && y < h {
				surface.SetCell(divX, y, term.Cell{Ch: b.LeftTee, Style: bs})
			}
		}
	} else {
		widgets.InvalidatePointerInteraction(cs.Bottom)
		if cs.capturedChild == cs.Bottom {
			cs.capturedChild = nil
		}
	}
}

func (cs *ContentSplitWidget) HandleEvent(ev tcell.Event) EventResult {
	mev, ok := ev.(*tcell.EventMouse)
	if !ok {
		return EventIgnored
	}

	r := cs.GetRect()
	mx, my := mev.Position()
	btn := mev.Buttons()
	pressed := btn&tcell.Button1 != 0
	freshClick := pressed && !cs.wasPressed
	cs.wasPressed = pressed

	if cs.dragging {
		cs.reveal.stop()
		if pressed {
			var size int
			if cs.Position == SplitRight {
				size = cs.constrainedRightWidth(r.W, r.X+r.W-mx-1)
			} else {
				offset := -1
				if cs.HideBottomDivider {
					offset = cs.dragOffset
				}
				size = cs.constrainedBottomHeight(r.H, r.Y+r.H-my+offset)
			}
			cs.BottomRatio = 0
			if cs.OnResize != nil {
				cs.OnResize(size)
			}
			return EventCaptured
		}
		cs.endDrag()
		return EventIgnored
	}

	if cs.capturedChild != nil {
		if btn == tcell.ButtonNone {
			cs.capturedChild.HandleEvent(ev)
			cs.capturedChild = nil
			return EventConsumed
		}
		result := cs.capturedChild.HandleEvent(ev)
		if result == EventCaptured {
			return EventCaptured
		}
		return EventConsumed
	}

	shown := cs.shownBottomRect(r)
	if cs.bottomShown() && cs.Position == SplitRight {
		divX := shown.X - 1

		if mx == divX {
			if freshClick && cs.OverDivider(mx, my) {
				cs.dragging = true
				return EventCaptured
			}
			return EventIgnored
		}

		if mx > divX && cs.Bottom != nil {
			result := cs.Bottom.HandleEvent(ev)
			if result == EventCaptured {
				cs.capturedChild = cs.Bottom
				if cs.OnBottomClick != nil {
					cs.OnBottomClick()
				}
				return EventCaptured
			}
			if result == EventConsumed && btn&tcell.Button1 != 0 && cs.OnBottomClick != nil {
				cs.OnBottomClick()
			}
			return result
		}
	} else if cs.bottomShown() {
		divY := shown.Y - 1
		if freshClick && cs.HideBottomDivider && cs.OverDivider(mx, my) {
			cs.dragging = true
			cs.dragOffset = my - shown.Y
			return EventCaptured
		}

		// r.W-1: exclude last column to avoid colliding with editor scrollbar
		// For divY+1 (tab bar row), let the bottom panel handle clicks first
		if freshClick && my == divY+1 && mx < r.X+r.W-1 && cs.Bottom != nil && !cs.HideBottomDivider {
			result := cs.Bottom.HandleEvent(ev)
			if result == EventCaptured {
				cs.capturedChild = cs.Bottom
				if cs.OnBottomClick != nil {
					cs.OnBottomClick()
				}
				return EventCaptured
			}
			if result == EventConsumed {
				if btn&tcell.Button1 != 0 && cs.OnBottomClick != nil {
					cs.OnBottomClick()
				}
				return EventConsumed
			}
			cs.dragging = true
			return EventCaptured
		}

		if freshClick && my == divY && mx < r.X+r.W-1 && !cs.HideBottomDivider {
			cs.dragging = true
			return EventCaptured
		}

		if my > divY && cs.Bottom != nil {
			result := cs.Bottom.HandleEvent(ev)
			if result == EventCaptured {
				cs.capturedChild = cs.Bottom
				if cs.OnBottomClick != nil {
					cs.OnBottomClick()
				}
				return EventCaptured
			}
			if result == EventConsumed && btn&tcell.Button1 != 0 && cs.OnBottomClick != nil {
				cs.OnBottomClick()
			}
			return result
		}
	} else if cs.Position != SplitRight {
		// The bottom edge opens a bottom-docked panel. A right-docked panel
		// has no bottom edge, and starting the drag anyway opened it from
		// the right, sized by the drag's x position (#1068).
		if freshClick && my == r.Y+r.H {
			cs.dragging = true
			return EventCaptured
		}
	}

	if cs.Top != nil {
		result := cs.Top.HandleEvent(ev)
		if result == EventCaptured {
			cs.capturedChild = cs.Top
			if cs.OnTopClick != nil {
				cs.OnTopClick()
			}
			return EventCaptured
		}
		if result == EventConsumed && btn&tcell.Button1 != 0 && cs.OnTopClick != nil {
			cs.OnTopClick()
		}
		return result
	}

	return EventIgnored
}

// OverDivider reports whether the pointer is on the panel's divider: a row
// when the panel is docked at the bottom, a column when it is docked right.
func (cs *ContentSplitWidget) OverDivider(mx, my int) bool {
	if !cs.bottomShown() {
		return false
	}
	if cs.DividerHitTest != nil {
		return cs.DividerHitTest(mx, my)
	}
	r := cs.GetRect()
	if cs.Position == SplitRight {
		if my < r.Y || my >= r.Y+r.H {
			return false
		}
		return mx == cs.DividerScreenX()
	}
	if mx < r.X || mx >= r.X+r.W-1 {
		return false
	}
	return my == cs.DividerScreenY()
}

// ResizeShape is the pointer shape for dragging the divider.
func (cs *ContentSplitWidget) ResizeShape() string {
	if cs.Position == SplitRight {
		return term.PointerEWResize
	}
	return term.PointerNSResize
}

func (cs *ContentSplitWidget) Dragging() bool { return cs.dragging }

func (cs *ContentSplitWidget) DividerScreenY() int {
	if !cs.bottomShown() || cs.Position == SplitRight {
		return -1
	}
	y := cs.shownBottomRect(cs.GetRect()).Y
	if cs.HideBottomDivider {
		return y + cs.bottomDividerOffset
	}
	return y - 1
}

func (cs *ContentSplitWidget) DividerScreenX() int {
	if !cs.bottomShown() || cs.Position != SplitRight {
		return -1
	}
	return cs.shownBottomRect(cs.GetRect()).X - 1
}

func (cs *ContentSplitWidget) BorderJunctions() borderJunctions {
	junctions := borderJunctions{BottomX: [4]int{-1, -1, -1, -1}, RightY: [4]int{-1, -1, -1, -1}}
	if !cs.bottomShown() {
		if provider, ok := cs.Top.(borderJunctionProvider); ok {
			return provider.BorderJunctions()
		}
		if divider, ok := cs.Top.(dividerXProvider); ok {
			junctions.BottomX[0] = divider.DividerScreenX()
		}
		return junctions
	}
	if cs.Position == SplitRight {
		junctions.BottomX[0] = cs.DividerScreenX()
		if divider, ok := cs.Top.(dividerXProvider); ok {
			junctions.BottomX[1] = divider.DividerScreenX()
		}
		if divider, ok := cs.Bottom.(dividerYProvider); ok {
			junctions.RightY[0] = divider.DividerScreenY()
		}
	}
	if divider, ok := cs.Bottom.(dividerXProvider); ok {
		x := divider.DividerScreenX()
		if junctions.BottomX[0] < 0 {
			junctions.BottomX[0] = x
		} else {
			junctions.BottomX[1] = x
		}
	}
	return junctions
}

func (cs *ContentSplitWidget) TopContentHeight() int {
	r := cs.GetRect()
	if r.W <= 0 || r.H <= 0 {
		return 0
	}
	if !cs.bottomShown() || cs.Position == SplitRight {
		return r.H
	}
	height := cs.shownBottomRect(r).Y - r.Y
	if !cs.HideBottomDivider {
		height--
	}
	return max(height, 0)
}

func (cs *ContentSplitWidget) endDrag() {
	if !cs.dragging {
		return
	}
	cs.dragging = false
	if cs.OnResizeEnd != nil {
		cs.OnResizeEnd()
	}
}

func (cs *ContentSplitWidget) CancelPointerCapture() bool {
	canceled := cs.dragging || cs.capturedChild != nil
	cs.endDrag()
	cs.wasPressed = false
	cs.capturedChild = nil
	cs.cancelingPointerCapture = true
	for _, child := range []Widget{cs.Top, cs.Bottom} {
		if child == nil {
			continue
		}
		canceled = widgets.CancelPointerCapture(child) || canceled
	}
	cs.cancelingPointerCapture = false
	if canceled && cs.pointerCaptureInvalidated != nil {
		cs.pointerCaptureInvalidated()
	}
	return canceled
}

func (cs *ContentSplitWidget) InvalidatePointerInteraction() bool {
	invalidated := cs.dragging || cs.capturedChild != nil
	cs.endDrag()
	cs.wasPressed = false
	cs.capturedChild = nil
	cs.cancelingPointerCapture = true
	invalidated = widgets.InvalidatePointerInteraction(cs.Top) || invalidated
	invalidated = widgets.InvalidatePointerInteraction(cs.Bottom) || invalidated
	cs.cancelingPointerCapture = false
	if invalidated && cs.pointerCaptureInvalidated != nil {
		cs.pointerCaptureInvalidated()
	}
	return invalidated
}

func (cs *ContentSplitWidget) SetPointerCaptureInvalidated(invalidated func()) {
	cs.pointerCaptureInvalidated = invalidated
	for _, child := range []Widget{cs.Top, cs.Bottom} {
		capturedChild := child
		widgets.SetPointerCaptureInvalidated(child, func() {
			if cs.capturedChild != capturedChild {
				return
			}
			cs.capturedChild = nil
			cs.wasPressed = false
			if !cs.cancelingPointerCapture && cs.pointerCaptureInvalidated != nil {
				cs.pointerCaptureInvalidated()
			}
		})
	}
}

func (cs *ContentSplitWidget) OwnsPointerCapture() bool {
	if cs.dragging {
		return true
	}
	if cs.capturedChild != nil {
		owner, ok := cs.capturedChild.(widgets.PointerCaptureOwner)
		if !ok || owner.OwnsPointerCapture() {
			return true
		}
		cs.capturedChild = nil
		cs.wasPressed = false
	}
	for _, child := range []Widget{cs.Top, cs.Bottom} {
		if owner, ok := child.(widgets.PointerCaptureOwner); ok && owner.OwnsPointerCapture() {
			return true
		}
	}
	return false
}
