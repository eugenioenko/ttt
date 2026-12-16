package widgets

import (
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
)

type AccordionSectionWidget struct {
	*VStackWidget
	OnToggle          func(expanded bool)
	OnChildrenChanged func()

	title    *ButtonWidget
	divider  *DividerWidget
	body     Widget
	expanded bool
}

func NewAccordionSectionWidget(title string, body, action Widget) *AccordionSectionWidget {
	section := &AccordionSectionWidget{body: body, expanded: true}
	section.title = NewButtonWidget(ButtonConfig{
		Label: title, Icon: icons.ChevronDown, IconWithLabel: true, HideMouseFocus: true, Style: term.StyleHoverBold,
		OnClick: func() { section.SetExpanded(!section.expanded) },
	})
	header := NewHStackWidget(section.title, NewBoxWidget(BoxModel{}))
	if action != nil {
		header.Children = append(header.Children, action)
	}
	header.FixedHeight = 1
	section.divider = NewDividerWidget(DividerConfig{})
	section.VStackWidget = NewVStackWidget(NewDividerWidget(DividerConfig{}), header, section.divider, body)
	return section
}

func (s *AccordionSectionWidget) Expanded() bool { return s.expanded }

func (s *AccordionSectionWidget) SetExpanded(expanded bool) {
	if s.expanded == expanded {
		return
	}
	s.expanded = expanded
	if expanded {
		s.title.Config.Icon = icons.ChevronDown
		s.Children = append(s.Children, s.divider, s.body)
	} else {
		InvalidatePointerInteraction(s.body)
		s.title.Config.Icon = icons.ChevronRight
		// The next section's top divider forms the bottom edge of a collapsed heading.
		s.Children = s.Children[:2]
	}
	if s.OnToggle != nil {
		s.OnToggle(expanded)
	}
	if s.OnChildrenChanged != nil {
		s.OnChildrenChanged()
	}
}

func (s *AccordionSectionWidget) OverTopDivider(x, y int) bool {
	return s.GetRect().Contains(x, y) && s.Children[0].GetRect().Contains(x, y)
}
