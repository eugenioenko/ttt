package ui

import (
	"log/slog"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type tabLabelLayout struct {
	text       string
	dirty      bool
	dirtyStart int
	dirtyWidth int
	pinned     bool
	iconStart  int
	iconWidth  int
	iconStyle  term.Style
	fullName   string
	cut        bool
}

const tabNameMaxWidth = 32

type tabSpan struct {
	start, end int
	label      tabLabelLayout
	active     bool
}

type Tab struct {
	ID         string
	Icon       string
	Name       string
	ViewSuffix string // Included in Name, but kept outside the width cap.
	FilePath   string
	Dirty      bool
	Active     bool
	Closable   bool
	Pinned     bool
	ReadOnly   bool
}

// tabBarWheelStep is how many columns one wheel event scrolls the strip.
const tabBarWheelStep = 6

type TabDragAutoScrollTick struct {
	Target     *TabBarWidget
	Generation uint64
}

type TabBarWidget struct {
	BaseWidget
	Style                     string
	autoHideExpanded          bool
	autoHideWantExpanded      bool
	AutoShowTask              *asynctask.Task[bool]
	AutoHideTask              *asynctask.Task[bool]
	AutoHideBlocked           func() bool
	OnAutoHideChange          func()
	ShowGroupFocus            bool
	GroupActive               bool
	Icons                     string
	Tabs                      []Tab
	Borders                   *term.BorderSet
	ScrollOffset              int
	NoWheelSwitch             bool // the wheel scrolls the strip instead of switching tabs
	wheelScrolled             bool // the strip was scrolled away from the active tab on purpose
	wheelActive               int
	MoreButton                *MoreButtonWidget
	PreviewButton             *MoreButtonWidget
	PreviewHint               string
	OnTabClick                func(index int)
	OnTabClose                func(index int)
	OnTabUnpin                func(index int)
	OnTabReorder              func(from, to int)
	OnTabDrag                 func(index, x, y int)
	OnTabDrop                 func(index, x, y int) bool
	OnTabDragCancel           func()
	NormalizeDropTarget       func(from, to int) int
	PostDragAutoScrollTick    func(generation uint64)
	PointerInteractionValid   func() bool
	OnTabRightClick           func(index, screenX, screenY int)
	OnPrevTab                 func()
	OnNextTab                 func()
	OnDoubleClick             func()
	tabSpans                  []tabSpan
	renderArrowW              int // arrow-gutter width from the last Render, reused by HandleEvent
	renderInnerRight          int // right edge of the tab zone from the last Render, reused by HandleEvent
	hasOverflowLeft           bool
	hasOverflowRight          bool
	totalTabWidth             int
	closeDownX                int // screen X where mouse-down hit a close button, -1 if none
	closeDownY                int
	wasPressed                bool
	lastSeenBtn               tcell.ButtonMask
	lastClickTime             int64
	drag                      widgets.TabDragState
	dragPointerX              int
	dragPointerY              int
	autoScrollTimer           *time.Timer
	autoScrollGeneration      uint64
	autoScrollDirection       int
	dragAutoScrollDelay       time.Duration
	pointerCaptureInvalidated func()
}

func NewTabBarWidget() *TabBarWidget {
	return &TabBarWidget{closeDownX: -1}
}

func (t *TabBarWidget) SetTabs(tabs []Tab) {
	t.Tabs = tabs
	t.validateGestureSource()
}

func (t *TabBarWidget) tabLabel(tab Tab) string {
	return t.tabLabelParts(tab).text
}

func (t *TabBarWidget) tabLabelParts(tab Tab) tabLabelLayout {
	fullName := filepath.Base(tab.Name)
	name := textwidth.TruncateGraphemes(strings.TrimSuffix(fullName, tab.ViewSuffix), tabNameMaxWidth, "…") + tab.ViewSuffix
	prefix := " "
	suffix := ""
	dirtyStart := 0
	dirtyWidth := 0
	if tab.Dirty {
		dirtyGlyph := string(icons.Rune(icons.Dirty))
		dirtyStart = textwidth.GraphemeWidth(prefix)
		dirtyWidth = textwidth.GraphemeWidth(dirtyGlyph)
		prefix += dirtyGlyph + " "
	}
	if tab.ReadOnly {
		if icons.IsNerd(t.Icons) {
			prefix += icons.Get(t.Icons, icons.Lock) + " "
		} else {
			suffix = i18n.Text("tabbar.readonly")
		}
	}
	label := tabLabelLayout{
		text:       prefix,
		dirty:      tab.Dirty,
		dirtyStart: dirtyStart,
		dirtyWidth: dirtyWidth,
		pinned:     tab.Pinned,
		fullName:   fullName,
		cut:        name != fullName,
	}
	glyph, iconStyle := FileIconForPath(t.Icons, tab.FilePath)
	if tab.Icon != "" {
		glyph, iconStyle = tab.Icon, term.StyleDefault
	}
	label.iconStart = textwidth.GraphemeWidth(label.text)
	label.iconWidth = textwidth.GraphemeWidth(glyph)
	label.iconStyle = iconStyle
	if glyph != "" {
		label.text += glyph + " "
	}
	label.text += name + suffix
	if tab.Active && tab.Closable {
		if tab.Pinned {
			label.text += " " + icons.Get(t.Icons, icons.Pinned)
		} else {
			label.text += " " + string(icons.Rune(icons.Close))
		}
	}
	label.text += " "
	return label
}

// drawTabLabel draws a tab label from x, advancing by each grapheme's display width
// and clipping to the scrollable inner zone. The dirty and pinned markers keep
// their own styles so they stay visible against the tab background.
func drawTabLabel(surface Surface, x, innerLeft, innerRight int, label tabLabelLayout, mode string, style term.Style) {
	pinnedGlyph := icons.Get(mode, icons.Pinned)
	labelX := 0
	clusters := textwidth.Graphemes(label.text)
	for clusters.Next() {
		text, w := clusters.Value(), clusters.Width()
		if w == 0 {
			text, w = "◌"+text, 1
		}
		chStyle := style
		bgStyle := term.StyleDefault
		if label.dirty && label.dirtyWidth > 0 && labelX >= label.dirtyStart && labelX < label.dirtyStart+label.dirtyWidth {
			chStyle = term.StyleWarning
		} else if label.pinned && text == pinnedGlyph {
			chStyle = term.StyleMuted
		}
		if label.iconWidth > 0 && labelX >= label.iconStart && labelX < label.iconStart+label.iconWidth {
			chStyle = label.iconStyle
			bgStyle = style
		}
		if x >= innerLeft && x+w <= innerRight {
			ch, size := utf8.DecodeRuneInString(text)
			cell := term.Cell{Ch: ch, Style: chStyle, BgStyle: bgStyle}
			if size < len(text) {
				cell.Text = text
			}
			surface.SetCell(x, 1, cell)
		}
		x += w
		labelX += w
	}
}

func (t *TabBarWidget) Render(surface Surface) {
	t.validateGestureSource()
	w, h := surface.Size()
	if w <= 0 || h < t.Height() {
		t.ClearRenderedGeometry()
		return
	}

	b := term.SingleBorderSet()
	if t.Borders != nil {
		b = *t.Borders
	}
	bs := term.StyleBorder
	if t.ShowGroupFocus && t.GroupActive {
		bs = term.StyleBorderActive
	}

	if !t.hasTabs() {
		t.ClearRenderedGeometry()
		for x := 0; x < w; x++ {
			surface.SetCell(x, 0, term.Cell{Ch: b.Horizontal, Style: bs})
		}
		return
	}

	// Compute spans: active tab needs 2 extra cols for │ │ side borders
	spans := make([]tabSpan, len(t.Tabs))
	pos := 0
	activeIdx := -1
	for i, tab := range t.Tabs {
		label := t.tabLabelParts(tab)
		labelW := textwidth.GraphemeWidth(label.text)
		spanW := labelW
		if tab.Active {
			spanW += 2
		}
		spans[i] = tabSpan{start: pos, end: pos + spanW, label: label, active: tab.Active}
		if tab.Active {
			activeIdx = i
		}
		pos += spanW
	}
	t.tabSpans = spans

	t.totalTabWidth = pos

	// Overflow is measured against the space left after the ⋮ MoreButton, so the
	// arrow gutter is reserved before tabs can overlap the chevron. (issue #354)
	moreW := 0
	if t.MoreButton != nil && w >= 5 {
		moreW = 4
	}
	previewW := 0
	if t.PreviewButton != nil {
		remaining := w - moreW - 3
		if pos > remaining {
			remaining -= 6
		}
		if remaining > 0 {
			previewW = 3
		}
	}
	t.clearPreviewButtonRect()
	hasOverflow := pos > w-moreW-previewW
	arrowW := 0
	if hasOverflow {
		arrowW = 3 // " ◀ " or " ▶ "
	}
	innerLeft := arrowW
	t.renderArrowW = arrowW
	innerRight := w - moreW - previewW - arrowW
	t.renderInnerRight = innerRight
	if innerRight <= innerLeft {
		t.ClearRenderedGeometry()
		return
	}
	innerW := innerRight - innerLeft

	if activeIdx != t.wheelActive {
		t.wheelActive, t.wheelScrolled = activeIdx, false
	}
	// Scroll to keep active tab visible within the inner zone
	if activeIdx >= 0 && !t.drag.Active() && !t.wheelScrolled {
		s := spans[activeIdx]
		if s.end-t.ScrollOffset > innerW {
			t.ScrollOffset = s.end - innerW
		}
		if s.start < t.ScrollOffset {
			t.ScrollOffset = s.start
		}
	}
	// Never scroll past the last tab, so closing tabs can't strand the view on
	// the final tab with empty space to its right.
	if maxScroll := pos - innerW; t.ScrollOffset > maxScroll {
		t.ScrollOffset = maxScroll
	}
	if t.ScrollOffset < 0 {
		t.ScrollOffset = 0
	}

	t.hasOverflowLeft = t.ScrollOffset > 0
	t.hasOverflowRight = pos-t.ScrollOffset > innerW

	// Row 0: top of active tab ┌───┐, spaces elsewhere
	for x := 0; x < w; x++ {
		surface.SetCell(x, 0, term.Cell{Ch: ' '})
	}
	if activeIdx >= 0 {
		s := spans[activeIdx]
		sx := s.start - t.ScrollOffset + innerLeft
		ex := s.end - t.ScrollOffset + innerLeft
		if sx >= innerLeft && sx < innerRight {
			surface.SetCell(sx, 0, term.Cell{Ch: b.TopLeft, Style: bs})
		}
		for x := sx + 1; x < ex-1; x++ {
			if x >= innerLeft && x < innerRight {
				surface.SetCell(x, 0, term.Cell{Ch: b.Horizontal, Style: bs})
			}
		}
		if ex-1 > sx && ex-1 >= innerLeft && ex-1 < innerRight {
			surface.SetCell(ex-1, 0, term.Cell{Ch: b.TopRight, Style: bs})
		}
	}

	// Row 1: tab labels, active tab has │ sides
	for x := 0; x < w; x++ {
		surface.SetCell(x, 1, term.Cell{Ch: ' '})
	}
	for _, s := range spans {
		sx := s.start - t.ScrollOffset + innerLeft
		ex := s.end - t.ScrollOffset + innerLeft
		if s.active {
			if sx >= innerLeft && sx < innerRight {
				surface.SetCell(sx, 1, term.Cell{Ch: b.Vertical, Style: bs})
			}
			drawTabLabel(surface, sx+1, innerLeft, innerRight, s.label, t.Icons, term.StyleActiveTab)
			if ex-1 >= innerLeft && ex-1 < innerRight {
				surface.SetCell(ex-1, 1, term.Cell{Ch: b.Vertical, Style: bs})
			}
		} else {
			drawTabLabel(surface, sx, innerLeft, innerRight, s.label, t.Icons, term.StyleInactiveTab)
		}
	}

	// Row 2: baseline ─┘  └─, horizontal line with gap for active tab
	for x := 0; x < w; x++ {
		surface.SetCell(x, 2, term.Cell{Ch: b.Horizontal, Style: bs})
	}
	if activeIdx >= 0 {
		s := spans[activeIdx]
		sx := s.start - t.ScrollOffset + innerLeft
		ex := s.end - t.ScrollOffset + innerLeft
		if sx >= innerLeft && sx < innerRight {
			surface.SetCell(sx, 2, term.Cell{Ch: b.BottomRight, Style: bs})
		}
		for x := sx + 1; x < ex-1; x++ {
			if x >= innerLeft && x < innerRight {
				surface.SetCell(x, 2, term.Cell{Ch: ' '})
			}
		}
		if ex-1 > sx && ex-1 >= innerLeft && ex-1 < innerRight {
			surface.SetCell(ex-1, 2, term.Cell{Ch: b.BottomLeft, Style: bs})
		}
	}

	// Arrow zones: " ◀ " on left, " ▶ " on right
	if t.hasOverflowLeft {
		surface.SetCell(1, 1, term.Cell{Ch: icons.Rune(icons.ArrowLeft), Style: term.StyleMuted})
	}
	if t.hasOverflowRight {
		surface.SetCell(innerRight+1, 1, term.Cell{Ch: icons.Rune(icons.ArrowRight), Style: term.StyleMuted})
	}

	if t.MoreButton != nil && w >= 5 {
		r := t.GetRect()
		t.MoreButton.SetRect(Rect{X: r.X + w - 3, Y: r.Y + 1, W: 3, H: 1})
		moreSurface := surface.Sub(Rect{X: w - 3, Y: 1, W: 3, H: 1})
		t.MoreButton.Render(moreSurface)
	}

	if previewW > 0 {
		r := t.GetRect()
		x := w - moreW - previewW
		t.PreviewButton.SetRect(Rect{X: r.X + x, Y: r.Y + 1, W: previewW, H: 1})
		t.PreviewButton.Render(surface.Sub(Rect{X: x, Y: 1, W: previewW, H: 1}))
	}

	if x := t.dropIndicatorX(); x >= innerLeft && x < innerRight {
		for y := 0; y < t.Height(); y++ {
			surface.SetCell(x, y, term.Cell{Ch: '│', Style: term.StyleBorderActive})
		}
	}
}

func (t *TabBarWidget) HandleEvent(ev tcell.Event) EventResult {
	if !t.hasTabs() {
		return EventIgnored
	}
	mev, ok := ev.(*tcell.EventMouse)
	if !ok {
		return EventIgnored
	}
	r := t.GetRect()
	mx, my := mev.Position()
	btn := mev.Buttons()

	prevBtn := t.lastSeenBtn
	t.lastSeenBtn = btn

	slog.Debug("tabBar", "mx", mx, "my", my, "btn", btn, "rect", r, "hasMore", t.MoreButton != nil)

	if btn == tcell.ButtonNone && t.drag.Active() {
		t.wasPressed = false
		t.cancelAutoScroll()
		if !t.validateGestureSource() {
			return EventIgnored
		}
		from, to, dragged := t.drag.End()
		if dragged && t.OnTabDrop != nil && t.OnTabDrop(from, mx, my) {
			return EventConsumed
		}
		if t.OnTabDragCancel != nil {
			t.OnTabDragCancel()
		}
		if dragged && from != to && t.OnTabReorder != nil {
			t.OnTabReorder(from, to)
		}
		return EventConsumed
	}
	if t.drag.Active() && btn&tcell.Button1 != 0 {
		if !t.validateGestureSource() {
			return EventIgnored
		}
		if t.drag.UpdateAt(mx, my, t.effectiveDropTarget(t.dropTargetAt(mx))) {
			t.dragPointerX, t.dragPointerY = mx, my
			if t.OnTabDrag != nil {
				t.OnTabDrag(t.drag.From(), mx, my)
			}
			t.scrollDragOnce(mx)
			t.drag.UpdateAt(mx, my, t.effectiveDropTarget(t.dropTargetAt(mx)))
			t.updateAutoScrollZone(mx)
			t.closeDownX = -1
			return EventCaptured
		}
		return EventConsumed
	}

	if t.PreviewButton != nil && t.PreviewButton.HandleEvent(ev) == EventConsumed {
		return EventConsumed
	}
	if t.MoreButton != nil {
		if t.MoreButton.HandleEvent(ev) == EventConsumed {
			return EventConsumed
		}
	}

	if my < r.Y || my >= r.Y+r.H || mx < r.X || mx >= r.X+r.W {
		slog.Debug("tabBar", "action", "outOfBounds")
		return EventIgnored
	}

	// Mouse wheel on tab bar switches tabs
	if t.NoWheelSwitch && btn&(tcell.WheelUp|tcell.WheelDown) != 0 {
		if btn&tcell.WheelUp != 0 {
			t.ScrollOffset -= tabBarWheelStep
		} else {
			t.ScrollOffset += tabBarWheelStep
		}
		t.wheelScrolled = true
		return EventConsumed
	}
	if btn&tcell.WheelUp != 0 && t.OnPrevTab != nil {
		t.OnPrevTab()
		return EventConsumed
	}
	if btn&tcell.WheelDown != 0 && t.OnNextTab != nil {
		t.OnNextTab()
		return EventConsumed
	}

	// Reuse Render's gutter width so click hit-tests line up with the screen.
	arrowW := t.renderArrowW

	if btn&tcell.Button2 != 0 && t.OnTabRightClick != nil {
		localX := mx - r.X - arrowW + t.ScrollOffset
		for i, s := range t.tabSpans {
			if localX >= s.start && localX < s.end {
				t.OnTabRightClick(i, mx, my)
				return EventConsumed
			}
		}
	}

	// Fresh press only, else dragging with the button held closes every tab it passes.
	// Arrow columns excluded: they hit-test to tabs scrolled out of view.
	inTabZone := mx >= r.X+arrowW && mx < r.X+t.renderInnerRight
	if btn&tcell.Button3 != 0 && prevBtn&tcell.Button3 == 0 && t.OnTabClose != nil && inTabZone {
		localX := mx - r.X - arrowW + t.ScrollOffset
		for i, s := range t.tabSpans {
			if localX >= s.start && localX < s.end {
				// Spans are from last Render; SetTabs may have shrunk Tabs since.
				if i < len(t.Tabs) && !t.Tabs[i].Pinned {
					t.OnTabClose(i)
				}
				return EventConsumed
			}
		}
	}

	// Mouse release: only close if released at the exact same screen position as mouse-down
	if btn == tcell.ButtonNone {
		t.wasPressed = false
		if t.closeDownX >= 0 && mx == t.closeDownX && my == t.closeDownY {
			t.closeDownX = -1
			localX := mx - r.X - arrowW + t.ScrollOffset
			for i, s := range t.tabSpans {
				if s.active && localX == s.end-3 {
					if t.Tabs[i].Pinned && t.OnTabUnpin != nil {
						t.OnTabUnpin(i)
					} else if t.OnTabClose != nil {
						t.OnTabClose(i)
					}
					return EventConsumed
				}
			}
		}
		t.closeDownX = -1
		return EventIgnored
	}

	if btn&tcell.Button1 == 0 {
		return EventIgnored
	}

	freshClick := !t.wasPressed && prevBtn&tcell.Button1 == 0
	t.wasPressed = true
	if !freshClick {
		return EventConsumed
	}

	// Clicks in the reserved ◀/▶ arrow columns are consumed here so they never
	// fall through to the empty-space double-click handler (which would spawn a
	// tab — the "jump to the other side" bug when clicking a hidden chevron).
	// Scroll only when there is something hidden in that direction; the overflow
	// flag is set only when the active tab isn't already at that end, so it can't
	// wrap.
	if arrowW > 0 && mx >= r.X && mx < r.X+arrowW {
		if t.hasOverflowLeft && t.OnPrevTab != nil {
			t.OnPrevTab()
		}
		return EventConsumed
	}
	rightZoneStart := r.X + t.renderInnerRight
	if arrowW > 0 && mx >= rightZoneStart && mx < rightZoneStart+arrowW {
		if t.hasOverflowRight && t.OnNextTab != nil {
			t.OnNextTab()
		}
		return EventConsumed
	}

	localX := mx - r.X - arrowW + t.ScrollOffset
	for i, s := range t.tabSpans {
		if localX >= s.start && localX < s.end {
			if s.active && (t.OnTabClose != nil || t.OnTabUnpin != nil) {
				closeX := s.end - 3
				if localX == closeX {
					t.closeDownX = mx
					t.closeDownY = my
					return EventConsumed
				}
			}
			if t.OnTabClick != nil {
				t.OnTabClick(i)
			}
			if t.OnTabReorder != nil {
				t.drag.BeginAt(i, tabIdentity(t.Tabs[i]), mx, my)
				return EventCaptured
			}
			return EventConsumed
		}
	}

	now := time.Now().UnixMilli()
	if now-t.lastClickTime < DoubleClickMs && t.OnDoubleClick != nil {
		t.OnDoubleClick()
		t.lastClickTime = 0
	} else {
		t.lastClickTime = now
	}
	return EventConsumed
}

// CutTabAt reports the tab under the screen position (mx, my) whose name was
// cut at the last Render, with its full name and the screen cell its label row
// starts at.
func (t *TabBarWidget) CutTabAt(mx, my int) (index int, fullName string, anchorX, anchorY int, ok bool) {
	r := t.GetRect()
	if !r.Contains(mx, my) || t.drag.Active() {
		return -1, "", 0, 0, false
	}
	innerLeft := r.X + t.renderArrowW
	if mx < innerLeft || mx >= r.X+t.renderInnerRight {
		return -1, "", 0, 0, false
	}
	localX := mx - innerLeft + t.ScrollOffset
	for i, s := range t.tabSpans {
		if localX >= s.start && localX < s.end {
			if !s.label.cut {
				return -1, "", 0, 0, false
			}
			return i, s.label.fullName, max(innerLeft+s.start-t.ScrollOffset, innerLeft), r.Y + 1, true
		}
	}
	return -1, "", 0, 0, false
}

func (t *TabBarWidget) effectiveDropTarget(target int) int {
	if target < 0 || !t.drag.Active() {
		return target
	}
	if t.NormalizeDropTarget != nil {
		return t.NormalizeDropTarget(t.drag.From(), target)
	}
	return target
}

func (t *TabBarWidget) CancelPointerCapture() bool {
	t.cancelAutoScroll()
	active := t.drag.Active()
	if active {
		if t.OnTabDragCancel != nil {
			t.OnTabDragCancel()
		}
		t.drag.Cancel()
	}
	t.wasPressed = false
	t.lastSeenBtn = 0
	t.closeDownX = -1
	if active && t.pointerCaptureInvalidated != nil {
		t.pointerCaptureInvalidated()
	}
	return active
}

func (t *TabBarWidget) SetPointerCaptureInvalidated(invalidated func()) {
	t.pointerCaptureInvalidated = invalidated
}

func (t *TabBarWidget) OwnsPointerCapture() bool {
	return t.validateGestureSource()
}

func (t *TabBarWidget) PointerGestureActive() bool {
	return t.validateGestureSource()
}

func (t *TabBarWidget) ClearRenderedGeometry() {
	t.tabSpans = nil
	t.renderArrowW = 0
	t.renderInnerRight = 0
	t.hasOverflowLeft = false
	t.hasOverflowRight = false
	t.totalTabWidth = 0
	t.clearPreviewButtonRect()
	if t.MoreButton != nil {
		t.MoreButton.SetRect(Rect{})
	}
	t.CancelPointerCapture()
}

func (t *TabBarWidget) InvalidatePointerInteraction() bool {
	t.cancelAutoHide()
	active := t.drag.Active()
	t.ClearRenderedGeometry()
	return active
}

func (t *TabBarWidget) validateGestureSource() bool {
	if !t.drag.Active() {
		return false
	}
	if t.PointerInteractionValid != nil && !t.PointerInteractionValid() {
		t.CancelPointerCapture()
		return false
	}
	sourceID := t.drag.SourceID()
	for i := range t.Tabs {
		if tabIdentity(t.Tabs[i]) == sourceID {
			t.drag.SetSourceIndex(i)
			return true
		}
	}
	t.CancelPointerCapture()
	return false
}

func tabIdentity(tab Tab) string {
	if tab.ID != "" {
		return tab.ID
	}
	return tab.Name
}

func (t *TabBarWidget) dropTargetAt(screenX int) int {
	localX := screenX - t.GetRect().X - t.renderArrowW + t.ScrollOffset
	last := -1
	for i, span := range t.tabSpans {
		last = i
		if localX < span.start+(span.end-span.start)/2 {
			return i
		}
	}
	return last
}

func (t *TabBarWidget) dropIndicatorX() int {
	if !t.drag.Dragging() || t.drag.From() == t.drag.Target() {
		return -1
	}
	if t.OnTabDrag != nil && !t.GetRect().Contains(t.dragPointerX, t.dragPointerY) {
		return -1
	}
	target := t.drag.Target()
	if target < 0 || target >= len(t.tabSpans) {
		return -1
	}
	span := t.tabSpans[target]
	logicalX := span.end - 1
	if target < t.drag.From() {
		logicalX = span.start
	}
	return logicalX - t.ScrollOffset + t.renderArrowW
}

func (t *TabBarWidget) dragScrollDirection(screenX int) int {
	if !t.drag.Dragging() || t.renderArrowW == 0 || len(t.tabSpans) == 0 {
		return 0
	}
	innerW := t.renderInnerRight - t.renderArrowW
	if innerW < 1 {
		return 0
	}
	maxScroll := t.totalTabWidth - innerW
	if maxScroll < 0 {
		maxScroll = 0
	}
	r := t.GetRect()
	if screenX <= r.X+t.renderArrowW {
		if t.ScrollOffset > 0 {
			return -1
		}
	} else if screenX >= r.X+t.renderInnerRight-1 && t.ScrollOffset < maxScroll {
		return 1
	}
	return 0
}

func (t *TabBarWidget) scrollDragOnce(screenX int) bool {
	direction := t.dragScrollDirection(screenX)
	if direction == 0 {
		return false
	}
	const scrollStep = 3
	t.ScrollOffset += direction * scrollStep
	innerW := t.renderInnerRight - t.renderArrowW
	maxScroll := t.totalTabWidth - innerW
	if t.ScrollOffset > maxScroll {
		t.ScrollOffset = maxScroll
	}
	if t.ScrollOffset < 0 {
		t.ScrollOffset = 0
	}
	return true
}

func (t *TabBarWidget) updateAutoScrollZone(screenX int) {
	direction := t.dragScrollDirection(screenX)
	if direction == 0 {
		t.cancelAutoScroll()
		return
	}
	if direction == t.autoScrollDirection && t.autoScrollTimer != nil {
		return
	}
	t.cancelAutoScroll()
	if t.PostDragAutoScrollTick == nil {
		return
	}
	t.autoScrollDirection = direction
	t.autoScrollGeneration++
	t.armAutoScrollTick(t.autoScrollGeneration)
}

func (t *TabBarWidget) armAutoScrollTick(generation uint64) {
	delay := t.dragAutoScrollDelay
	if delay <= 0 {
		delay = 75 * time.Millisecond
	}
	post := t.PostDragAutoScrollTick
	t.autoScrollTimer = time.AfterFunc(delay, func() {
		post(generation)
	})
}

func (t *TabBarWidget) cancelAutoScroll() {
	t.autoScrollGeneration++
	if t.autoScrollTimer != nil {
		t.autoScrollTimer.Stop()
		t.autoScrollTimer = nil
	}
	t.autoScrollDirection = 0
}

func (t *TabBarWidget) HandleDragAutoScrollTick(generation uint64) bool {
	if generation != t.autoScrollGeneration {
		return false
	}
	t.autoScrollTimer = nil
	if !t.validateGestureSource() || !t.drag.Dragging() || t.autoScrollDirection == 0 {
		t.cancelAutoScroll()
		return false
	}
	if !t.scrollDragOnce(t.dragPointerX) {
		t.cancelAutoScroll()
		return false
	}
	t.drag.UpdateAt(t.dragPointerX, t.dragPointerY, t.effectiveDropTarget(t.dropTargetAt(t.dragPointerX)))
	if t.dragScrollDirection(t.dragPointerX) != t.autoScrollDirection {
		t.updateAutoScrollZone(t.dragPointerX)
	} else {
		t.armAutoScrollTick(generation)
	}
	return true
}

func (t *TabBarWidget) DropIndexAt(x, y int) int {
	if !t.GetRect().Contains(x, y) {
		return -1
	}
	localX := x - t.GetRect().X - t.renderArrowW + t.ScrollOffset
	for i, span := range t.tabSpans {
		if localX < span.start+(span.end-span.start)/2 {
			return i
		}
	}
	return len(t.Tabs)
}

func (t *TabBarWidget) baselineY() (int, bool) {
	r := t.GetRect()
	return r.Y + r.H - 1, r.H > 0
}

func (t *TabBarWidget) baselineHit(x, y int) bool {
	r := t.GetRect()
	baseline, ok := t.baselineY()
	if !ok || y != baseline || !r.Contains(x, y) {
		return false
	}
	if t.hasTabs() {
		localX := x - r.X
		for _, span := range t.tabSpans {
			if !span.active {
				continue
			}
			start := span.start - t.ScrollOffset + t.renderArrowW
			end := span.end - t.ScrollOffset + t.renderArrowW
			if localX >= max(start, t.renderArrowW) && localX < min(end, t.renderInnerRight) {
				return false
			}
		}
	}
	return true
}

func (t *TabBarWidget) clearPreviewButtonRect() {
	if t.PreviewButton != nil {
		t.PreviewButton.SetRect(Rect{})
	}
}

func (t *TabBarWidget) PreviewHintAt(x, y int) (string, int, int, bool) {
	if t.PreviewButton != nil {
		r := t.PreviewButton.GetRect()
		if r.Contains(x, y) {
			return t.PreviewHint, r.X, r.Y + 1, true
		}
	}
	return "", 0, 0, false
}
