package widgets

import (
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

type ScrollViewWidget struct {
	BaseWidget
	Child ScrollableWidget
	// Follow keeps the view at the end of the content as it grows, unless
	// the user has scrolled away from the end.
	Follow bool
	// KeyScroll opts the view into keyboard scrolling for keys the child did
	// not consume: Up/Down scroll one row, PgUp/PgDn one page, Home/End jump
	// to the ends. Keep it off for views whose child can take focus — it must
	// not steal arrows from inputs or lists.
	KeyScroll bool

	followEnd int

	scrollX                   int
	scrollY                   int
	vbar                      scrollbar
	hbar                      horizontalScrollbar
	focused                   bool
	lastContentW              int
	lastContentH              int
	lastViewW                 int
	lastViewH                 int
	viewport                  Rect
	layoutValid               bool
	pointerCaptureInvalidated func()
	cancelingPointerCapture   bool
}

func (s *ScrollViewWidget) WidgetChildren() []Widget {
	if s.Child != nil {
		return []Widget{s.Child}
	}
	return nil
}

func NewScrollViewWidget(child ScrollableWidget) *ScrollViewWidget {
	return &ScrollViewWidget{Child: child}
}

func (sv *ScrollViewWidget) Height() int { return 0 }
func (sv *ScrollViewWidget) Width() int  { return 0 }

// ContentHeight lets an outer scroll view measure a nested one (e.g. the markdown widget).
func (sv *ScrollViewWidget) ContentHeight() int {
	if sv.Child == nil {
		return 0
	}
	_, h := sv.Child.ScrollSize()
	return h + sv.BoxOverheadH()
}

func (sv *ScrollViewWidget) EnsureVisible(x, y int) {
	if sv.Child == nil {
		return
	}
	r := sv.rect
	contentW, contentH := sv.Child.ScrollSize()
	viewW, viewH := sv.viewportSize(r.W-sv.BoxOverheadW(), r.H-sv.BoxOverheadH(), contentW, contentH)

	if y < sv.scrollY {
		sv.scrollY = y
	}
	if y >= sv.scrollY+viewH {
		sv.scrollY = y - viewH + 1
	}
	if x < sv.scrollX {
		sv.scrollX = x
	}
	if x >= sv.scrollX+viewW {
		sv.scrollX = x - viewW + 1
	}
	sv.clamp(contentW, contentH, viewW, viewH)
}

func (sv *ScrollViewWidget) viewportSize(w, h, contentW, contentH int) (int, int) {
	return fitScrollViewport(w, h, contentW, contentH)
}

func fitScrollViewport(w, h, contentW, contentH int) (int, int) {
	w = max(w, 0)
	h = max(h, 0)
	vw, vh := w, h
	for {
		nextW := w
		nextH := h
		if contentH > vh {
			nextW--
		}
		if contentW > vw {
			nextH--
		}
		nextW = max(nextW, 0)
		nextH = max(nextH, 0)
		if nextW == vw && nextH == vh {
			break
		}
		vw, vh = nextW, nextH
	}
	return vw, vh
}

// widthFitter is content that lays out to the width it is given, like a
// stack, so it only scrolls vertically. Its own ScrollSize reports its last
// width, which would keep it at whatever width it first had.
type widthFitter interface {
	HeightForWidth(w int) int
}

func (sv *ScrollViewWidget) measure(w, h int) (int, int) {
	fit, ok := sv.Child.(widthFitter)
	if !ok {
		return sv.Child.ScrollSize()
	}
	if contentH := fit.HeightForWidth(w); contentH <= h {
		return w, contentH
	}
	w = max(w-1, 0)
	return w, fit.HeightForWidth(w)
}

// viewportOrigin returns the screen position of the inner content area.
func (sv *ScrollViewWidget) viewportOrigin() (int, int) {
	return sv.contentOrigin()
}

func (sv *ScrollViewWidget) Render(surface Surface) {
	surface = sv.RenderBox(surface)
	w, h := surface.Size()
	surface.Fill(term.Cell{Ch: ' '})
	if w <= 0 || h <= 0 || sv.Child == nil {
		sv.invalidateRenderState(surface)
		return
	}

	contentW, contentH := sv.measure(w, h)
	contentW = max(contentW, 0)
	contentH = max(contentH, 0)
	viewW, viewH := sv.viewportSize(w, h, contentW, contentH)

	sv.lastContentW = contentW
	sv.lastContentH = contentH
	sv.lastViewW = viewW
	sv.lastViewH = viewH
	if sv.Follow && sv.scrollY >= sv.followEnd {
		sv.scrollY = max(contentH-viewH, 0)
	}
	sv.clamp(contentW, contentH, viewW, viewH)
	sv.followEnd = max(contentH-viewH, 0)

	// Children keep screen-space rects: content origin = viewport origin minus scroll offset.
	ox, oy := sv.viewportOrigin()
	sv.viewport = Rect{X: ox, Y: oy, W: viewW, H: viewH}
	sv.layoutValid = true
	sv.Child.SetRect(Rect{X: ox - sv.scrollX, Y: oy - sv.scrollY, W: contentW, H: contentH})
	sv.Child.Render(newWindowSurface(surface, contentW, contentH, sv.scrollX, sv.scrollY, viewW, viewH))

	vGeometry := scrollbarGeometry{
		localTrack: Rect{X: viewW, Y: 0, W: 1, H: viewH},
		hitTrack:   Rect{X: ox + viewW, Y: oy, W: 1, H: viewH},
	}
	_, vInvalidated := sv.vbar.Render(surface, vGeometry, newScrollRange(viewH, contentH, sv.scrollY))
	hGeometry := scrollbarGeometry{
		localTrack: Rect{X: 0, Y: viewH, W: viewW, H: 1},
		hitTrack:   Rect{X: ox, Y: oy + viewH, W: viewW, H: 1},
	}
	_, hInvalidated := sv.hbar.Render(surface, hGeometry, newScrollRange(viewW, contentW, sv.scrollX))
	if viewW < w && viewH < h {
		surface.SetCell(viewW, viewH, term.Cell{Ch: ' '})
	}
	sv.notifyPointerCaptureInvalidated(vInvalidated || hInvalidated)
}

func (sv *ScrollViewWidget) HandleEvent(ev tcell.Event) EventResult {
	if newLeft, result := sv.hbar.HandleEvent(ev); result != EventIgnored {
		sv.scrollX = newLeft
		return result
	}
	if newTop, result := sv.vbar.HandleEvent(ev); result != EventIgnored {
		sv.scrollY = newTop
		return result
	}

	switch e := ev.(type) {
	case *tcell.EventMouse:
		btn := e.Buttons()
		mx, my := e.Position()
		if btn&(tcell.WheelUp|tcell.WheelDown|tcell.WheelLeft|tcell.WheelRight) != 0 && !sv.viewportContains(mx, my) {
			return EventIgnored
		}

		sideways := HorizontalWheelMod(e.Modifiers())
		if btn&tcell.WheelLeft != 0 || (btn&tcell.WheelUp != 0 && sideways) {
			horizontal, _ := sv.currentScrollRanges()
			sv.scrollX = horizontal.clampOffset(sv.scrollX - 3)
			return EventConsumed
		}
		if btn&tcell.WheelRight != 0 || (btn&tcell.WheelDown != 0 && sideways) {
			sv.scrollHRight(3)
			return EventConsumed
		}
		if btn&tcell.WheelUp != 0 {
			_, vertical := sv.currentScrollRanges()
			sv.scrollY = vertical.clampOffset(sv.scrollY - 3)
			return EventConsumed
		}
		if btn&tcell.WheelDown != 0 {
			_, vertical := sv.currentScrollRanges()
			sv.scrollY = vertical.clampOffset(sv.scrollY + 3)
			return EventConsumed
		}

		// Scrolled-out widgets keep offscreen rects — don't let them catch stray clicks.
		if btn != tcell.ButtonNone && btn&(tcell.WheelUp|tcell.WheelDown|tcell.WheelLeft|tcell.WheelRight) == 0 {
			if !sv.viewportContains(mx, my) {
				return EventIgnored
			}
		}
	}

	if sv.Child != nil {
		// Keys must not reach a focusable descendant that lacks focus:
		// it would act without showing focus. Subtrees without any
		// focusable widget still receive keys (e.g. markdown copy).
		_, isKey := ev.(*tcell.EventKey)
		hasFocusable, hasFocused := subtreeFocusState(sv.Child)
		if !isKey || !hasFocusable || hasFocused {
			if result := sv.Child.HandleEvent(ev); result != EventIgnored {
				return result
			}
		}
	}
	return sv.HandleKeyScroll(ev)
}

// HandleKeyScroll applies keyboard scrolling for a key without delivering
// it to the child, for dispatchers offering ignored keys to scroll-view
// ancestors of the focused widget.
func (sv *ScrollViewWidget) HandleKeyScroll(ev tcell.Event) EventResult {
	if !sv.KeyScroll {
		return EventIgnored
	}
	e, ok := ev.(*tcell.EventKey)
	if !ok {
		return EventIgnored
	}
	_, vertical := sv.currentScrollRanges()
	switch e.Key() {
	case tcell.KeyUp:
		sv.scrollY = vertical.clampOffset(sv.scrollY - 1)
	case tcell.KeyDown:
		sv.scrollY = vertical.clampOffset(sv.scrollY + 1)
	case tcell.KeyPgUp:
		sv.scrollY = vertical.clampOffset(sv.scrollY - max(vertical.trackLength, 1))
	case tcell.KeyPgDn:
		sv.scrollY = vertical.clampOffset(sv.scrollY + max(vertical.trackLength, 1))
	case tcell.KeyHome:
		sv.scrollY = 0
	case tcell.KeyEnd:
		sv.scrollY = vertical.maxOffset()
	default:
		return EventIgnored
	}
	return EventConsumed
}

func subtreeFocusState(w Widget) (hasFocusable, hasFocused bool) {
	if fw, ok := w.(FocusableWidget); ok {
		if fw.Focusable() {
			hasFocusable = true
		}
		if fw.IsFocused() {
			hasFocused = true
		}
	}
	if hasFocusable && hasFocused {
		return hasFocusable, hasFocused
	}
	if c, ok := w.(ContainerWidget); ok {
		for _, child := range c.WidgetChildren() {
			childFocusable, childFocused := subtreeFocusState(child)
			hasFocusable = hasFocusable || childFocusable
			hasFocused = hasFocused || childFocused
			if hasFocusable && hasFocused {
				break
			}
		}
	}
	return hasFocusable, hasFocused
}

func (sv *ScrollViewWidget) CancelPointerCapture() bool {
	canceled := sv.vbar.cancel()
	if sv.hbar.cancel() {
		canceled = true
	}
	sv.cancelingPointerCapture = true
	if sv.Child != nil {
		if CancelPointerCapture(sv.Child) {
			canceled = true
		}
	}
	sv.cancelingPointerCapture = false
	sv.notifyPointerCaptureInvalidated(canceled)
	return canceled
}

func (sv *ScrollViewWidget) OwnsPointerCapture() bool {
	if sv.vbar.isDragging() || sv.hbar.isDragging() {
		return true
	}
	owner, ok := sv.Child.(PointerCaptureOwner)
	return ok && owner.OwnsPointerCapture()
}

func (sv *ScrollViewWidget) InvalidatePointerInteraction() bool {
	invalidated := sv.vbar.cancel()
	if sv.hbar.cancel() {
		invalidated = true
	}
	sv.cancelingPointerCapture = true
	if sv.Child != nil {
		if InvalidatePointerInteraction(sv.Child) {
			invalidated = true
		}
	}
	sv.cancelingPointerCapture = false
	sv.notifyPointerCaptureInvalidated(invalidated)
	return invalidated
}

func (sv *ScrollViewWidget) SetPointerCaptureInvalidated(invalidated func()) {
	sv.pointerCaptureInvalidated = invalidated
	if sv.Child != nil {
		SetPointerCaptureInvalidated(sv.Child, func() {
			if !sv.cancelingPointerCapture && sv.pointerCaptureInvalidated != nil {
				sv.pointerCaptureInvalidated()
			}
		})
	}
}

func (sv *ScrollViewWidget) viewportContains(mx, my int) bool {
	if !sv.layoutValid {
		return false
	}
	r := sv.viewport
	return mx >= r.X && mx < r.X+r.W && my >= r.Y && my < r.Y+r.H
}

func (sv *ScrollViewWidget) scrollHRight(amount int) {
	horizontal, _ := sv.currentScrollRanges()
	sv.scrollX = horizontal.clampOffset(sv.scrollX + amount)
}

func (sv *ScrollViewWidget) Focusable() bool {
	if sv.Child != nil && hasFocusableChild(sv.Child) {
		return false
	}
	return true
}

func hasFocusableChild(w Widget) bool {
	if fw, ok := w.(FocusableWidget); ok && fw.Focusable() {
		return true
	}
	if cw, ok := w.(ContainerWidget); ok {
		if slices.ContainsFunc(cw.WidgetChildren(), hasFocusableChild) {
			return true
		}
	}
	return false
}

func (sv *ScrollViewWidget) SetFocused(focused bool) { sv.focused = focused }
func (sv *ScrollViewWidget) IsFocused() bool         { return sv.focused }

func (sv *ScrollViewWidget) clamp(contentW, contentH, viewW, viewH int) {
	sv.scrollY = newScrollRange(viewH, contentH, sv.scrollY).offset
	sv.scrollX = newScrollRange(viewW, contentW, sv.scrollX).offset
}

func (sv *ScrollViewWidget) currentScrollRanges() (horizontal, vertical scrollRange) {
	if sv.layoutValid {
		return newScrollRange(sv.lastViewW, sv.lastContentW, sv.scrollX), newScrollRange(sv.lastViewH, sv.lastContentH, sv.scrollY)
	}
	if sv.Child == nil {
		return newScrollRange(0, 0, sv.scrollX), newScrollRange(0, 0, sv.scrollY)
	}
	contentW, contentH := sv.Child.ScrollSize()
	viewW, viewH := sv.viewportSize(sv.rect.W-sv.BoxOverheadW(), sv.rect.H-sv.BoxOverheadH(), contentW, contentH)
	return newScrollRange(viewW, contentW, sv.scrollX), newScrollRange(viewH, contentH, sv.scrollY)
}

func (sv *ScrollViewWidget) invalidateRenderState(surface Surface) {
	sv.layoutValid = false
	sv.viewport = Rect{}
	_, vInvalidated := sv.vbar.Render(surface, scrollbarGeometry{}, newScrollRange(0, 0, sv.scrollY))
	_, hInvalidated := sv.hbar.Render(surface, scrollbarGeometry{}, newScrollRange(0, 0, sv.scrollX))
	sv.cancelingPointerCapture = true
	childInvalidated := false
	if sv.Child != nil {
		childInvalidated = InvalidatePointerInteraction(sv.Child)
	}
	sv.cancelingPointerCapture = false
	sv.notifyPointerCaptureInvalidated(vInvalidated || hInvalidated || childInvalidated)
}

func (sv *ScrollViewWidget) notifyPointerCaptureInvalidated(invalidated bool) {
	if invalidated && sv.pointerCaptureInvalidated != nil {
		sv.pointerCaptureInvalidated()
	}
}
