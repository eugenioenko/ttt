package ui

import (
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"

	"github.com/gdamore/tcell/v3"
)

type MoreButtonWidget struct {
	BaseWidget
	Label     string
	Icon      icons.Name
	Icons     string
	OnClick   func(screenX, screenY int)
	pressedIn bool
}

func NewMoreButtonWidget() *MoreButtonWidget {
	return &MoreButtonWidget{}
}

func (m *MoreButtonWidget) Focusable() bool { return false }

func (m *MoreButtonWidget) label() string {
	if m.Label != "" {
		return m.Label
	}
	icon := m.Icon
	if icon == "" {
		icon = icons.More
	}
	return icons.Get(m.Icons, icon)
}

func (m *MoreButtonWidget) Width() int { return textwidth.String(m.label()) + 2 }

func (m *MoreButtonWidget) Render(surface Surface) {
	w, _ := surface.Size()
	surface.Fill(term.Cell{Ch: ' ', Style: term.StyleInactiveTab})
	surface.DrawText(1, 0, m.label(), w-1, term.StyleInactiveTab)
}

func (m *MoreButtonWidget) HandleEvent(ev tcell.Event) EventResult {
	mev, ok := ev.(*tcell.EventMouse)
	if !ok {
		return EventIgnored
	}
	r := m.GetRect()
	mx, my := mev.Position()
	inside := mx >= r.X && mx < r.X+r.W && my >= r.Y && my < r.Y+r.H

	btn := mev.Buttons()
	if btn&tcell.Button1 != 0 && inside && !m.pressedIn {
		m.pressedIn = true
		return EventConsumed
	}
	if btn == tcell.ButtonNone && m.pressedIn {
		m.pressedIn = false
		if inside && m.OnClick != nil {
			m.OnClick(r.X+1, r.Y+r.H)
		}
		return EventConsumed
	}
	return EventIgnored
}
