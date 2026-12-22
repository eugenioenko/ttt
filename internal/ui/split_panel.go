package ui

import (
	"time"

	"github.com/eugenioenko/ttt/v2/internal/anim"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"log/slog"

	"github.com/gdamore/tcell/v3"
)

const DefaultSidebarWidth = 30

// MinSidebarWidth is the minimum width below which the sidebar resets to
// DefaultSidebarWidth when toggled back on. This prevents the sidebar from
// reopening at an unusably small width after being dragged nearly closed.
const MinSidebarWidth = 15

type topBorderProvider interface {
	TopBorder() (offset int, corner bool)
}

type leftTopBorderProvider interface {
	LeftTopBorder() (offset int, corner bool)
}

type SplitPanelWidget struct {
	BaseWidget
	Left       Widget
	Right      Widget
	DividerPos int
	Borders    *term.BorderSet
	// ShowLeft is the state the sidebar is in or heading to; while it
	// animates, leftShown and dividerPos say what is drawn.
	ShowLeft bool
	// SidebarRight puts the Left child (the sidebar) on the right side of
	// the divider. Left and Right still name the sidebar and the editor.
	SidebarRight              bool
	Anim                      *anim.Engine
	reveal                    panelReveal
	RightBorderStartY         int
	OnResize                  func(width int)
	OnResizeEnd               func()
	OnLeftClick               func()
	OnRightClick              func()
	dragging                  bool
	wasPressed                bool
	buttonHeld                bool
	pressChild                Widget
	capturedChild             Widget
	pointerCaptureInvalidated func()
	cancelingPointerCapture   bool
}

func NewSplitPanelWidget() *SplitPanelWidget {
	return &SplitPanelWidget{
		DividerPos: DefaultSidebarWidth,
		ShowLeft:   true,
	}
}

func (s *SplitPanelWidget) Focusable() bool { return false }

// AnimateLeft shows or hides the left panel, sliding it when Anim is enabled.
func (s *SplitPanelWidget) AnimateLeft(show bool, duration time.Duration) {
	s.reveal.start(s.Anim, s.leftShown(), show, duration)
	s.ShowLeft = show
}

// StopAnimation jumps a running slide to its end, as a drag must.
func (s *SplitPanelWidget) StopAnimation() { s.reveal.stop() }

func (s *SplitPanelWidget) Animating() bool {
	_, ok := s.reveal.progress()
	return ok
}

func (s *SplitPanelWidget) dividerPos() int {
	if p, ok := s.reveal.progress(); ok {
		return revealSize(p, s.DividerPos)
	}
	return s.DividerPos
}

func (s *SplitPanelWidget) leftShown() bool {
	if _, ok := s.reveal.progress(); ok {
		return s.dividerPos() >= 1
	}
	return s.ShowLeft
}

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

	if !s.leftShown() {
		widgets.InvalidatePointerInteraction(s.Left)
		if s.capturedChild == s.Left {
			s.capturedChild = nil
		}
		s.renderSinglePanel(surface, w, h, b, bs)
		return
	}

	divX := s.clampedDividerX(w)

	// Top border — over the sidebar side only: ┌───┐
	if s.SidebarRight {
		surface.SetCell(divX, 0, term.Cell{Ch: b.TopLeft, Style: bs})
		for x := divX + 1; x < w-1; x++ {
			surface.SetCell(x, 0, term.Cell{Ch: b.Horizontal, Style: bs})
		}
		surface.SetCell(w-1, 0, term.Cell{Ch: b.TopRight, Style: bs})
	} else {
		surface.SetCell(0, 0, term.Cell{Ch: b.TopLeft, Style: bs})
		for x := 1; x < divX; x++ {
			surface.SetCell(x, 0, term.Cell{Ch: b.Horizontal, Style: bs})
		}
		surface.SetCell(divX, 0, term.Cell{Ch: b.TopRight, Style: bs})
	}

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

	// Divider
	for y := 1; y < h-1; y++ {
		surface.SetCell(divX, y, term.Cell{Ch: b.Vertical, Style: bs})
	}

	if s.SidebarRight {
		// Right border — sidebar side
		for y := 1; y < h-1; y++ {
			surface.SetCell(w-1, y, term.Cell{Ch: b.Vertical, Style: bs})
		}
		// Left border — editor side, joins the tab bar baseline
		lbStart, corner := s.leftBorder()
		if corner && lbStart == 0 {
			surface.SetCell(0, 0, term.Cell{Ch: b.TopLeft, Style: bs})
			lbStart = 1
		} else if corner && lbStart > 0 && lbStart < h-1 {
			surface.SetCell(0, lbStart, term.Cell{Ch: b.TopLeft, Style: bs})
			lbStart++
		}
		for y := lbStart; y < h-1; y++ {
			surface.SetCell(0, y, term.Cell{Ch: b.Vertical, Style: bs})
		}
		// Divider junction with the editor tab bar baseline
		rbStart, corner := s.rightBorder()
		if corner && rbStart == 0 {
			surface.SetCell(divX, 0, term.Cell{Ch: b.TopTee, Style: bs})
		} else if corner && rbStart > 0 && rbStart < h-1 {
			surface.SetCell(divX, rbStart, term.Cell{Ch: b.RightTee, Style: bs})
		}

		// Sidebar (Left child) on the right, inside its borders.
		sidebarX := divX + 1
		sidebarW := w - 1 - sidebarX
		sidebarH := h - 2
		if s.Left != nil && sidebarW > 0 && sidebarH > 0 {
			s.Left.SetRect(Rect{X: r.X + sidebarX, Y: r.Y + 1, W: sidebarW, H: sidebarH})
			leftSurface := surface.Sub(Rect{X: sidebarX, Y: 1, W: sidebarW, H: sidebarH})
			s.Left.Render(leftSurface)
		} else {
			widgets.InvalidatePointerInteraction(s.Left)
		}

		// Editor (Right child) on the left, full height (no top border).
		editorX := 1
		editorW := divX - 1
		editorH := h - 1
		if s.Right != nil && editorW > 0 && editorH > 0 {
			s.Right.SetRect(Rect{X: r.X + editorX, Y: r.Y, W: editorW, H: editorH})
			rightSurface := surface.Sub(Rect{X: editorX, Y: 0, W: editorW, H: editorH})
			s.Right.Render(rightSurface)
			s.renderBottomJunction(surface, r.X, w, h, b, bs)
		} else {
			widgets.InvalidatePointerInteraction(s.Right)
		}
		s.renderRightBorderJunction(surface, r, w, h, b, bs)
		return
	}

	// Left border — sidebar side
	for y := 1; y < h-1; y++ {
		surface.SetCell(0, y, term.Cell{Ch: b.Vertical, Style: bs})
	}

	// Left content — inside left border, below top border, above bottom border
	leftW := divX - 1
	leftH := h - 2
	if s.Left != nil && leftW > 0 && leftH > 0 {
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
	x := w - 1
	if s.SidebarRight && s.leftShown() {
		x = s.clampedDividerX(w)
	}
	for _, screenY := range provider.BorderJunctions().RightY {
		y := screenY - r.Y
		if y >= 0 && y < h-1 {
			surface.SetCell(x, y, term.Cell{Ch: b.RightTee, Style: bs})
		}
	}
}

