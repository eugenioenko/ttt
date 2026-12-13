package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

const (
	branchSortDate = iota
	branchSortName
	branchSortSize
)

const (
	branchTypeAll = iota
	branchTypeLocal
	branchTypeRemote
)

type branchSizesResult struct {
	branches []git.BranchInfo
	picker   *branchPickerWidget
}

func branchSortHint(mode, typeFilter int, reverse bool) string {
	var sortName, typeName string
	switch mode {
	case branchSortName:
		sortName = i18n.Text("git.sortByName")
	case branchSortSize:
		sortName = i18n.Text("git.sortBySize")
	default:
		sortName = i18n.Text("git.sortByDate")
	}
	switch typeFilter {
	case branchTypeLocal:
		typeName = i18n.Text("git.branchLocal")
	case branchTypeRemote:
		typeName = i18n.Text("git.branchRemote")
	default:
		typeName = i18n.Text("git.typeAll")
	}
	direction := i18n.Text("git.sortDescending")
	if (mode == branchSortName) != reverse {
		direction = i18n.Text("git.sortAscending")
	}
	return i18n.Format("git.branchSortHint", i18n.Args{"sort": sortName, "type": typeName, "direction": direction})
}

func sortedBranches(branches []git.BranchInfo, mode int, reverse bool) []git.BranchInfo {
	out := append([]git.BranchInfo{}, branches...)
	slices.SortFunc(out, func(a, b git.BranchInfo) int {
		var order int
		switch mode {
		case branchSortName:
			order = strings.Compare(a.Name, b.Name)
		case branchSortSize:
			order = cmp.Compare(b.SizeBytes, a.SizeBytes)
		default:
			order = b.LastCommit.Compare(a.LastCommit)
		}
		if order != 0 {
			return order
		}
		return strings.Compare(a.Name, b.Name)
	})
	if reverse {
		slices.Reverse(out)
	}
	return out
}

const maxBranchNameWidth = 44

func branchItems(branches []git.BranchInfo, sizesLoaded bool) []widgets.SelectItem {
	type row struct {
		info                    git.BranchInfo
		name, kind, delta, size string
		status                  string
	}
	rows := make([]row, len(branches))
	nameW, deltaW, sizeW, statusW := 0, 0, 0, 0
	for i, branch := range branches {
		name := branch.Name
		if branch.Current {
			name = i18n.Format("git.currentBranchLabel", i18n.Args{"name": name})
		}
		name = truncateDisplay(name, maxBranchNameWidth)
		kind := i18n.Text("git.branchRemote")
		size := "—"
		status := "—"
		if branch.Local {
			kind = i18n.Text("git.branchLocal")
			size = "…"
			if sizesLoaded {
				size = humanBytes(branch.SizeBytes)
			}
			if branch.WorktreePath != "" {
				status = "…"
				if sizesLoaded {
					switch {
					case branch.WorktreeUnknown:
						status = i18n.Text("git.worktreeUnknown")
					case branch.WorktreeDirty:
						status = i18n.Text("git.worktreeDirty")
					default:
						status = i18n.Text("git.worktreeClean")
					}
				}
			}
		}
		delta := branchDelta(branch)
		rows[i] = row{info: branch, name: name, kind: kind, delta: delta, size: size, status: status}
		nameW = max(nameW, textwidth.String(name))
		deltaW = max(deltaW, textwidth.String(delta))
		sizeW = max(sizeW, textwidth.String(size))
		statusW = max(statusW, textwidth.String(status))
	}
	items := make([]widgets.SelectItem, len(rows))
	for i, r := range rows {
		mark := " "
		if r.info.Current {
			mark = "✓"
		}
		date := "—"
		if !r.info.LastCommit.IsZero() {
			date = r.info.LastCommit.Format("2006-01-02")
		}
		label := strings.Join([]string{
			mark,
			padRight(r.name, nameW),
			padRight(r.kind, 6),
			padRight(r.delta, deltaW),
			padRight(r.status, statusW),
			padRight(date, 10),
			padLeft(r.size, sizeW),
			r.info.Subject,
		}, "  ")
		items[i] = widgets.SelectItem{ID: r.info.Name, Label: label}
	}
	return items
}

