package widgets

import (
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/gdamore/tcell/v3"
)

type TreeNode struct {
	ID                string      `json:"id"`
	Label             string      `json:"label"`
	Icon              string      `json:"icon,omitempty"`
	IconExpanded      string      `json:"-"` // replaces Icon while the node is expanded
	IconStyle         term.Style  `json:"-"`
	IconName          icons.Name  `json:"-"`
	SelectedIconStyle term.Style  `json:"-"`
	LabelIcon         string      `json:"-"`
	LabelIconStyle    term.Style  `json:"-"`
	Badge             string      `json:"badge,omitempty"`
	BadgeStyle        term.Style  `json:"-"`
	Children          []*TreeNode `json:"children,omitempty"`
	Actions           []Action    `json:"actions,omitempty"`
	Muted             bool        `json:"-"`
	// Heading rows are never selected or activated; keys skip over them.
	Heading bool `json:"-"`
	// LabelStyle overrides the label color; Muted and selection take precedence.
	LabelStyle term.Style `json:"-"`
	// MutedLabelRange identifies a half-open byte range in Label.
	MutedLabelRange [2]int `json:"-"`
	Expandable      bool   `json:"-"`
	TruncateLeft    bool   `json:"-"`

	Expanded bool `json:"-"`
	depth    int
	parent   *TreeNode
	chevronX int
	labelX   int
}

type Action struct {
	Icon    string `json:"icon"`
	Command string `json:"command"`
}

type MenuEntry struct {
	Label     string `json:"label"`
	Command   string `json:"command"`
	Separator bool   `json:"separator,omitempty"`
	// Checked is nil for indicator-free entries; non-nil reserves a check slot.
	Checked *bool `json:"checked,omitempty"`
}

type TreeConfig struct {
	Items          []*TreeNode `json:"items"`
	NodeMenu       []MenuEntry `json:"nodeMenu,omitempty"`
	MenuIcon       string      `json:"menuIcon,omitempty"`
	MenuIconPadded bool        `json:"menuIconPadded,omitempty"`
	Indent         int         `json:"indent,omitempty"`
	// ChevronCollapsed and ChevronExpanded must each be one single-width rune;
	// zero means the default triangle.
	ChevronCollapsed rune   `json:"-"`
	ChevronExpanded  rune   `json:"-"`
	ActiveID         string `json:"-"`
	EmptyText        string `json:"emptyText,omitempty"`
	SelectOnClick    bool   `json:"-"`
	// ReselectOnActivate also calls OnSelect when a click or Enter lands on
	// the row that is already selected, so the row can be opened again.
	ReselectOnActivate bool `json:"-"`
	TruncateLeft       bool `json:"truncateLeft,omitempty"` // truncate labels from the left (…tail) so the end stays visible
	// BadgeRight draws badges against the right edge instead of after the label.
	BadgeRight bool `json:"-"`
	// PlainBadges uses the row foreground for badges without an explicit style.
	PlainBadges bool `json:"-"`
	// Inset indents rows; the selection highlight still spans the full width.
	Inset int `json:"-"`
	// AlignLeaves indents rows without a chevron by its width, so their icons
	// line up with the icons of expandable rows.
	AlignLeaves bool `json:"-"`

	OnCommand          func(command string, node *TreeNode)
	OnMenu             func(entries []MenuEntry, node *TreeNode, screenX, screenY int)
	OnExpand           func(node *TreeNode)
	OnSelect           func(node *TreeNode)
	OnFocus            func()
	OnKey              func(ev *tcell.EventKey, node *TreeNode) bool
	RenderItem         func(surface Surface, node *TreeNode, idx, y, w int, selected bool)
	ActivateExpandable bool
}

type TreeWidget struct {
	BaseWidget
	Config   TreeConfig
	flatList []*TreeNode
	filter   func(*TreeNode) bool
	filtered map[*TreeNode]bool

	selected  int
	scrollTop int
	leftHeld  bool // the left button was down on the last mouse report
	activated bool // the event being handled clicked or pressed Enter on a row
	pressX    int  // where that press started
	pressY    int
	lastSel   int
	focused   bool

	scrollbar                 scrollbar
	contentX                  int
	contentY                  int
	contentW                  int
	contentH                  int
	pointerCaptureInvalidated func()
}

