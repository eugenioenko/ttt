package widgets

import (
	"github.com/gdamore/tcell/v3"
)

type FocusManager struct {
	items           []FocusableWidget
	focused         int
	active          bool
	root            Widget
	lastEventTarget Widget
	pointerPressed  bool
	pointerTarget   Widget
	// OnFocusChange is called after focus moves (e.g. to scroll the widget into view).
	OnFocusChange func(w FocusableWidget)
}

func NewFocusManager() *FocusManager {
	return &FocusManager{focused: -1}
}

func (fm *FocusManager) SetActive(active bool) {
	fm.active = active
	if fm.focused >= 0 && fm.focused < len(fm.items) {
		fm.items[fm.focused].SetFocused(active)
	}
}

func (fm *FocusManager) Collect(w Widget) {
	var prev FocusableWidget
	if fm.focused >= 0 && fm.focused < len(fm.items) {
		prev = fm.items[fm.focused]
	}
	previousItems := fm.items
	fm.items = nil
	fm.focused = -1
	fm.root = w
	collectFocusable(w, &fm.items)
	if len(fm.items) > 0 {
		fm.focused = 0
		if prev != nil {
			for i, item := range fm.items {
				if item == prev {
					fm.focused = i
					break
				}
			}
		}
	}
	for _, item := range previousItems {
		if item != fm.Focused() || !fm.active {
			item.SetFocused(false)
		}
	}
	if fm.active && fm.Focused() != nil {
		fm.items[fm.focused].SetFocused(true)
	}
}

func collectFocusable(w Widget, out *[]FocusableWidget) {
	if fw, ok := w.(FocusableWidget); ok && fw.Focusable() {
		*out = append(*out, fw)
	}
	if cw, ok := w.(ContainerWidget); ok {
		for _, child := range cw.WidgetChildren() {
			collectFocusable(child, out)
		}
	}
}

func (fm *FocusManager) FocusNext() {
	if len(fm.items) == 0 {
		return
	}
	if next := fm.adjacentRendered(1); next >= 0 && next != fm.focused {
		fm.setFocus(next)
		if mw, ok := fm.items[next].(*MarkdownWidget); ok {
			mw.FocusFirstDetail()
		}
	}
}

func (fm *FocusManager) FocusPrev() {
	if len(fm.items) == 0 {
		return
	}
	if next := fm.adjacentRendered(-1); next >= 0 && next != fm.focused {
		fm.setFocus(next)
		if mw, ok := fm.items[next].(*MarkdownWidget); ok {
			mw.FocusLastDetail()
		}
	}
}

func (fm *FocusManager) hasRenderedGeometry(item FocusableWidget) bool {
	if fm.root == nil {
		return true
	}
	rootRect := fm.root.GetRect()
	if rootRect.W <= 0 || rootRect.H <= 0 {
		return true
	}
	path := make([]Widget, 0, 4)
	if !collectWidgetPath(fm.root, item, &path) {
		return false
	}
	for _, widget := range path {
		r := widget.GetRect()
		if r.W <= 0 || r.H <= 0 {
			return false
		}
	}
	visible := item.GetRect()
	for i := len(path) - 2; i >= 0; i-- {
		if _, scrolls := path[i].(*ScrollViewWidget); scrolls {
			visible = path[i].GetRect()
			continue
		}
		visible = intersectRects(visible, path[i].GetRect())
		if visible.W <= 0 || visible.H <= 0 {
			return false
		}
	}
	return true
}

func collectWidgetPath(widget, target Widget, path *[]Widget) bool {
	*path = append(*path, widget)
	if widget == target {
		return true
	}
	if container, ok := widget.(ContainerWidget); ok {
		for _, child := range container.WidgetChildren() {
			if collectWidgetPath(child, target, path) {
				return true
			}
		}
	}
	*path = (*path)[:len(*path)-1]
	return false
}

func (fm *FocusManager) renderedItemCount() int {
	count := 0
	for _, item := range fm.items {
		if fm.hasRenderedGeometry(item) {
			count++
		}
	}
	return count
}

func (fm *FocusManager) adjacentRendered(step int) int {
	if len(fm.items) == 0 {
		return -1
	}
	index := fm.focused
	if index < 0 || index >= len(fm.items) {
		if step > 0 {
			index = -1
		} else {
			index = 0
		}
	}
	for range len(fm.items) {
		index = (index + step + len(fm.items)) % len(fm.items)
		if fm.hasRenderedGeometry(fm.items[index]) {
			return index
		}
	}
	return -1
}