func branchDelta(branch git.BranchInfo) string {
	if branch.Gone {
		return i18n.Text("git.upstreamGone")
	}
	if !branch.Local || (branch.Ahead == 0 && branch.Behind == 0) {
		return "—"
	}
	var parts []string
	if branch.Behind > 0 {
		parts = append(parts, "↓"+strconv.Itoa(branch.Behind))
	}
	if branch.Ahead > 0 {
		parts = append(parts, "↑"+strconv.Itoa(branch.Ahead))
	}
	return strings.Join(parts, " ")
}

func truncateDisplay(s string, maxW int) string {
	if textwidth.String(s) <= maxW {
		return s
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := textwidth.Rune(r)
		if w+rw > maxW-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + "…"
}

func padRight(s string, width int) string {
	if pad := width - textwidth.String(s); pad > 0 {
		return s + strings.Repeat(" ", pad)
	}
	return s
}

func padLeft(s string, width int) string {
	if pad := width - textwidth.String(s); pad > 0 {
		return strings.Repeat(" ", pad) + s
	}
	return s
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n)
	u := -1
	for v >= 1024 && u < len(units)-1 {
		v /= 1024
		u++
	}
	return fmt.Sprintf("%.1f %s", v, units[u])
}

const (
	branchButtonCaption = iota
	branchButtonType
	branchButtonSort
)

type branchButton struct {
	group  int
	value  int
	label  string
	x0, x1 int
}

type branchPickerWidget struct {
	widgets.BaseWidget
	sel         *widgets.SelectWidget
	branches    []git.BranchInfo
	mode        int
	reverse     bool
	typeFilter  int
	sizesLoaded bool
	buttons     []branchButton
	buttonY     int
	highlightID string
	cancel      context.CancelFunc
}

func (p *branchPickerWidget) Height() int { return p.sel.Height() + 2 }

func (p *branchPickerWidget) Width() int { return p.sel.Width() }

func (p *branchPickerWidget) layoutButtons() {
	r := p.GetRect()
	p.buttons = p.buttons[:0]
	if r.W <= 0 || r.H <= 0 {
		return
	}
	p.buttonY = r.Y + r.H - 1
	x := r.X
	add := func(group, value int, label string) {
		p.buttons = append(p.buttons, branchButton{group: group, value: value, label: label, x0: x, x1: x + textwidth.String(label)})
		x += textwidth.String(label) + 1
	}
	add(branchButtonCaption, 0, i18n.Text("git.filterCaption"))
	add(branchButtonType, branchTypeAll, " "+i18n.Text("git.filterAll")+" ")
	add(branchButtonType, branchTypeLocal, " "+i18n.Text("git.filterLocal")+" ")
	add(branchButtonType, branchTypeRemote, " "+i18n.Text("git.filterRemote")+" ")
	x += 2
	add(branchButtonCaption, 0, i18n.Text("git.sortCaption"))
	add(branchButtonSort, branchSortDate, " "+i18n.Text("git.sortButtonDate")+" ")
	add(branchButtonSort, branchSortName, " "+i18n.Text("git.sortButtonName")+" ")
	add(branchButtonSort, branchSortSize, " "+i18n.Text("git.sortButtonSize")+" ")
}

func (p *branchPickerWidget) buttonAt(mx, my int) (branchButton, bool) {
	if my != p.buttonY {
		return branchButton{}, false
	}
	for _, button := range p.buttons {
		if button.group == branchButtonCaption {
			continue
		}
		if mx >= button.x0 && mx < button.x1 {
			return button, true
		}
	}
	return branchButton{}, false
}

func (p *branchPickerWidget) setTypeFilter(typeFilter int) {
	p.typeFilter = typeFilter
	p.refresh()
}

func (p *branchPickerWidget) visibleBranches() []git.BranchInfo {
	sorted := sortedBranches(p.branches, p.mode, p.reverse)
	if p.typeFilter == branchTypeAll {
		return sorted
	}
	wantLocal := p.typeFilter == branchTypeLocal
	filtered := sorted[:0]
	for _, branch := range sorted {
		if branch.Local == wantLocal {
			filtered = append(filtered, branch)
		}
	}
	return filtered
}