func NewTreeWidget(cfg TreeConfig) *TreeWidget {
	if cfg.Indent == 0 {
		cfg.Indent = 2
	} else if cfg.Indent < 0 {
		cfg.Indent = 0
	}
	t := &TreeWidget{Config: cfg}
	t.flatten()
	t.skipHeadings(true)
	return t
}

func (t *TreeWidget) Height() int { return 0 }
func (t *TreeWidget) Width() int  { return 0 }

// ContentHeight reports visible rows so scroll views can measure the tree.
func (t *TreeWidget) ContentHeight() int { return len(t.flatList) + t.BoxOverheadH() }

func (t *TreeWidget) Focusable() bool { return true }
func (t *TreeWidget) SetFocused(f bool) {
	t.focused = f
	if f && t.Config.OnFocus != nil {
		t.Config.OnFocus()
	}
}
func (t *TreeWidget) IsFocused() bool { return t.focused }

func (t *TreeWidget) Selected() *TreeNode {
	if t.selected >= 0 && t.selected < len(t.flatList) {
		return t.flatList[t.selected]
	}
	return nil
}

func (t *TreeWidget) SelectByID(id string) {
	for i, node := range t.flatList {
		if node.ID == id {
			t.selected = i
			return
		}
	}
}

func (t *TreeWidget) RevealID(id string) bool {
	for i, node := range t.flatList {
		if node.ID == id {
			t.selected = i
			t.lastSel = -1
			return true
		}
	}
	return false
}

func (t *TreeWidget) SetItems(items []*TreeNode) {
	t.Config.Items = items
	t.flatten()
	t.clampSelected()
}

// AppendItem adds a root node and flattens only that node. Callers appending to
// a long list must use this instead of rebuilding the slice for SetItems, which
// re-flattens every item and turns an append loop into O(n²).
func (t *TreeWidget) AppendItem(item *TreeNode) {
	t.Config.Items = append(t.Config.Items, item)
	if t.filter != nil {
		t.flatten()
	} else {
		t.flattenNode(item, 0)
	}
	t.clampSelected()
}

func (t *TreeWidget) SetActiveID(id string) {
	t.Config.ActiveID = id
}

// CollapseAll closes every materialized branch while preserving the selected
// node when it remains visible. A selection hidden inside a collapsed branch
// falls back to the first visible row instead of drifting by numeric index.
func (t *TreeWidget) CollapseAll() {
	selectedID := t.selectedID()
	setTreeExpanded(t.Config.Items, false)
	t.flatten()
	t.restoreVisibleSelection(selectedID)
}

// ExpandAll opens every branch currently represented in the model. Lazy trees
// load one newly revealed level without recursively walking newly loaded nodes.
func (t *TreeWidget) ExpandAll() {
	t.ExpandAllWhere(func(*TreeNode) bool { return true })
}

func (t *TreeWidget) ExpandAllWhere(include func(*TreeNode) bool) {
	selectedID := t.selectedID()
	nodes := materializedTreeNodes(t.Config.Items)
	for _, node := range nodes {
		if !node.isExpandable() || !include(node) {
			continue
		}
		node.Expanded = true
		if len(node.Children) == 0 && t.Config.OnExpand != nil {
			t.Config.OnExpand(node)
		}
	}
	t.flatten()
	t.restoreVisibleSelection(selectedID)
}

func (t *TreeWidget) selectedID() string {
	if node := t.Selected(); node != nil {
		return node.ID
	}
	return ""
}

func (t *TreeWidget) restoreVisibleSelection(id string) {
	t.selected = 0
	if id == "" {
		t.clampSelected()
		return
	}
	for i, node := range t.flatList {
		if node.ID == id {
			t.selected = i
			return
		}
	}
	t.clampSelected()
}

func setTreeExpanded(nodes []*TreeNode, expanded bool) {
	for _, node := range nodes {
		if node.isExpandable() {
			node.Expanded = expanded
		}
		setTreeExpanded(node.Children, expanded)
	}
}

