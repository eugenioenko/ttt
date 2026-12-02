package ui

import (
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
	"log/slog"

	"github.com/gdamore/tcell/v3"
)

const DefaultSidebarWidth = 30

// MinSidebarWidth is the minimum width below which the sidebar resets to
// DefaultSidebarWidth when toggled back on. This prevents the sidebar from
// reopening at an unusably small width after being dragged nearly closed.
const MinSidebarWidth = 15

const SidebarTransitionDuration = 150 * time.Millisecond

// closingRenderer draws a left panel that is already hidden while the split
// animates it closed.
type closingRenderer interface {
	RenderClosing(surface Surface)
}

type topBorderProvider interface {
	TopBorder() (offset int, corner bool)
}

type leftTopBorderProvider interface {
	LeftTopBorder() (offset int, corner bool)
}

type SplitPanelWidget struct {
	BaseWidget
	Left                      Widget
	Right                     Widget
	DividerPos                int
	Borders                   *term.BorderSet
	ShowLeft                  bool
	RightBorderStartY         int
	OnResize                  func(width int)
	OnResizeEnd               func()
	OnLeftClick               func()
	OnRightClick              func()
	dragging                  bool
	wasPressed                bool
	capturedChild             Widget
	pointerCaptureInvalidated func()
	cancelingPointerCapture   bool
	leftTransition            widgets.Transition
	// animDivX is the divider column drawn by the last Render while the left
	// panel slides, 0 otherwise; hit testing reads it so clicks match the frame.
	animDivX int
}

func NewSplitPanelWidget() *SplitPanelWidget {
	return &SplitPanelWidget{
		DividerPos: DefaultSidebarWidth,
		ShowLeft:   true,
	}
}

func (s *SplitPanelWidget) Focusable() bool { return false }

func (s *SplitPanelWidget) Render(surface Surface) {
	w, h := surface.Size()
	if w < 4 || h < 3 {
		s.InvalidatePointerInteraction()
		return
	}

	b := term.SingleBorderSet()
	if s.Borders != nil {
		b = *s.Borders
	}
	bs := term.StyleBorder
	r := s.GetRect()
	registerDivider(surface, s)

	s.animDivX = 0
	if v, ok := s.leftTransition.Value(); ok {
		s.animDivX = max(v, 1)
	}
	closing := !s.ShowLeft && s.animDivX > 1
	if !s.ShowLeft || closing {
		widgets.InvalidatePointerInteraction(s.Left)
		if s.capturedChild == s.Left {
			s.capturedChild = nil
		}
	}
	if (!s.ShowLeft && !closing) || s.animDivX == 1 {
		s.renderSinglePanel(surface, w, h, b, bs)
		return
	}

	divX := s.clampedDividerX(w)

	// Top border — left side only: ┌───┐
	surface.SetCell(0, 0, term.Cell{Ch: b.TopLeft, Style: bs})
	for x := 1; x < divX; x++ {
		surface.SetCell(x, 0, term.Cell{Ch: b.Horizontal, Style: bs})
	}
	surface.SetCell(divX, 0, term.Cell{Ch: b.TopRight, Style: bs})

	// Bottom border — full width: └───┴───┘
	surface.SetCell(0, h-1, term.Cell{Ch: b.BottomLeft, Style: bs})
	for x := 1; x < divX; x++ {
		surface.SetCell(x, h-1, term.Cell{Ch: b.Horizontal, Style: bs})
	}
	surface.SetCell(divX, h-1, term.Cell{Ch: b.BottomTee, Style: bs})
	for x := divX + 1; x < w-1; x++ {
		surface.SetCell(x, h-1, term.Cell{Ch: b.Horizontal, Style: bs})
	}
	surface.SetCell(w-1, h-1, term.Cell{Ch: b.BottomRight, Style: bs})

	// Left border
	for y := 1; y < h-1; y++ {
		surface.SetCell(0, y, term.Cell{Ch: b.Vertical, Style: bs})
	}

	// Divider
	for y := 1; y < h-1; y++ {
		surface.SetCell(divX, y, term.Cell{Ch: b.Vertical, Style: bs})
	}

	// Left content — inside left border, below top border, above bottom border
	leftW := divX - 1
	leftH := h - 2
	if closing {
		if left, ok := s.Left.(closingRenderer); ok && leftW > 0 && leftH > 0 {
			s.Left.SetRect(Rect{X: r.X + 1, Y: r.Y + 1, W: leftW, H: leftH})
			left.RenderClosing(surface.Sub(Rect{X: 1, Y: 1, W: leftW, H: leftH}))
		}
	} else if s.Left != nil && leftW > 0 && leftH > 0 {
		s.Left.SetRect(Rect{X: r.X + 1, Y: r.Y + 1, W: leftW, H: leftH})
		leftSurface := surface.Sub(Rect{X: 1, Y: 1, W: leftW, H: leftH})
		s.Left.Render(leftSurface)
	} else {
		widgets.InvalidatePointerInteraction(s.Left)
	}

	// Right content — right of divider, full height (no top border), above bottom border
	rightX := divX + 1
	rightW := w - 1 - rightX
	rightH := h - 1
	if s.Right != nil && rightW > 0 && rightH > 0 {
		s.Right.SetRect(Rect{X: r.X + rightX, Y: r.Y, W: rightW, H: rightH})
		rightSurface := surface.Sub(Rect{X: rightX, Y: 0, W: rightW, H: rightH})
		s.Right.Render(rightSurface)
		s.renderBottomJunction(surface, r.X, w, h, b, bs)
	} else {
		widgets.InvalidatePointerInteraction(s.Right)
	}

	// Right border — starts at RightBorderStartY to skip tab bar area
	if leftStart, corner := s.leftBorder(); corner && leftStart == 0 {
		surface.SetCell(divX, 0, term.Cell{Ch: b.TopTee, Style: bs})
	} else if corner && leftStart > 0 && leftStart < h-1 {
		surface.SetCell(divX, leftStart, term.Cell{Ch: b.LeftTee, Style: bs})
	}
	rbStart, corner := s.rightBorder()
	if corner && rbStart == 0 {
		surface.SetCell(w-1, 0, term.Cell{Ch: b.TopRight, Style: bs})
		rbStart = 1
	} else if corner && rbStart > 0 && rbStart < h-1 {
		surface.SetCell(w-1, rbStart, term.Cell{Ch: b.TopRight, Style: bs})
		rbStart++
	}
	for y := rbStart; y < h-1; y++ {
		surface.SetCell(w-1, y, term.Cell{Ch: b.Vertical, Style: bs})
	}
	s.renderRightBorderJunction(surface, r, w, h, b, bs)
}

