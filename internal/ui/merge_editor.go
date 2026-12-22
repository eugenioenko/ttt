package ui

import (
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/scm"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type MergeEditorWidget struct {
	BaseWidget
	splits        mergeSplits
	borders       *term.BorderSet
	preview       *EditorPaneWidget
	projection    mergeProjection
	session       *mergeSession
	sources       [2]*EditorPaneWidget
	result        *EditorPaneWidget
	View          string
	Identity      string
	active, focus int
	confirm       func(string, func())
	captured      *EditorPaneWidget
	finish        *widgets.ButtonWidget
	reset         *widgets.ButtonWidget
	acceptAll     [2]*widgets.ButtonWidget
}

func (g *EditorGroupWidget) EndMerge() {
	if t := g.activeTab(); t != nil && t.Merge != nil {
		t.Merge.close()
		t.Merge = nil
	}
}
func (g *EditorGroupWidget) FinishFileMerge(path, identity string) {
	i := g.workingFileTabIndex(path)
	if i < 0 {
		return
	}
	t := &g.tabs[i]
	t.setConflicted(false, 0)
	if t.Merge != nil && t.Merge.Identity == identity {
		t.Merge.close()
		t.Merge = nil
	}
}

func (g *EditorGroupWidget) visualMerge() *MergeEditorWidget {
	if m := g.MergeEditor(); m != nil && m.View != config.MergeText && g.ActiveBuffer() == m.session.buf {
		return m
	}
	return nil
}
func (g *EditorGroupWidget) StepMergeFocus(direction int, entering bool) bool {
	m := g.visualMerge()
	return m != nil && m.stepFocus(direction, entering)
}

func (m *MergeEditorWidget) stepFocus(direction int, entering bool) bool {
	order := [3]int{0, 1, 2}
	if m.View == config.MergeThree {
		order = [3]int{0, 2, 1}
	}
	index := slices.Index(order[:], m.focus) + direction
	if entering {
		index = 0
		if direction < 0 {
			index = len(order) - 1
		}
	}
	if index < 0 || index >= len(order) {
		return false
	}
	m.focus = order[index]
	return true
}

func (g *EditorGroupWidget) HasTextMerge() bool {
	t := g.activeTab()
	return t != nil && !t.conflictUnsupported && g.CanCheckTextConflict()
}

func (g *EditorGroupWidget) CanCheckTextConflict() bool {
	t := g.activeTab()
	if t == nil || t.Buf == nil || t.Content != nil || t.Virtual || t.ReadOnly || t.Diff != nil || g.visualMerge() != nil {
		return false
	}
	return t.Merge != nil || t.conflictUnsupported || (t.conflictPath != "" && t.conflictPath == t.FilePath) || len(g.Editor.conflictBlocks()) > 0
}
func (g *EditorGroupWidget) MergeEditor() *MergeEditorWidget {
	if t := g.activeTab(); t != nil {
		return t.Merge
	}
	return nil
}