func materializedTreeNodes(nodes []*TreeNode) []*TreeNode {
	var result []*TreeNode
	for _, node := range nodes {
		result = append(result, node)
		result = append(result, materializedTreeNodes(node.Children)...)
	}
	return result
}

func (t *TreeWidget) Reload() {
	expanded := map[string]bool{}
	t.CollectExpanded(expanded)
	for _, root := range t.Config.Items {
		if root.Expanded && t.Config.OnExpand != nil {
			t.Config.OnExpand(root)
		}
	}
	t.RestoreExpanded(expanded)
	t.clampSelected()
}

func (t *TreeWidget) CollectExpanded(out map[string]bool) {
	t.collectExpanded(t.Config.Items, out)
}

func (t *TreeWidget) RestoreExpanded(expanded map[string]bool) {
	for _, root := range t.Config.Items {
		t.restoreExpanded(root, expanded, true)
	}
	t.flatten()
}

// RestoreExpandedSilent restores expansion without firing OnExpand — reconcile would loop otherwise.
func (t *TreeWidget) RestoreExpandedSilent(expanded map[string]bool) {
	for _, root := range t.Config.Items {
		t.restoreExpanded(root, expanded, false)
	}
	t.flatten()
}

func (t *TreeWidget) collectExpanded(nodes []*TreeNode, out map[string]bool) {
	for _, node := range nodes {
		if node.Expanded {
			out[node.ID] = true
			t.collectExpanded(node.Children, out)
		}
	}
}

func (t *TreeWidget) restoreExpanded(node *TreeNode, expanded map[string]bool, notify bool) {
	for _, child := range node.Children {
		if expanded[child.ID] && child.isExpandable() {
			child.Expanded = true
			if notify && t.Config.OnExpand != nil {
				t.Config.OnExpand(child)
			}
			t.restoreExpanded(child, expanded, notify)
		}
	}
}

// SetFilter searches materialized nodes only, revealing ancestors without
// changing expansion state or invoking lazy loading.
func (t *TreeWidget) SetFilter(match func(*TreeNode) bool) {
	selectedID := t.selectedID()
	t.filter = match
	t.flatten()
	t.restoreVisibleSelection(selectedID)
	t.lastSel = -1
}

func (t *TreeWidget) flatten() {
	t.filtered = nil
	if t.filter != nil {
		t.filtered = make(map[*TreeNode]bool)
		var include func(*TreeNode) bool
		include = func(node *TreeNode) bool {
			visible := t.filter(node)
			for _, child := range node.Children {
				visible = include(child) || visible
			}
			t.filtered[node] = visible
			return visible
		}
		for _, root := range t.Config.Items {
			include(root)
		}
	}
	t.flatList = nil
	for _, root := range t.Config.Items {
		t.flattenNode(root, 0)
	}
}

func (t *TreeWidget) flattenNode(node *TreeNode, depth int) {
	if t.filter != nil && !t.filtered[node] {
		return
	}
	node.depth = depth
	t.flatList = append(t.flatList, node)
	if (node.Expanded || t.filter != nil) && len(node.Children) > 0 {
		for _, child := range node.Children {
			child.parent = node
			t.flattenNode(child, depth+1)
		}
	}
}

func (t *TreeWidget) clampSelected() {
	if t.selected >= len(t.flatList) {
		t.selected = len(t.flatList) - 1
	}
	if t.selected < 0 {
		t.selected = 0
	}
	t.skipHeadings(true)
}

func (t *TreeWidget) skipHeadings(forward bool) {
	for _, dir := range []bool{forward, !forward} {
		for i := t.selected; i >= 0 && i < len(t.flatList); {
			if !t.flatList[i].Heading {
				t.selected = i
				return
			}
			if dir {
				i++
			} else {
				i--
			}
		}
	}
}

func (t *TreeWidget) ensureVisible(visibleH int) {
	if t.selected != t.lastSel {
		t.lastSel = t.selected
		if t.selected < t.scrollTop {
			t.scrollTop = t.selected
		}
		if t.selected >= t.scrollTop+visibleH {
			t.scrollTop = t.selected - visibleH + 1
		}
	}
}