func (fm *FocusManager) ensureFocusedRendered() {
	if fm.focused >= 0 && fm.focused < len(fm.items) && fm.hasRenderedGeometry(fm.items[fm.focused]) {
		return
	}
	if next := fm.adjacentRendered(1); next >= 0 {
		fm.setFocus(next)
	}
}

// Items are collected pre-order, so a click inside a focusable container (a
// scroll view, say) matches the container before the control the user aimed at.
// The last match is the innermost one.
func (fm *FocusManager) FocusByClick(mx, my int) {
	if hit := fm.innermostVisibleHit(mx, my); hit >= 0 {
		fm.setFocus(hit)
	}
}

func (fm *FocusManager) innermostVisibleHit(mx, my int) int {
	hit := -1
	for i, fw := range fm.items {
		r := VisibleRect(fm.root, fw)
		if mx >= r.X && mx < r.X+r.W && my >= r.Y && my < r.Y+r.H {
			hit = i
		}
	}
	return hit
}

func (fm *FocusManager) firstVisibleHit(mx, my int) int {
	for i, fw := range fm.items {
		r := VisibleRect(fm.root, fw)
		if mx >= r.X && mx < r.X+r.W && my >= r.Y && my < r.Y+r.H {
			return i
		}
	}
	return -1
}

// Focus moves focus to w and reports whether w is one of the collected
// widgets.
func (fm *FocusManager) Focus(w Widget) bool {
	for i, item := range fm.items {
		if Widget(item) == w {
			if i == fm.focused && fm.active {
				if fm.OnFocusChange != nil {
					fm.OnFocusChange(item)
				}
				return true
			}
			fm.setFocus(i)
			return true
		}
	}
	return false
}

func (fm *FocusManager) setFocus(idx int) {
	if idx == fm.focused && fm.active {
		return
	}
	if fm.focused >= 0 && fm.focused < len(fm.items) {
		fm.items[fm.focused].SetFocused(false)
	}
	fm.focused = idx
	if fm.active && fm.focused >= 0 && fm.focused < len(fm.items) {
		fm.items[fm.focused].SetFocused(true)
		if fm.OnFocusChange != nil {
			fm.OnFocusChange(fm.items[fm.focused])
		}
	}
}

// ScrollIntoView scrolls every scroll view between root and target to make the target visible.
func ScrollIntoView(root, target Widget) {
	var svs []*ScrollViewWidget
	if !collectScrollPath(root, target, &svs) {
		return
	}
	r := target.GetRect()
	for i := len(svs) - 1; i >= 0; i-- {
		sv := svs[i]
		ox, oy := sv.viewportOrigin()
		cx := r.X - ox + sv.scrollX
		cy := r.Y - oy + sv.scrollY
		sv.EnsureVisible(cx, cy+r.H-1)
		sv.EnsureVisible(cx, cy)
	}
}

// VisibleRect returns the target's screen rect clipped by enclosing scroll view viewports.
func VisibleRect(root, target Widget) Rect {
	r := target.GetRect()
	if root == nil {
		return r
	}
	var svs []*ScrollViewWidget
	if !collectScrollPath(root, target, &svs) {
		return r
	}
	for _, sv := range svs {
		ox, oy := sv.viewportOrigin()
		contentW, contentH := 0, 0
		if sv.Child != nil {
			contentW, contentH = sv.Child.ScrollSize()
		}
		innerW := sv.rect.W - sv.BoxOverheadW()
		innerH := sv.rect.H - sv.BoxOverheadH()
		viewW, viewH := sv.viewportSize(innerW, innerH, contentW, contentH)
		r = intersectRects(r, Rect{X: ox, Y: oy, W: viewW, H: viewH})
		if r.W <= 0 || r.H <= 0 {
			return Rect{}
		}
	}
	return r
}

func intersectRects(a, b Rect) Rect {
	x1 := max(a.X, b.X)
	y1 := max(a.Y, b.Y)
	x2 := min(a.X+a.W, b.X+b.W)
	y2 := min(a.Y+a.H, b.Y+b.H)
	if x2 <= x1 || y2 <= y1 {
		return Rect{}
	}
	return Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
}

func collectScrollPath(w, target Widget, svs *[]*ScrollViewWidget) bool {
	if w == target {
		return true
	}
	if sv, ok := w.(*ScrollViewWidget); ok {
		*svs = append(*svs, sv)
		if cw, ok := w.(ContainerWidget); ok {
			for _, child := range cw.WidgetChildren() {
				if collectScrollPath(child, target, svs) {
					return true
				}
			}
		}
		*svs = (*svs)[:len(*svs)-1]
		return false
	}
	if cw, ok := w.(ContainerWidget); ok {
		for _, child := range cw.WidgetChildren() {
			if collectScrollPath(child, target, svs) {
				return true
			}
		}
	}
	return false
}