func (s *SplitPanelWidget) resizeAt(mx int) {
	s.reveal.stop()
	if s.OnResize == nil {
		return
	}
	r := s.GetRect()
	width := mx - r.X - 1
	if s.SidebarRight {
		width = r.X + r.W - 2 - mx
	}
	s.OnResize(width)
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
	freshPress := pressed && !s.buttonHeld
	s.wasPressed = pressed
	s.buttonHeld = pressed
	if freshPress {
		s.pressChild = nil
	}
	inBounds := my >= r.Y && my < r.Y+r.H && mx >= r.X && mx < r.X+r.W

	var routed Widget
	defer func() {
		if btn == tcell.ButtonNone {
			s.deliverPressRelease(mev, routed)
		}
	}()

	if s.dragging {
		if pressed {
			s.resizeAt(mx)
			return EventCaptured
		}
		s.endDrag()
		return EventIgnored
	}

	if s.capturedChild != nil {
		routed = s.capturedChild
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

	if s.leftShown() {
		divX := s.DividerScreenX()
		slog.Debug("splitPanel", "action", "route", "mx", mx, "divX", divX, "showLeft", true)
		if freshClick && mx == divX && s.OnResize != nil {
			s.dragging = true
			if s.Animating() {
				// Commit the visible width before another frame moves the divider.
				s.resizeAt(mx)
			}
			return EventCaptured
		}
		onSidebar := mx < divX
		if s.SidebarRight {
			onSidebar = mx > divX
		}
		if onSidebar {
			if s.Left != nil {
				routed = s.Left
				result := s.Left.HandleEvent(ev)
				slog.Debug("splitPanel", "action", "leftChild", "result", result)
				if result == EventCaptured {
					s.capturedChild = s.Left
					if pressed {
						s.pressChild = s.Left
					}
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
				routed = s.Right
				result := s.Right.HandleEvent(ev)
				slog.Debug("splitPanel", "action", "rightChild", "result", result)
				if result == EventCaptured {
					s.capturedChild = s.Right
					if pressed {
						s.pressChild = s.Right
					}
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
		edgeX := r.X
		if s.SidebarRight {
			edgeX = r.X + r.W - 1
		}
		if freshClick && mx == edgeX {
			s.dragging = true
			return EventCaptured
		}
		if s.Right != nil {
			routed = s.Right
			result := s.Right.HandleEvent(ev)
			if result == EventCaptured {
				s.capturedChild = s.Right
				if pressed {
					s.pressChild = s.Right
				}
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

// deliverPressRelease gives the release to the child that took the press even
// after its pointer capture was canceled and the pointer moved to the other
// pane, so that child can end a gesture it is still suppressing.
func (s *SplitPanelWidget) deliverPressRelease(ev *tcell.EventMouse, routed Widget) {
	target := s.pressChild
	s.pressChild = nil
	if target != nil && target != routed {
		target.HandleEvent(ev)
	}
}

// clampedDividerX mirrors the divider clamp applied in Render, so hit
// testing lines up with what's actually drawn when a restored DividerPos
// exceeds the viewport.
func (s *SplitPanelWidget) clampedDividerX(w int) int {
	divX := s.dividerPos() + 1
	if s.SidebarRight {
		divX = w - 2 - s.dividerPos()
	}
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
	if !s.leftShown() {
		if s.SidebarRight {
			return mx == r.X+r.W-1
		}
		return mx == r.X
	}
	divX := s.DividerScreenX()
	return mx == divX
}

func (s *SplitPanelWidget) Dragging() bool { return s.dragging }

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