func (s *SplitPanelWidget) renderSinglePanel(surface Surface, w, h int, b term.BorderSet, bs term.Style) {
	r := s.GetRect()

	// Bottom border
	surface.SetCell(0, h-1, term.Cell{Ch: b.BottomLeft, Style: bs})
	for x := 1; x < w-1; x++ {
		surface.SetCell(x, h-1, term.Cell{Ch: b.Horizontal, Style: bs})
	}
	surface.SetCell(w-1, h-1, term.Cell{Ch: b.BottomRight, Style: bs})

	// Content — no top border, inside side borders, above bottom border
	cw := w - 2
	ch := h - 1
	if s.Right != nil && cw > 0 && ch > 0 {
		s.Right.SetRect(Rect{X: r.X + 1, Y: r.Y, W: cw, H: ch})
		sub := surface.Sub(Rect{X: 1, Y: 0, W: cw, H: ch})
		s.Right.Render(sub)
		s.renderBottomJunction(surface, r.X, w, h, b, bs)
	}

	leftStart, leftCorner := s.leftBorder()
	renderSideBorder(surface, 0, h, leftStart, leftCorner, b.TopLeft, b, bs)
	rightStart, rightCorner := s.rightBorder()
	renderSideBorder(surface, w-1, h, rightStart, rightCorner, b.TopRight, b, bs)
	s.renderRightBorderJunction(surface, r, w, h, b, bs)
}

func renderSideBorder(surface Surface, x, h, start int, corner bool, top rune, b term.BorderSet, bs term.Style) {
	if corner && start >= 0 && start < h-1 {
		surface.SetCell(x, start, term.Cell{Ch: top, Style: bs})
		start++
	}
	for y := start; y < h-1; y++ {
		surface.SetCell(x, y, term.Cell{Ch: b.Vertical, Style: bs})
	}
}

func (s *SplitPanelWidget) rightBorder() (int, bool) {
	if provider, ok := s.Right.(topBorderProvider); ok {
		return provider.TopBorder()
	}
	return s.RightBorderStartY, true
}

func (s *SplitPanelWidget) leftBorder() (int, bool) {
	if provider, ok := s.Right.(leftTopBorderProvider); ok {
		return provider.LeftTopBorder()
	}
	return s.rightBorder()
}

