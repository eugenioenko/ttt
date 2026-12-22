package ui

import (
	"fmt"
	"maps"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
)

type MergeToolbar struct {
	Group    func() *EditorGroupWidget
	Position func() ToolbarCorner
	OnAction func(string, int, int)
	rect     Rect
	buttons  []mergeToolbarButton
}

type mergeToolbarButton struct {
	label, action, hint string
	hit                 HitRegion
}

func (b mergeToolbarButton) compact() bool {
	return b.action == "" || b.action == "previous" || b.action == "next"
}

func (g *EditorGroupWidget) BeginFileConflictCheck() func(int) {
	t := g.activeTab()
	t.conflictCheck++
	path, buf, history, request := t.FilePath, t.Buf, t.Undo, t.conflictCheck
	return func(markerSize int) {
		i := g.workingFileTabIndex(path)
		if i < 0 {
			return
		}
		t := &g.tabs[i]
		if t.Buf == buf && t.Undo == history && t.conflictCheck == request {
			t.setConflicted(true, markerSize)
		}
	}
}

func (t *editorTab) setConflicted(conflicted bool, markerSize int) {
	t.conflictCheck++
	t.conflictMarkerSize = markerSize
	t.conflictUnsupported = conflicted && markerSize == 0
	t.conflictPath = ""
	if conflicted && markerSize > 0 {
		t.conflictPath = t.FilePath
	}
}

func (g *EditorGroupWidget) SetFileConflicted(path string, conflicted bool, markerSize int) {
	if i := g.workingFileTabIndex(path); i >= 0 {
		g.tabs[i].setConflicted(conflicted, markerSize)
	}
}

func (g *EditorGroupWidget) CanSwitchMergeView() bool {
	t := g.activeTab()
	if t == nil || t.Buf == nil || t.Virtual || t.ReadOnly || t.Content != nil || t.Diff != nil {
		return false
	}
	if m := t.Merge; m != nil && m.session.buf == t.Buf {
		m.session.sync()
		if m.session.valid {
			return true
		}
	}
	if t.conflictMarkerSize == 0 || t.conflictPath != t.FilePath {
		return false
	}
	check := &t.mergeViewCheck
	if check.buf != t.Buf || check.version != t.Buf.Version() || check.width != t.conflictMarkerSize {
		check.buf, check.version, check.width = t.Buf, t.Buf.Version(), t.conflictMarkerSize
		_, check.valid = gitConflicts(t.Buf.Lines, check.width)
	}
	return check.valid
}

func (g *EditorGroupWidget) NavigateMerge(delta int) {
	if m := g.visualMerge(); m != nil {
		m.Navigate(delta)
		return
	}
	lines := slices.Sorted(maps.Keys(g.Editor.conflictBlocks()))
	if len(lines) == 0 {
		return
	}
	i, exact := slices.BinarySearch(lines, g.Editor.Cursor.Line)
	if delta < 0 {
		i--
	} else if exact {
		i++
	}
	g.GoToLine(lines[(i+len(lines))%len(lines)] + 1)
}

func (g *EditorGroupWidget) MergeToolbarState() (view string, count int, complete bool) {
	view = config.MergeText
	if m := g.visualMerge(); m != nil {
		view = m.View
		count = m.Remaining()
		complete = m.CanComplete()
	} else if g.HasTextMerge() {
		count = len(g.Editor.conflictBlocks())
		complete = count == 0 && !g.Editor.conflictIncomplete
		if m := g.MergeEditor(); m != nil && count == 0 {
			complete = m.CanComplete()
		}
	} else {
		return "", 0, false
	}
	return view, count, complete
}

func (g *EditorGroupWidget) mergePositionLabel() string {
	if m := g.visualMerge(); m != nil {
		return fmt.Sprintf("%d/%d", m.active+1, len(m.session.blocks))
	}
	blocks := g.Editor.conflictBlocks()
	line := g.Editor.Cursor.Line
	position := 0
	inside := false
	for start, block := range blocks {
		if start <= line {
			position++
			inside = inside || line <= block.end
		}
	}
	if !inside {
		position = 0
	}
	return fmt.Sprintf("%d/%d", position, len(blocks))
}