func (t *TreeWidget) Render(surface Surface) {
	surface = t.RenderBox(surface)
	w, h := surface.Size()
	t.contentH = h
	surface.Fill(term.Cell{Ch: ' '})

	t.contentX, t.contentY = t.contentOrigin()

	if h <= 0 || w <= 0 {
		_, invalidated := t.scrollbar.Render(surface, scrollbarGeometry{}, newScrollRange(0, len(t.flatList), t.scrollTop))
		t.notifyPointerCaptureInvalidated(invalidated)
		return
	}

	if len(t.flatList) == 0 && t.Config.EmptyText != "" {
		surface.DrawText(1, 0, t.Config.EmptyText, w, term.StyleDefault)
	}

	rangeModel := newScrollRange(h, len(t.flatList), t.scrollTop)
	t.scrollTop = rangeModel.offset

	t.ensureVisible(h)
	rangeModel = newScrollRange(h, len(t.flatList), t.scrollTop)
	t.scrollTop = rangeModel.offset

	t.contentW = w
	if rangeModel.visible() {
		t.contentW = w - 1
	}
	for i := range h {
		idx := t.scrollTop + i
		if idx >= len(t.flatList) {
			break
		}
		node := t.flatList[idx]
		t.renderNode(surface, node, idx, i, t.contentW)
	}

	geometry := scrollbarGeometry{
		localTrack: Rect{X: w - 1, Y: 0, W: 1, H: h},
		hitTrack:   Rect{X: t.contentX + w - 1, Y: t.contentY, W: 1, H: h},
	}
	_, invalidated := t.scrollbar.Render(surface, geometry, rangeModel)
	t.notifyPointerCaptureInvalidated(invalidated)
}

func (t *TreeWidget) menuIconWidth() int {
	if len(t.Config.NodeMenu) == 0 {
		return 0
	}
	label := t.Config.MenuIcon
	if label == "" {
		label = string(icons.Rune(icons.More))
	}
	var box *BoxModel
	if t.Config.MenuIconPadded {
		box = &BoxModel{PaddingLeft: 1, PaddingRight: 1}
	} else {
		box = &BoxModel{PaddingLeft: 0, PaddingRight: 0}
	}
	dd := NewDropdownWidget(DropdownConfig{Label: label, Box: box})
	w := dd.Width()
	if !t.Config.MenuIconPadded {
		w++
	}
	return w
}

func (t *TreeWidget) rightSideWidth(node *TreeNode) int {
	rw := t.menuIconWidth()
	for i, action := range node.Actions {
		rw += textwidth.String(action.Icon)
		if i > 0 {
			rw++
		}
	}
	return rw
}