func (s *SplitPanelWidget) renderBottomJunction(surface Surface, screenX, w, h int, b term.BorderSet, bs term.Style) {
	if provider, ok := s.Right.(borderJunctionProvider); ok {
		junctions := provider.BorderJunctions()
		for _, junctionX := range junctions.BottomX {
			x := junctionX - screenX
			if x > 0 && x < w-1 {
				surface.SetCell(x, h-1, term.Cell{Ch: b.BottomTee, Style: bs})
			}
		}
	}
}

func (s *SplitPanelWidget) renderRightBorderJunction(surface Surface, r Rect, w, h int, b term.BorderSet, bs term.Style) {
	provider, ok := s.Right.(borderJunctionProvider)
	if !ok {
		return
	}
	for _, screenY := range provider.BorderJunctions().RightY {
		y := screenY - r.Y
		if y >= 0 && y < h-1 {
			surface.SetCell(w-1, y, term.Cell{Ch: b.RightTee, Style: bs})
		}
	}
}

func (s *SplitPanelWidget) HandleEvent(ev tcell.Event) EventResult {
	mev, ok := ev.(*tcell.EventMouse)
	if !ok {
		return EventIgnored
	}

	r := s.GetRect()
	mx, my := mev.Position()
	btn := mev.Buttons()
	pressed := btn&tcell.Button1 != 0
	freshClick := pressed && !s.wasPressed
	s.wasPressed = pressed
	inBounds := my >= r.Y && my < r.Y+r.H && mx >= r.X && mx < r.X+r.W

	if s.dragging {
		if pressed {
			if s.OnResize != nil {
				newWidth := mx - r.X - 1
				s.OnResize(newWidth)
			}
			return EventCaptured
		}
		s.endDrag()
		return EventIgnored
	}

	if s.capturedChild != nil {
		if btn == tcell.ButtonNone {
			s.capturedChild.HandleEvent(ev)
			s.capturedChild = nil
			return EventConsumed
		}
		result := s.capturedChild.HandleEvent(ev)
		if result == EventCaptured {
			return EventCaptured
		}
		return EventConsumed
	}

	if !inBounds {
		return EventIgnored
	}

	isClick := pressed
	if s.closingHit(mx, my) {
		return EventConsumed
	}

	if s.leftDrawn() {
		divX := s.DividerScreenX()
		slog.Debug("splitPanel", "action", "route", "mx", mx, "divX", divX, "showLeft", true)
		if freshClick && mx == divX && s.OnResize != nil {
			s.startDrag()
			return EventCaptured
		}
		if mx < divX {
			if s.Left != nil {
				result := s.Left.HandleEvent(ev)
				slog.Debug("splitPanel", "action", "leftChild", "result", result)
				if result == EventCaptured {
					s.capturedChild = s.Left
					if s.OnLeftClick != nil {
						s.OnLeftClick()
					}
					return EventCaptured
				}
				if result == EventConsumed && isClick && s.OnLeftClick != nil {
					s.OnLeftClick()
				}
				return result
			}
		} else {
			if s.Right != nil {
				result := s.Right.HandleEvent(ev)
				slog.Debug("splitPanel", "action", "rightChild", "result", result)
				if result == EventCaptured {
					s.capturedChild = s.Right
					if s.OnRightClick != nil {
						s.OnRightClick()
					}
					return EventCaptured
				}
				if result == EventConsumed && isClick && s.OnRightClick != nil {
					s.OnRightClick()
				}
				return result
			}
		}
	} else {
		if freshClick && mx == r.X {
			s.startDrag()
			return EventCaptured
		}
		if s.Right != nil {
			result := s.Right.HandleEvent(ev)
			if result == EventCaptured {
				s.capturedChild = s.Right
				if s.OnRightClick != nil {
					s.OnRightClick()
				}
				return EventCaptured
			}
			if result == EventConsumed && isClick && s.OnRightClick != nil {
				s.OnRightClick()
			}
			return result
		}
	}

	return EventIgnored
}

// clampedDividerX mirrors the divider clamp applied in Render, so hit
// testing lines up with what's actually drawn when a restored DividerPos
// exceeds the viewport.
func (s *SplitPanelWidget) clampedDividerX(w int) int {
	if s.animDivX > 1 {
		return min(s.animDivX, max(w-3, 2))
	}
	return s.settledDividerX(w)
}

func (s *SplitPanelWidget) settledDividerX(w int) int {
	divX := s.DividerPos + 1
	if divX < 2 {
		divX = 2
	}
	if divX >= w-2 {
		divX = w - 3
	}
	return divX
}

func (s *SplitPanelWidget) OverDivider(mx, my int) bool {
	r := s.GetRect()
	if my < r.Y || my >= r.Y+r.H {
		return false
	}
	if !s.leftDrawn() {
		return mx == r.X
	}
	divX := s.DividerScreenX()
	return mx == divX
}