func (b *MergeToolbar) render(s Surface, debug Rect) {
	b.rect = Rect{}
	b.buttons = b.buttons[:0]
	g := b.Group()
	if g == nil {
		return
	}
	var view string
	var count int
	var complete bool
	if m := g.visualMerge(); m != nil {
		view = m.View
	} else {
		view, count, complete = g.MergeToolbarState()
		if view == "" {
			return
		}
	}
	if g.CanSwitchMergeView() {
		b.buttons = append(b.buttons, mergeToolbarButton{label: i18n.Text("merge.view") + " " + string(icons.Rune(icons.ChevronDown)), action: "view", hint: i18n.Text("merge.changeView")})
	}
	positionIndex := len(b.buttons)
	hasNavigation := count > 0 || view != config.MergeText
	if hasNavigation {
		b.buttons = append(b.buttons,
			mergeToolbarButton{label: g.mergePositionLabel()},
			mergeToolbarButton{label: icons.TriangleUp, action: "previous", hint: i18n.Text("merge.previous")},
			mergeToolbarButton{label: icons.TriangleDown, action: "next", hint: i18n.Text("merge.next")})
	}
	if view == config.MergeText && complete {
		b.buttons = append(b.buttons, mergeToolbarButton{label: i18n.Text("merge.finish"), action: "complete", hint: i18n.Text("merge.finishHint")})
	} else if view == config.MergeText {
		b.buttons = append(b.buttons, mergeToolbarButton{label: i18n.Format("merge.remainingShort", i18n.Args{"count": count})})
	}
	b.buttons = append(b.buttons, mergeToolbarButton{label: string(icons.Rune(icons.More)), action: "actions", hint: i18n.Text("merge.more")})
	bounds := g.ContentRect()
	if bounds.W < 5 || bounds.H < 3 {
		return
	}
	width := mergeToolbarWidth(b.buttons)
	if width+2 > bounds.W && hasNavigation {
		b.buttons = slices.Delete(b.buttons, positionIndex, positionIndex+1)
		width = mergeToolbarWidth(b.buttons)
	}
	if width+2 > bounds.W {
		b.buttons = slices.DeleteFunc(b.buttons, func(btn mergeToolbarButton) bool {
			return btn.action == "" || btn.action == "complete"
		})
		width = mergeToolbarWidth(b.buttons)
	}
	if width+2 > bounds.W && b.buttons[0].action == "view" {
		b.buttons = b.buttons[1:]
		width = mergeToolbarWidth(b.buttons)
	}
	if width+2 > bounds.W {
		b.buttons = b.buttons[len(b.buttons)-1:]
		width = mergeToolbarWidth(b.buttons)
	}
	corner := b.Position()
	b.rect = toolbarRect(bounds, width, corner)
	if b.rect.W == 0 {
		return
	}
	if debug.W != 0 && b.rect.X < debug.X+debug.W && debug.X < b.rect.X+b.rect.W && b.rect.Y < debug.Y+debug.H && debug.Y < b.rect.Y+b.rect.H {
		switch corner {
		case ToolbarTopLeft:
			corner = ToolbarBottomLeft
		case ToolbarTopRight:
			corner = ToolbarBottomRight
		case ToolbarBottomLeft:
			corner = ToolbarTopLeft
		case ToolbarBottomRight:
			corner = ToolbarTopRight
		}
		b.rect = toolbarRect(bounds, width, corner)
	}
	drawFloatingBar(s, g.Borders, b.rect)
	x, y := b.rect.X+1, b.rect.Y+1
	for i := range b.buttons {
		btn := &b.buttons[i]
		if btn.compact() {
			x, btn.hit = drawFloatingBarButton(s, x, y, btn.label, b.rect.X+b.rect.W-1)
			continue
		}
		style := term.StyleInputAction
		if btn.action == "complete" {
			style = term.StyleButtonFilled
		}
		end := s.DrawText(x, y, " "+btn.label+" ", b.rect.X+b.rect.W-1, style)
		btn.hit = HitRegion{X: x, Y: y, W: end - x}
		x = end
	}
}

func mergeToolbarWidth(buttons []mergeToolbarButton) int {
	width := 2
	for _, btn := range buttons {
		width += textwidth.String(btn.label) + 2
		if btn.compact() {
			width--
		}
	}
	return width
}

func (b *MergeToolbar) Contains(x, y int) bool { return b != nil && b.rect.Contains(x, y) }

func (b *MergeToolbar) buttonAt(x, y int) *mergeToolbarButton {
	if !b.Contains(x, y) {
		return nil
	}
	for i := range b.buttons {
		if b.buttons[i].hit.Contains(x, y) {
			return &b.buttons[i]
		}
	}
	return nil
}
func (b *MergeToolbar) HintAt(x, y int) (string, HitRegion) {
	if btn := b.buttonAt(x, y); btn != nil {
		return btn.hint, btn.hit
	}
	return "", HitRegion{}
}
func (b *MergeToolbar) click(x, y int) {
	if btn := b.buttonAt(x, y); btn != nil && btn.action != "" {
		b.OnAction(btn.action, btn.hit.X, b.rect.Y+b.rect.H)
	}
}