func (t *TreeWidget) renderNode(surface Surface, node *TreeNode, idx, y, w int) {
	node.chevronX = -1
	node.labelX = -1
	if t.Config.RenderItem != nil {
		t.Config.RenderItem(surface, node, idx, y, w, idx == t.selected)
		return
	}

	style := term.StyleDefault
	if idx == t.selected && t.focused {
		style = term.StyleSidebarSelected
	} else if t.Config.ActiveID != "" && node.ID == t.Config.ActiveID {
		style = term.StyleSidebarSelected
	}

	for x := range w {
		surface.SetCell(x, y, term.Cell{Ch: ' ', Style: style})
	}

	maxX := w - 2 - t.rightSideWidth(node)

	x := t.Config.Inset + node.depth*t.Config.Indent

	hasChildren := len(node.Children) > 0 || node.Expandable
	if hasChildren {
		chevron := t.Config.ChevronCollapsed
		if chevron == 0 {
			chevron = icons.Rune(icons.ChevronRight)
		}
		if node.Expanded || t.filter != nil && len(node.Children) > 0 {
			chevron = t.Config.ChevronExpanded
			if chevron == 0 {
				chevron = icons.Rune(icons.ChevronDown)
			}
		}
		if x < w {
			surface.SetCell(x, y, term.Cell{Ch: chevron, Style: style})
			node.chevronX = t.contentX + x
		}
		x++
		if x < w {
			surface.SetCell(x, y, term.Cell{Ch: ' ', Style: style})
		}
		x++
	} else if t.Config.AlignLeaves {
		x += 2
	}

	icon := node.Icon
	if node.Expanded && node.IconExpanded != "" {
		icon = node.IconExpanded
	}
	if node.IconName != "" {
		if glyph := icons.Active(node.IconName); glyph != "" {
			icon = glyph
		}
	}
	if icon != "" {
		iconStyle := node.IconStyle
		if idx == t.selected {
			iconStyle = node.SelectedIconStyle
		}
		if iconStyle == term.StyleDefault {
			iconStyle = style
		}
		x = drawRunesClippedOn(surface, x, y, maxX, []rune(icon), iconStyle, style)
		if x < maxX {
			surface.SetCell(x, y, term.Cell{Ch: ' ', Style: style})
			x++
		}
	}

	if node.LabelIcon != "" {
		labelIconStyle := node.LabelIconStyle
		if labelIconStyle == term.StyleDefault || idx == t.selected {
			labelIconStyle = style
		}
		x = drawRunesClippedOn(surface, x, y, maxX, []rune(node.LabelIcon), labelIconStyle, style)
		if x < maxX {
			surface.SetCell(x, y, term.Cell{Ch: ' ', Style: style})
			x++
		}
	}

	labelStyle := style
	// Keyed off the highlight actually drawn, not the selected index: an
	// unfocused selection draws none, and should keep its own label color.
	if style != term.StyleSidebarSelected {
		switch {
		case node.Muted:
			labelStyle = term.StyleMuted
		case node.LabelStyle != term.StyleDefault:
			labelStyle = node.LabelStyle
		}
	}
	label := node.Label
	badgeW := 0
	if t.Config.BadgeRight && node.Badge != "" {
		gap := 0
		if len(node.Actions) > 0 {
			gap = 1
		}
		badgeW = rightBadgeWidth(maxX-x, textwidth.GraphemeWidth(label), textwidth.String(node.Badge), gap)
		if badgeW > 0 {
			maxX -= badgeW + gap
		}
	}
	muted := node.MutedLabelRange
	if style == term.StyleSidebarSelected {
		muted = [2]int{}
	}
	if t.Config.TruncateLeft || node.TruncateLeft {
		label = truncateLabelLeft(label, maxX-x)
		if label != node.Label && muted[1] > muted[0] {
			shift := len(node.Label) - len(label)
			muted = [2]int{max(len("…"), muted[0]-shift), muted[1] - shift}
		}
	}
	node.labelX = t.contentX + x
	x = drawLabelClipped(surface, x, y, maxX, label, labelStyle, muted)

	if node.Badge != "" && !t.Config.BadgeRight {
		x++
		drawRunesClipped(surface, x, y, maxX, []rune(node.Badge), t.badgeStyle(node, idx, style))
	}

	rightX := w - 2

	if len(t.Config.NodeMenu) > 0 {
		label := t.Config.MenuIcon
		if label == "" {
			if len(node.Children) > 0 {
				label = string(icons.Rune(icons.More))
			} else {
				label = "⋯"
			}
		}
		var box *BoxModel
		if t.Config.MenuIconPadded {
			box = &BoxModel{PaddingLeft: 1, PaddingRight: 1}
		} else {
			box = &BoxModel{PaddingLeft: 0, PaddingRight: 0}
		}
		dd := NewDropdownWidget(DropdownConfig{Label: label, Style: style, Box: box})
		dw := dd.Width()
		ddX := rightX - dw + 1
		dd.SetRect(Rect{X: ddX, Y: y, W: dw, H: 1})
		ddSurface := surface.Sub(Rect{X: ddX, Y: y, W: dw, H: 1})
		dd.Render(ddSurface)
		rightX -= dw
		if !t.Config.MenuIconPadded {
			if rightX >= 0 && rightX < w {
				surface.SetCell(rightX, y, term.Cell{Ch: ' ', Style: style})
			}
			rightX--
		}
	}

	actionStyle := style
	if node.Muted && idx != t.selected {
		actionStyle = term.StyleMuted
	}
	for i := len(node.Actions) - 1; i >= 0; i-- {
		action := node.Actions[i]
		iconRunes := []rune(action.Icon)
		for j := len(iconRunes) - 1; j >= 0; j-- {
			cw := textwidth.Rune(iconRunes[j])
			// Icons are laid out right to left, so a fullwidth rune starts one
			// column further left than the cursor.
			startX := rightX - cw + 1
			if startX >= 0 && startX < w {
				surface.SetCell(startX, y, term.Cell{Ch: iconRunes[j], Style: actionStyle})
			}
			rightX -= cw
		}
		if i > 0 {
			if rightX >= 0 && rightX < w {
				surface.SetCell(rightX, y, term.Cell{Ch: ' ', Style: style})
			}
			rightX--
		}
	}

	if badgeW > 0 {
		if len(node.Actions) > 0 {
			rightX--
		}
		if bx := rightX - badgeW + 1; bx >= x {
			drawRunesClipped(surface, bx, y, rightX+1, []rune(node.Badge), t.badgeStyle(node, idx, style))
		}
	}
}

