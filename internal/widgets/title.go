package widgets

import (
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/gdamore/tcell/v3"
)

type TitleConfig struct {
	Title  string      `json:"title"`
	Badge  string      `json:"badge,omitempty"`
	Menu   []MenuEntry `json:"menu,omitempty"`
	Icon   string      `json:"icon,omitempty"`
	Padded bool        `json:"padded,omitempty"`
	Style  term.Style  `json:"-"`

	OnMenu func(entries []MenuEntry, screenX, screenY int)
}

type TitleWidget struct {
	BaseWidget
	Config   TitleConfig
	dropdown *DropdownWidget
}

func NewTitleWidget(config TitleConfig) *TitleWidget {
	t := &TitleWidget{}
	t.UpdateConfig(config)
	return t
}

func (t *TitleWidget) UpdateConfig(config TitleConfig) {
	t.Config = config
	if len(config.Menu) > 0 {
		label := config.Icon
		if label == "" {
			label = string(icons.Rune(icons.More))
		}
		var box *BoxModel
		if config.Padded {
			box = &BoxModel{PaddingLeft: 1, PaddingRight: 1}
		} else {
			box = &BoxModel{PaddingLeft: 0, PaddingRight: 0}
		}
		dropdownConfig := DropdownConfig{
			Label:   label,
			Entries: config.Menu,
			Style:   config.Style,
			Box:     box,
			OnMenu:  config.OnMenu,
		}
		if t.dropdown == nil {
			t.dropdown = NewDropdownWidget(dropdownConfig)
		} else {
			t.dropdown.UpdateConfig(dropdownConfig)
		}
	} else {
		t.dropdown = nil
	}
}

func (t *TitleWidget) Height() int { return 1 + t.BoxOverheadH() }
func (t *TitleWidget) Width() int  { return 0 }

func (t *TitleWidget) Render(surface Surface) {
	inner := t.RenderBox(surface)
	w, _ := inner.Size()
	if w <= 0 {
		return
	}
	style := t.Config.Style

	maxTextW := w
	if t.dropdown != nil {
		dw := t.dropdown.Width()
		maxTextW = w - dw
		r := t.GetRect()
		ox := t.Box.MarginLeft + t.Box.PaddingLeft
		oy := t.Box.MarginTop + t.Box.PaddingTop
		if t.Box.BorderLeft {
			ox++
		}
		if t.Box.BorderTop {
			oy++
		}
		t.dropdown.SetRect(Rect{X: r.X + ox + w - dw, Y: r.Y + oy, W: dw, H: 1})
		ddSurface := inner.Sub(Rect{X: w - dw, Y: 0, W: dw, H: 1})
		t.dropdown.Render(ddSurface)
	}
	if t.Config.Badge != "" {
		bx := maxTextW - textwidth.String(t.Config.Badge)
		if bx > 0 {
			inner.DrawText(bx, 0, t.Config.Badge, maxTextW, term.StyleMuted)
			maxTextW = bx - 1
		}
	}

	x := 0
	for _, ch := range t.Config.Title {
		cw := textwidth.Rune(ch)
		if x+cw > maxTextW {
			break
		}
		inner.SetCell(x, 0, term.Cell{Ch: ch, Style: style, Bold: true})
		x += cw
	}
}

func (t *TitleWidget) HandleEvent(ev tcell.Event) EventResult {
	if t.dropdown != nil {
		if t.dropdown.HandleEvent(ev) == EventConsumed {
			return EventConsumed
		}
	}
	return EventIgnored
}