func (s *SplitPanelWidget) Dragging() bool { return s.dragging }

// AnimateLeft slides the left panel from where it is drawn now to the state
// ShowLeft was just set to. Call it after changing ShowLeft.
func (s *SplitPanelWidget) AnimateLeft() {
	w := s.GetRect().W
	if w < 4 {
		return
	}
	open := s.settledDividerX(w)
	from, to := 1, open
	if !s.ShowLeft {
		from, to = open, 1
	}
	if s.animDivX > 0 {
		from = s.animDivX
	}
	s.leftTransition.Start(from, to, SidebarTransitionDuration)
}

// StopSlide ends a slide where it stands, so a drag or resize shows its
// size at once instead of after the slide.
func (s *SplitPanelWidget) StopSlide() {
	s.leftTransition.Stop()
	s.animDivX = 0
}

func (s *SplitPanelWidget) startDrag() {
	s.dragging = true
	s.StopSlide()
}

// closingHit reports whether the pointer is over a sidebar that is sliding
// closed. That sidebar is already hidden and takes no input, and the right
// side must not receive points outside its own rectangle.
func (s *SplitPanelWidget) closingHit(mx, my int) bool {
	r := s.GetRect()
	return !s.ShowLeft && s.animDivX > 1 && r.Contains(mx, my) && mx <= r.X+s.animDivX
}

// leftDrawn reports whether the last frame drew the shown sidebar. The first
// frame of an opening slide draws it collapsed, and input must follow that
// frame, not the settled divider.
func (s *SplitPanelWidget) leftDrawn() bool {
	return s.ShowLeft && s.animDivX != 1
}

// Animating reports whether the last frame drew the left panel mid-slide.
func (s *SplitPanelWidget) Animating() bool { return s.animDivX > 0 }

func (s *SplitPanelWidget) DividerScreenX() int {
	r := s.GetRect()
	return r.X + s.clampedDividerX(r.W)
}

func (s *SplitPanelWidget) endDrag() {
	if !s.dragging {
		return
	}
	s.dragging = false
	if s.OnResizeEnd != nil {
		s.OnResizeEnd()
	}
}

func (s *SplitPanelWidget) CancelPointerCapture() bool {
	canceled := s.dragging || s.capturedChild != nil
	s.endDrag()
	s.wasPressed = false
	s.capturedChild = nil
	s.cancelingPointerCapture = true
	for _, child := range []Widget{s.Left, s.Right} {
		if child == nil {
			continue
		}
		canceled = widgets.CancelPointerCapture(child) || canceled
	}
	s.cancelingPointerCapture = false
	if canceled && s.pointerCaptureInvalidated != nil {
		s.pointerCaptureInvalidated()
	}
	return canceled
}

func (s *SplitPanelWidget) InvalidatePointerInteraction() bool {
	invalidated := s.dragging || s.capturedChild != nil
	s.endDrag()
	s.wasPressed = false
	s.capturedChild = nil
	s.cancelingPointerCapture = true
	invalidated = widgets.InvalidatePointerInteraction(s.Left) || invalidated
	invalidated = widgets.InvalidatePointerInteraction(s.Right) || invalidated
	s.cancelingPointerCapture = false
	if invalidated && s.pointerCaptureInvalidated != nil {
		s.pointerCaptureInvalidated()
	}
	return invalidated
}

func (s *SplitPanelWidget) SetPointerCaptureInvalidated(invalidated func()) {
	s.pointerCaptureInvalidated = invalidated
	for _, child := range []Widget{s.Left, s.Right} {
		capturedChild := child
		widgets.SetPointerCaptureInvalidated(child, func() {
			if s.capturedChild != capturedChild {
				return
			}
			s.capturedChild = nil
			s.wasPressed = false
			if !s.cancelingPointerCapture && s.pointerCaptureInvalidated != nil {
				s.pointerCaptureInvalidated()
			}
		})
	}
}

func (s *SplitPanelWidget) OwnsPointerCapture() bool {
	if s.dragging {
		return true
	}
	if s.capturedChild != nil {
		owner, ok := s.capturedChild.(widgets.PointerCaptureOwner)
		if !ok || owner.OwnsPointerCapture() {
			return true
		}
		s.capturedChild = nil
		s.wasPressed = false
	}
	for _, child := range []Widget{s.Left, s.Right} {
		if owner, ok := child.(widgets.PointerCaptureOwner); ok && owner.OwnsPointerCapture() {
			return true
		}
	}
	return false
}