const minTruncatedBadgeWidth = 3

func rightBadgeWidth(space, labelW, badgeW, gap int) int {
	if labelW+badgeW+gap <= space {
		return badgeW
	}
	room := space - min(labelW, space/2) - gap
	switch {
	case room >= badgeW:
		return badgeW
	case room >= minTruncatedBadgeWidth:
		return room
	}
	return 0
}

func (t *TreeWidget) badgeStyle(node *TreeNode, idx int, rowStyle term.Style) term.Style {
	if t.Config.PlainBadges {
		if node.BadgeStyle == term.StyleDefault || rowStyle == term.StyleSidebarSelected {
			return rowStyle
		}
		return node.BadgeStyle
	}
	if idx == t.selected {
		return rowStyle
	}
	if node.BadgeStyle == term.StyleDefault {
		return term.StyleMuted
	}
	return node.BadgeStyle
}

func (t *TreeWidget) HandleEvent(ev tcell.Event) EventResult {
	if newTop, result := t.scrollbar.HandleEvent(ev); result != EventIgnored {
		t.scrollTop = newTop
		return result
	}

	prev := t.selected
	t.activated = false
	var result EventResult
	switch tev := ev.(type) {
	case *tcell.EventMouse:
		result = t.handleMouse(tev)
	case *tcell.EventKey:
		result = t.handleKey(tev)
	default:
		return EventIgnored
	}
	if t.selected != prev {
		t.skipHeadings(t.selected > prev)
	}
	reselected := t.activated && t.Config.ReselectOnActivate && t.Selected() != nil
	if (t.selected != prev || reselected) && t.Config.OnSelect != nil {
		t.Config.OnSelect(t.Selected())
	}
	return result
}

func (t *TreeWidget) CancelPointerCapture() bool {
	canceled := t.scrollbar.cancel()
	if canceled && t.pointerCaptureInvalidated != nil {
		t.pointerCaptureInvalidated()
	}
	return canceled
}

func (t *TreeWidget) OwnsPointerCapture() bool {
	return t.scrollbar.isDragging()
}

func (t *TreeWidget) InvalidatePointerInteraction() bool {
	return t.CancelPointerCapture()
}

func (t *TreeWidget) SetPointerCaptureInvalidated(invalidated func()) {
	t.pointerCaptureInvalidated = invalidated
}

func (t *TreeWidget) notifyPointerCaptureInvalidated(invalidated bool) {
	if invalidated && t.pointerCaptureInvalidated != nil {
		t.pointerCaptureInvalidated()
	}
}