func (g *EditorGroupWidget) OpenMerge(inputs scm.ConflictInputs, view string, confirm func(string, func()), complete func()) bool {
	t := g.activeTab()
	if t == nil || t.ReadOnly || t.Buf == nil || t.Content != nil || t.Virtual {
		return false
	}
	if t.Merge != nil && t.Merge.Identity == inputs.Identity && g.SwitchMergeView(view) {
		return true
	}
	session, lines := newMergeSession(t.Buf, inputs)
	if session == nil {
		return false
	}
	if t.Merge != nil {
		t.Merge.close()
	}
	if t.Diff != nil {
		g.DisableInlineDiff(t.FilePath)
	}
	m := &MergeEditorWidget{splits: newMergeSplits(), borders: g.Borders, session: session, result: g.Editor, View: view, Identity: inputs.Identity, focus: 2, confirm: confirm}
	m.finish = widgets.NewButtonWidget(widgets.ButtonConfig{Label: i18n.Text("merge.finish"), Variant: widgets.ButtonFilled, OnClick: complete})
	m.reset = widgets.NewButtonWidget(widgets.ButtonConfig{Icon: icons.Undo, Variant: widgets.ButtonFilled, OnClick: func() { m.chooseAll(0) }})
	m.preview = newReadOnlyPane()
	m.preview.ReadOnly = false
	m.preview.Undo = nil
	m.preview.TabSize = t.TabSize
	m.preview.UseTabs = t.UseTabs
	if g.SyntaxHighlight {
		m.preview.Highlighter = highlight.New(t.FilePath)
	}
	m.project()
	fillers := session.sourceFillers(lines)
	for side := range m.sources {
		m.acceptAll[side] = widgets.NewButtonWidget(widgets.ButtonConfig{
			Icon:    icons.MergeUnchecked,
			Box:     &widgets.BoxModel{PaddingRight: 1},
			OnClick: func() { m.chooseAll(1 << side) },
		})
		p := newReadOnlyPane()
		p.Buf.SetLines(lines[side])
		if g.SyntaxHighlight {
			p.Highlighter = highlight.NewForLines(t.FilePath, p.Buf.Lines)
		}
		o := NewAnnotationOverlay()
		o.Fillers = fillers[side]
		for _, b := range session.blocks {
			for line := b.anchors[side]; line < b.anchors[side]+max(1, len(b.sides[side])); line++ {
				o.LineBg[line] = term.StyleDiffAdded
			}
		}
		p.SetDiffOverlay(o)
		p.BookmarkOverlay = func(line int) (Bookmark, bool) {
			i, ok := session.sourceBlock(side, line)
			if !ok || line != session.blocks[i].anchors[side] {
				return Bookmark{}, false
			}
			icon := icons.MergeUnchecked
			if session.blocks[i].includesSide(side) {
				icon = icons.MergeChecked
			}
			return Bookmark{Icon: icons.Rune(icon), Style: term.StyleDefault}, true
		}
		p.OnGutterClick = func(line int) bool {
			i, ok := session.sourceBlock(side, line)
			if ok {
				m.flushProjection()
				m.active = i
				m.toggle(side)
			}
			return ok
		}
		m.sources[side] = p
	}
	t.Merge = m
	t.Preview = false
	m.selectTextBlock()
	return true
}

func (g *EditorGroupWidget) SwitchMergeView(view string) bool {
	m := g.MergeEditor()
	if m == nil {
		return false
	}
	m.flushProjection()
	m.session.sync()
	if !m.session.valid && view != config.MergeText {
		return false
	}
	m.CancelPointerCapture()
	previous := m.View
	m.View = view
	if view != config.MergeText {
		m.project()
		if previous == config.MergeText {
			m.selectTextBlock()
		}
	} else if previous != view && m.session.valid && m.active < len(m.session.blocks) {
		g.GoToLine(m.session.blocks[m.active].start + 1)
	}
	return true
}

func (m *MergeEditorWidget) selectTextBlock() {
	i := 0
	for j, b := range m.session.blocks {
		if b.start > m.result.Cursor.Line {
			break
		}
		i = j
	}
	m.selectBlock(i, true)
}