func (fm *FocusManager) ItemCount() int           { return len(fm.items) }
func (fm *FocusManager) Items() []FocusableWidget { return fm.items }
func (fm *FocusManager) HasNext() bool            { return fm.focused < len(fm.items)-1 }
func (fm *FocusManager) HasPrev() bool            { return fm.focused > 0 }

func (fm *FocusManager) Focused() Widget {
	if fm.focused >= 0 && fm.focused < len(fm.items) {
		return fm.items[fm.focused]
	}
	return nil
}

func (fm *FocusManager) LastEventTarget() Widget { return fm.lastEventTarget }

// FocusedPath returns the widget path from the root to the focused widget.
func (fm *FocusManager) FocusedPath() []Widget {
	if fm.root == nil || fm.focused < 0 || fm.focused >= len(fm.items) {
		return nil
	}
	path := make([]Widget, 0, 4)
	if !collectWidgetPath(fm.root, fm.items[fm.focused], &path) {
		return nil
	}
	return path
}

func (fm *FocusManager) HandleEvent(ev tcell.Event) EventResult {
	fm.lastEventTarget = nil
	if len(fm.items) == 0 {
		return EventIgnored
	}
	switch tev := ev.(type) {
	case *tcell.EventKey:
		if tev.Key() == tcell.KeyTab {
			if fw := fm.Focused(); fw != nil {
				if mw, ok := fw.(*MarkdownWidget); ok && fm.renderedItemCount() > 1 {
					if mw.FocusNextDetail() {
						return EventConsumed
					}
				} else {
					fm.lastEventTarget = fw
					if res := fw.HandleEvent(ev); res != EventIgnored {
						return res
					}
				}
			}
			if fm.renderedItemCount() > 1 {
				fm.FocusNext()
				return EventConsumed
			}
			return EventIgnored
		}
		if tev.Key() == tcell.KeyBacktab {
			if fw := fm.Focused(); fw != nil {
				if mw, ok := fw.(*MarkdownWidget); ok && fm.renderedItemCount() > 1 {
					if mw.FocusPrevDetail() {
						return EventConsumed
					}
				} else {
					fm.lastEventTarget = fw
					if res := fw.HandleEvent(ev); res != EventIgnored {
						return res
					}
				}
			}
			if fm.renderedItemCount() > 1 {
				fm.FocusPrev()
				return EventConsumed
			}
			return EventIgnored
		}
		fm.ensureFocusedRendered()
		if fw := fm.Focused(); fw != nil {
			fm.lastEventTarget = fw
			return fw.HandleEvent(ev)
		}
	case *tcell.EventMouse:
		if tev.Buttons()&tcell.Button1 != 0 && !fm.pointerPressed {
			fm.pointerPressed = true
			defer func() { fm.pointerTarget = fm.lastEventTarget }()
		} else if tev.Buttons() == tcell.ButtonNone && fm.pointerPressed {
			defer func() { fm.CompletePointerRelease(fm.lastEventTarget) }()
		}
		if focused := fm.Focused(); focused != nil {
			if owner, ok := focused.(PointerCaptureOwner); ok && owner.OwnsPointerCapture() {
				fm.lastEventTarget = focused
				return focused.HandleEvent(ev)
			}
		}
		mx, my := tev.Position()
		var hit int
		if tev.Buttons()&tcell.Button1 != 0 {
			hit = fm.innermostVisibleHit(mx, my)
			if hit >= 0 && hit != fm.focused {
				fm.setFocus(hit)
			} else if hit >= 0 && fm.OnFocusChange != nil {
				fm.OnFocusChange(fm.items[hit])
			}
		} else {
			hit = fm.firstVisibleHit(mx, my)
		}
		if hit >= 0 {
			fm.lastEventTarget = fm.items[hit]
			return fm.items[hit].HandleEvent(ev)
		}
	}
	return EventIgnored
}

// CompletePointerRelease finishes a press when its release was handled outside
// the focus manager, such as by a widget holding adapter-level pointer capture.
func (fm *FocusManager) CompletePointerRelease(target Widget) {
	pressedTarget := fm.pointerTarget
	fm.pointerPressed = false
	fm.pointerTarget = nil
	if pressedTarget != nil && pressedTarget != target {
		if handler, ok := pressedTarget.(PointerReleaseHandler); ok {
			handler.ReleasePointer()
		}
	}
}