func (p *branchPickerWidget) refresh() {
	id := p.highlightID
	p.sel.SetItems(branchItems(p.visibleBranches(), p.sizesLoaded))
	if id != "" {
		p.sel.SetSelectedID(id)
	}
	p.sel.SetPlaceholder(i18n.Text("git.filterBranches"))
}

func (p *branchPickerWidget) setSortMode(mode int) {
	if mode == p.mode {
		p.reverse = !p.reverse
	} else {
		p.mode = mode
		p.reverse = false
	}
	p.refresh()
}

func (p *branchPickerWidget) applyTypePrefix() {
	text := p.sel.FilterText()
	lower := strings.ToLower(text)
	for _, prefix := range []struct {
		text string
		kind int
	}{
		{"local:", branchTypeLocal},
		{"remote:", branchTypeRemote},
		{"all:", branchTypeAll},
	} {
		if strings.HasPrefix(lower, prefix.text) {
			p.typeFilter = prefix.kind
			p.sel.SetFilterText(text[len(prefix.text):])
			p.refresh()
			return
		}
	}
}

func (p *branchPickerWidget) setBranches(branches []git.BranchInfo) {
	p.branches = branches
	p.sizesLoaded = true
	p.refresh()
}

func (p *branchPickerWidget) syncRect() {
	r := p.GetRect()
	p.sel.SetRect(widgets.Rect{X: r.X, Y: r.Y, W: r.W, H: max(0, r.H-2)})
}

func (p *branchPickerWidget) Render(surface widgets.Surface) {
	w, h := surface.Size()
	if w <= 0 || h <= 0 {
		return
	}
	p.syncRect()
	p.layoutButtons()
	p.sel.Render(surface.Sub(widgets.Rect{X: 0, Y: 0, W: w, H: max(0, h-2)}))
	if h >= 2 {
		surface.DrawText(0, h-2, branchSortHint(p.mode, p.typeFilter, p.reverse), w, term.StyleMuted)
	}
	r := p.GetRect()
	for _, button := range p.buttons {
		localX := button.x0 - r.X
		if localX < 0 || localX >= w {
			continue
		}
		style := term.StylePaletteItem
		switch button.group {
		case branchButtonCaption:
			style = term.StyleMuted
		case branchButtonType:
			if button.value == p.typeFilter {
				style = term.StylePaletteSelected
			}
		case branchButtonSort:
			if button.value == p.mode {
				style = term.StylePaletteSelected
			}
		}
		for x := localX; x < button.x1-r.X && x < w; x++ {
			surface.SetCell(x, h-1, term.Cell{Ch: ' ', Style: style})
		}
		surface.DrawText(localX, h-1, button.label, button.x1-r.X, style)
	}
}

func (p *branchPickerWidget) HandleEvent(ev tcell.Event) widgets.EventResult {
	p.syncRect()
	p.layoutButtons()
	if mouse, ok := ev.(*tcell.EventMouse); ok && mouse.Buttons()&tcell.Button1 != 0 {
		if button, hit := p.buttonAt(mouse.Position()); hit {
			switch button.group {
			case branchButtonType:
				p.setTypeFilter(button.value)
			case branchButtonSort:
				p.setSortMode(button.value)
			}
			return widgets.EventConsumed
		}
	}
	result := p.sel.HandleEvent(ev)
	if key, ok := ev.(*tcell.EventKey); ok && key.Key() == tcell.KeyRune {
		p.applyTypePrefix()
	}
	return result
}

func (p *branchPickerWidget) PointerShapeAt(mx, my int) string {
	p.layoutButtons()
	if _, hit := p.buttonAt(mx, my); hit {
		return term.PointerHand
	}
	return p.sel.PointerShapeAt(mx, my)
}

func (p *branchPickerWidget) Focusable() bool { return true }

func (p *branchPickerWidget) SetFocused(focused bool) { p.sel.SetFocused(focused) }

func (p *branchPickerWidget) IsFocused() bool { return p.sel.IsFocused() }

func (p *branchPickerWidget) CursorPosition() (int, int, bool) { return p.sel.CursorPosition() }

func (p *branchPickerWidget) FocusedInput() *widgets.InputWidget { return p.sel.FocusedInput() }