func (m *MergeEditorWidget) close() {
	m.CancelPointerCapture()
	m.preview.Highlighter.Close()
	for _, p := range m.sources {
		p.Highlighter.Close()
	}
}
func (m *MergeEditorWidget) Remaining() int { return m.session.remaining() }
func (m *MergeEditorWidget) CanComplete() bool {
	m.flushProjection()
	if m.View != config.MergeText {
		m.session.sync()
		return m.session.valid
	}
	for i, line := range m.session.buf.Lines {
		if k := gitMarker(line, m.session.markerSize); k == '<' || k == '>' || k == '|' || alternateConflictAt(m.session.buf.Lines, i, m.session.markerSize) {
			return false
		}
	}
	return true
}
func (m *MergeEditorWidget) pane(i int) *EditorPaneWidget {
	if i == 2 {
		return m.preview
	}
	return m.sources[i]
}
func (m *MergeEditorWidget) selectBlock(i int, reveal bool) {
	m.session.sync()
	if !m.session.valid || i < 0 || i >= len(m.session.blocks) {
		return
	}
	m.active = i
	b := m.session.blocks[i]
	for k := range 3 {
		p := m.pane(k)
		line := m.projection.blocks[i].start
		if k < 2 {
			line = b.anchors[k]
		}
		p.Cursor.Line, p.Cursor.Col = min(line, len(p.Buf.Lines)-1), 0
		if reveal {
			l := p.layout()
			row, _ := l.rowOf(p.Cursor.Line, 0)
			p.setTopRow(l, row-2)
		}
	}
}
func (m *MergeEditorWidget) Navigate(delta int) {
	if n := len(m.session.blocks); n > 0 {
		m.selectBlock((m.active+n+delta)%n, true)
	}
}
func (m *MergeEditorWidget) toggle(side int) {
	if m.active >= len(m.session.blocks) {
		return
	}
	c := m.session.blocks[m.active].choice
	c = (c & (mergeCurrent | mergeIncoming)) ^ (1 << side)
	m.choose(c)
}
func (m *MergeEditorWidget) ApplyAction(id string) {
	m.flushProjection()
	switch id {
	case "focusNext":
		if !m.stepFocus(1, false) {
			m.stepFocus(1, true)
		}
	case "incoming":
		m.toggle(0)
	case "current":
		m.toggle(1)
	case "acceptAllIncoming":
		m.chooseAll(mergeIncoming)
	case "acceptAllCurrent":
		m.chooseAll(mergeCurrent)
	case "reset":
		m.chooseAll(0)
	case "neither":
		m.choose(mergeNeither)
	case "manual":
		m.choose(mergeManual)
	case "swap":
		if m.active < len(m.session.blocks) {
			c := m.session.blocks[m.active].choice
			if c&(mergeIncoming|mergeCurrent) == mergeIncoming|mergeCurrent {
				m.choose(c ^ mergeReverse)
			}
		}
	}
}
func (m *MergeEditorWidget) choose(c mergeChoice) {
	s := m.session
	s.sync()
	i := m.active
	if !s.valid || i >= len(s.blocks) {
		return
	}
	ver := s.buf.Version()
	apply := func() {
		if m.result.Buf != s.buf || ver != s.buf.Version() {
			return
		}
		if cmd := s.edit(i, c); cmd != nil {
			m.result.ExecCommand(cmd)
			m.project()
			m.focus = 2
			m.selectBlock(i, false)
		}
	}
	if (s.blocks[i].custom || s.blocks[i].choice == mergeManual) && c != mergeManual {
		m.confirm(i18n.Text("merge.confirm"), apply)
		return
	}
	apply()
}

func (m *MergeEditorWidget) chooseAll(choice mergeChoice) {
	m.flushProjection()
	s := m.session
	s.sync()
	if !s.valid || m.View == config.MergeText {
		return
	}
	edit, confirm := s.editAll(choice)
	if edit == nil {
		return
	}
	version := s.buf.Version()
	apply := func() {
		if m.result.Buf != s.buf || s.buf.Version() != version || m.View == config.MergeText {
			return
		}
		m.result.ExecCommand(edit)
		m.project()
	}
	if confirm {
		if m.confirm != nil {
			m.confirm(i18n.Text("merge.confirmAll"), apply)
		}
		return
	}
	apply()
}

func (m *MergeEditorWidget) CanReset() bool {
	m.session.sync()
	return m.View != config.MergeText && m.session.valid && slices.ContainsFunc(m.session.blocks, func(b mergeBlock) bool {
		return b.choice != 0 || b.custom
	})
}

func placeMergeHeaderButton(s Surface, x int, button *widgets.ButtonWidget) Surface {
	w := button.Width()
	surface := s.Sub(Rect{X: x, W: w, H: 1})
	col, row := surface.Origin()
	button.SetRect(Rect{X: col, Y: row, W: w, H: 1})
	return surface
}

