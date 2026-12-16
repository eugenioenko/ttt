package app

import (
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

type debugSidebarSection struct {
	*widgets.AccordionSectionWidget
	split      *ui.ContentSplitWidget
	openHeight int
}

func (a *App) debugSectionSplit(top ui.Widget, title string, tree, action ui.Widget, ratio float64, minTop int) *debugSidebarSection {
	s := &debugSidebarSection{AccordionSectionWidget: widgets.NewAccordionSectionWidget(title, tree, action), split: ui.NewContentSplitWidget()}
	s.OnToggle = func(expanded bool) { a.resizeDebugSection(s, expanded) }
	split := s.split
	split.Top, split.Bottom = top, s.AccordionSectionWidget
	split.ShowBottom, split.HideBottomDivider = true, true
	split.BottomH, split.BottomRatio = 0, ratio
	split.MinTopH, split.MinBottomH = minTop, 4
	split.DividerHitTest = func(x, y int) bool {
		return s.Expanded() && s.OverTopDivider(x, y)
	}
	split.OnResize = func(h int) { split.BottomH = h }
	a.debugger.panel.collapsible = append(a.debugger.panel.collapsible, s)
	return s
}

func (a *App) resizeDebugSection(s *debugSidebarSection, expand bool) {
	current := s.split.BottomRect().H
	if expand {
		s.split.MinBottomH, s.split.BottomH = 4, s.openHeight
	} else {
		s.openHeight = current
		s.split.MinBottomH, s.split.BottomH = 2, 2
	}
	p := &a.debugger.panel
	// Give the released rows to a lower section first so the clicked heading stays under the pointer.
	if current > 0 && s.openHeight > 0 {
		delta := current - s.split.BottomH
		for _, next := range p.collapsible[slices.Index(p.collapsible, s)+1:] {
			if !next.Expanded() || delta == 0 {
				continue
			}
			height := next.split.BottomRect().H
			change := max(delta, next.split.MinBottomH-height)
			next.split.BottomH = height + change
			delta -= change
		}
	}
}