func (t *TreeWidget) handleMouse(ev *tcell.EventMouse) EventResult {
	btn := ev.Buttons()
	mx, my := ev.Position()
	// Terminals keep reporting a held button as the pointer moves. Those
	// reports come from a new position; acting on them toggled a held folder
	// over and over and opened every row the pointer crossed.
	moved := t.leftHeld && (mx != t.pressX || my != t.pressY)
	fresh := btn&tcell.Button1 != 0 && !t.leftHeld
	t.leftHeld = btn&tcell.Button1 != 0
	if t.leftHeld && !moved {
		t.pressX, t.pressY = mx, my
	}
	r := t.rect
	if mx < r.X || mx >= r.X+r.W || my < r.Y || my >= r.Y+r.H {
		return EventIgnored
	}

	if btn&tcell.WheelUp != 0 {
		t.scrollTop -= 3
		if t.scrollTop < 0 {
			t.scrollTop = 0
		}
		return EventConsumed
	}
	if btn&tcell.WheelDown != 0 {
		max := len(t.flatList) - r.H
		if max < 0 {
			max = 0
		}
		t.scrollTop += 3
		if t.scrollTop > max {
			t.scrollTop = max
		}
		return EventConsumed
	}

	idx := t.scrollTop + (my - t.contentY)
	if idx < 0 || idx >= len(t.flatList) {
		return EventIgnored
	}
	if t.flatList[idx].Heading {
		return EventConsumed
	}

	if btn&tcell.Button2 != 0 {
		t.selected = idx
		if t.Config.OnMenu != nil {
			t.Config.OnMenu(t.Config.NodeMenu, t.flatList[idx], mx, my)
		}
		return EventConsumed
	}

	if btn&tcell.Button1 != 0 {
		if moved {
			return EventConsumed
		}
		node := t.flatList[idx]
		t.selected = idx

		menuW := t.menuIconWidth()
		if menuW > 0 && mx >= t.contentX+t.contentW-menuW {
			if t.Config.OnMenu != nil {
				t.Config.OnMenu(t.Config.NodeMenu, node, mx, my)
			}
			return EventConsumed
		}

		rightX := t.contentX + t.contentW - 2 - t.menuIconWidth()
		for i := len(node.Actions) - 1; i >= 0; i-- {
			action := node.Actions[i]
			iconW := textwidth.String(action.Icon)
			actionX := rightX - iconW + 1
			if mx >= actionX && mx <= rightX {
				if t.Config.OnCommand != nil {
					t.Config.OnCommand(action.Command, node)
				}
				return EventConsumed
			}
			rightX = actionX - 1
			if i > 0 {
				rightX--
			}
		}

		t.activated = fresh
		if !t.Config.SelectOnClick {
			if t.Config.ActivateExpandable && node.isExpandable() {
				if mx == node.chevronX {
					t.toggleExpandedSelected()
				} else if t.Config.OnCommand != nil {
					t.Config.OnCommand("activate", node)
				}
			} else {
				t.ActivateSelected()
			}
		}
		return EventConsumed
	}

	return EventIgnored
}

func (t *TreeWidget) handleKey(ev *tcell.EventKey) EventResult {
	if ev.Modifiers() == tcell.ModAlt && (ev.Key() == tcell.KeyLeft || ev.Key() == tcell.KeyRight) {
		return EventIgnored
	}
	switch ev.Key() {
	case tcell.KeyHome:
		t.selected = 0
		return EventConsumed
	case tcell.KeyEnd:
		t.selected = max(0, len(t.flatList)-1)
		return EventConsumed
	case tcell.KeyPgUp, tcell.KeyPgDn:
		if len(t.flatList) > 0 {
			step := max(1, t.contentH)
			if ev.Key() == tcell.KeyPgUp {
				t.selected = max(0, t.selected-step)
			} else {
				t.selected = min(len(t.flatList)-1, t.selected+step)
			}
		}
		return EventConsumed
	case tcell.KeyUp:
		if t.selected > 0 {
			t.selected--
		}
		return EventConsumed
	case tcell.KeyDown:
		if t.selected < len(t.flatList)-1 {
			t.selected++
		}
		return EventConsumed
	case tcell.KeyLeft:
		t.collapseOrParent()
		return EventConsumed
	case tcell.KeyRight:
		t.expandOrChild()
		return EventConsumed
	case tcell.KeyEnter:
		if ev.Modifiers()&tcell.ModShift != 0 {
			if t.Config.OnMenu != nil && t.selected >= 0 && t.selected < len(t.flatList) {
				t.Config.OnMenu(t.Config.NodeMenu, t.flatList[t.selected], t.contentX, t.contentY+t.selected-t.scrollTop)
			}
			return EventConsumed
		}
		t.activated = true
		if t.Config.ActivateExpandable {
			t.activateSelectedNode()
		} else {
			t.ActivateSelected()
		}
		return EventConsumed
	case tcell.KeyRune:
		if t.Config.OnKey != nil && t.Config.OnKey(ev, t.Selected()) {
			return EventConsumed
		}
		switch term.KeyRune(ev) {
		case 'j':
			if t.selected < len(t.flatList)-1 {
				t.selected++
			}
			return EventConsumed
		case 'k':
			if t.selected > 0 {
				t.selected--
			}
			return EventConsumed
		case 'l':
			t.expandOrChild()
			return EventConsumed
		case 'h':
			t.collapseOrParent()
			return EventConsumed
		}
		if term.KeyRune(ev) == ' ' {
			t.ActivateSelected()
			return EventConsumed
		}
		if t.handleShortcutKey(term.KeyRune(ev)) == EventConsumed {
			return EventConsumed
		}
	}
	return EventIgnored
}