func (m *MergeEditorWidget) Render(s Surface) {
	r := m.GetRect()
	m.flushProjection()
	m.project()
	rects := m.layoutPanes(s)
	m.finish.SetRect(Rect{})
	m.reset.SetRect(Rect{})
	for _, button := range m.acceptAll {
		button.SetRect(Rect{})
	}
	labels := [3]string{i18n.Text("conflict.incoming"), i18n.Text("conflict.current"), i18n.Text("merge.result")}
	for k, box := range rects {
		p := m.pane(k)
		p.GutterStyle = m.result.GutterStyle
		p.MouseScrollLines = m.result.MouseScrollLines
		p.SetRect(Rect{X: r.X + box.X, Y: r.Y + box.Y + 1, W: box.W, H: max(0, box.H-1)})
		if box.W <= 0 || box.H <= 0 {
			continue
		}
		title := labels[k]
		if k < 2 && m.session.labels[k] != "" {
			title += " (" + m.session.labels[k] + ")"
		}
		p.Passive = m.focus != k || m.result.Passive
		sub := s.Sub(box)
		sub.ClearRect(0, 0, box.W, 1, term.StyleDefault)
		if k < 2 {
			button := m.acceptAll[k]
			button.Config.Icon = icons.MergeUnchecked
			button.Disabled = len(m.session.blocks) == 0
			if !button.Disabled && !slices.ContainsFunc(m.session.blocks, func(b mergeBlock) bool {
				return !b.includesSide(k)
			}) {
				button.Config.Icon = icons.MergeChecked
			}
			titleX := 1
			if w := button.Width(); w < box.W {
				surface := placeMergeHeaderButton(sub, bookmarkColumn, button)
				surface.DrawText(0, 0, icons.Active(button.Config.Icon), w, term.StyleDefault)
				titleX = bookmarkColumn + w
			}
			sub.DrawText(titleX, 0, title, box.W, term.StyleDefault)
		} else {
			end := sub.DrawText(1, 0, title, box.W, term.StyleDefault)
			m.drawResultActions(sub, end, box.W)
		}
		if box.H > 1 {
			p.Render(sub.Sub(Rect{Y: 1, W: box.W, H: box.H - 1}))
		}
	}
}
func (m *MergeEditorWidget) drawResultActions(s Surface, titleEnd, width int) {
	total := len(m.session.blocks)
	resolved := total - m.Remaining()
	short := i18n.Format("merge.resolvedProgressShort", i18n.Args{"resolved": resolved, "total": total})
	right := width - 1
	gap := 1
	buttonWidth := m.finish.Width()
	if right-buttonWidth-gap-textwidth.String(short) <= titleEnd {
		// The button's own padding separates it from the compact counter and pane edge.
		gap = 0
	}
	buttonX := width - gap - buttonWidth
	if buttonX-gap-textwidth.String(short) > titleEnd {
		m.finish.Disabled = !m.CanComplete()
		m.finish.Render(placeMergeHeaderButton(s, buttonX, m.finish))
		right = buttonX - gap
		resetX := right - m.reset.Width()
		if resetX-gap-textwidth.String(short) > titleEnd {
			m.reset.Disabled = !m.CanReset()
			m.reset.Render(placeMergeHeaderButton(s, resetX, m.reset))
			right = resetX - gap
		}
	}
	label := i18n.Format("merge.resolvedProgress", i18n.Args{"resolved": resolved, "total": total})
	x := right - textwidth.String(label)
	if x <= titleEnd {
		label = short
		x = right - textwidth.String(short)
	}
	if x > titleEnd {
		s.DrawText(x, 0, label, right, term.StyleMuted)
	}
}

func (m *MergeEditorWidget) headerButtonAt(x, y int) (*widgets.ButtonWidget, string) {
	if m.reset.GetRect().Contains(x, y) {
		return m.reset, i18n.Text("merge.resetHint")
	}
	if m.finish.GetRect().Contains(x, y) {
		return m.finish, i18n.Text("merge.finishHint")
	}
	if m.acceptAll[0].GetRect().Contains(x, y) {
		return m.acceptAll[0], i18n.Text("merge.acceptAllIncoming")
	}
	if m.acceptAll[1].GetRect().Contains(x, y) {
		return m.acceptAll[1], i18n.Text("merge.acceptAllCurrent")
	}
	return nil, ""
}

func (g *EditorGroupWidget) MergeHeaderHintAt(x, y int) (string, HitRegion) {
	if m := g.visualMerge(); m != nil {
		if b, hint := m.headerButtonAt(x, y); b != nil {
			r := b.GetRect()
			return hint, HitRegion{X: r.X, Y: r.Y, W: r.W}
		}
	}
	return "", HitRegion{}
}

func (m *MergeEditorWidget) anchor(pane, block int) int {
	if pane == 2 {
		return m.projection.blocks[block].start
	}
	return m.session.blocks[block].anchors[pane]
}
func (m *MergeEditorWidget) route(pane int, ev tcell.Event) EventResult {
	p := m.pane(pane)
	top, line := p.topRow(p.layout()), p.Cursor.Line
	out := p.HandleEvent(ev)
	if p.Cursor.Line != line && m.focus == pane {
		m.trackCursor(pane)
	}
	if top != p.topRow(p.layout()) {
		m.syncScroll(pane)
	}
	return out
}

func (m *MergeEditorWidget) trackCursor(pane int) {
	line := m.pane(pane).Cursor.Line
	for i, b := range m.session.blocks {
		start := m.anchor(pane, i)
		end := m.projection.blocks[i].end
		if pane < 2 {
			end = start + len(b.sides[pane])
		}
		if line >= start && line < max(start+1, end) {
			m.active = i
			return
		}
	}
}

func (m *MergeEditorWidget) syncScroll(pane int) {
	p := m.pane(pane)
	layout := p.layout()
	top := p.topRow(layout)
	for k := range 3 {
		if k == pane {
			continue
		}
		other := m.pane(k)
		l := other.layout()
		offset := 0
		if pane == 2 || k == 2 {
			for i, b := range m.session.blocks {
				from, to := m.anchor(pane, i), m.anchor(k, i)
				row, _ := layout.rowOf(from, 0)
				if row > top {
					break
				}
				target, _ := l.rowOf(to, 0)
				offset = target - row
				// Re-anchor the unchanged context after unequal blocks.
				sourceEnd := m.projection.blocks[i].end
				targetEnd := sourceEnd
				if pane < 2 {
					sourceEnd = from + max(1, len(b.sides[pane]))
				} else {
					targetEnd = to + max(1, len(b.sides[k]))
				}
				end, _ := layout.rowOf(sourceEnd, 0)
				if end <= top {
					target, _ = l.rowOf(targetEnd, 0)
					offset = target - end
				}
			}
		}
		other.setTopRow(l, top+offset)
	}
}
func (m *MergeEditorWidget) HandleEvent(ev tcell.Event) EventResult {
	defer m.flushProjection()
	if me, ok := ev.(*tcell.EventMouse); ok {
		pressed := !m.splits.pressed && me.Buttons() == tcell.Button1
		if result := m.handleDividerMouse(me); result != EventIgnored {
			return result
		}
		if m.captured != nil {
			p := m.captured
			out := m.route(m.focus, ev)
			if !p.OwnsPointerCapture() {
				m.captured = nil
			}
			return out
		}
		x, y := me.Position()
		if pressed {
			if b, _ := m.headerButtonAt(x, y); b != nil {
				return b.HandleEvent(me)
			}
		}
		for k := range 3 {
			p := m.pane(k)
			if !p.GetRect().Contains(x, y) {
				continue
			}
			if me.Buttons() == tcell.Button1 {
				m.focus = k
			}
			out := m.route(k, ev)
			if p.OwnsPointerCapture() {
				m.captured = p
			}
			return out
		}
		return EventIgnored
	}
	if key, ok := ev.(*tcell.EventKey); ok && key.Key() == tcell.KeyTab && m.focus < 2 {
		m.focus++
		return EventConsumed
	}
	if key, ok := ev.(*tcell.EventKey); ok && m.focus < 2 && key.Key() == tcell.KeyRune && key.Str() == " " {
		if i, ok := m.session.sourceBlock(m.focus, m.pane(m.focus).Cursor.Line); ok {
			m.active = i
			m.toggle(m.focus)
		}
		return EventConsumed
	}
	return m.route(m.focus, ev)
}