func (t *TreeWidget) handleShortcutKey(r rune) EventResult {
	node := t.Selected()
	if node == nil {
		return EventIgnored
	}
	for _, action := range node.Actions {
		iconRunes := []rune(action.Icon)
		if len(iconRunes) == 1 && iconRunes[0] == r {
			if t.Config.OnCommand != nil {
				t.Config.OnCommand(action.Command, node)
			}
			return EventConsumed
		}
	}
	return EventIgnored
}

func (n *TreeNode) LabelX() int { return n.labelX }

func (n *TreeNode) isExpandable() bool {
	return len(n.Children) > 0 || n.Expandable
}

func (t *TreeWidget) FlatList() []*TreeNode  { return t.flatList }
func (t *TreeWidget) SelectedIndex() int     { return t.selected }
func (t *TreeWidget) SetSelectedIndex(i int) { t.selected = i; t.clampSelected() }
func (t *TreeWidget) ScrollTop() int         { return t.scrollTop }
func (t *TreeWidget) ItemCount() int         { return len(t.flatList) }

func (t *TreeWidget) ActivateSelected() {
	if t.selected < 0 || t.selected >= len(t.flatList) {
		return
	}
	node := t.flatList[t.selected]
	if node.isExpandable() {
		t.toggleExpandedSelected()
	} else if t.Config.OnCommand != nil {
		t.Config.OnCommand("activate", node)
	}
}

func (t *TreeWidget) toggleExpandedSelected() {
	if t.selected < 0 || t.selected >= len(t.flatList) {
		return
	}
	node := t.flatList[t.selected]
	if !node.isExpandable() {
		return
	}
	node.Expanded = !node.Expanded
	if node.Expanded && t.Config.OnExpand != nil {
		t.Config.OnExpand(node)
	}
	t.flatten()
}

func (t *TreeWidget) activateSelectedNode() {
	if t.selected < 0 || t.selected >= len(t.flatList) || t.Config.OnCommand == nil {
		return
	}
	t.Config.OnCommand("activate", t.flatList[t.selected])
}

func (t *TreeWidget) collapseOrParent() {
	if t.selected < 0 || t.selected >= len(t.flatList) {
		return
	}
	node := t.flatList[t.selected]
	if node.isExpandable() && node.Expanded {
		node.Expanded = false
		t.flatten()
		return
	}
	if node.parent != nil {
		for i, n := range t.flatList {
			if n == node.parent {
				t.selected = i
				return
			}
		}
	}
}

func (t *TreeWidget) expandOrChild() {
	if t.selected < 0 || t.selected >= len(t.flatList) {
		return
	}
	node := t.flatList[t.selected]
	if node.isExpandable() && !node.Expanded {
		node.Expanded = true
		if t.Config.OnExpand != nil {
			t.Config.OnExpand(node)
		}
		t.flatten()
		return
	}
	if node.Expanded && t.selected+1 < len(t.flatList) {
		t.selected++
	}
}
