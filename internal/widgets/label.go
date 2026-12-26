package widgets

import (
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

type LabelConfig struct {
	Text    string     `json:"text"`
	Badge   string     `json:"badge,omitempty"`
	Style   term.Style `json:"-"`
	OnClick func()     `json:"-"`
}

type LabelWidget struct {
	BaseWidget
	Config     LabelConfig
	FixedWidth int
}

func NewLabelWidget(config LabelConfig) *LabelWidget {
	return &LabelWidget{Config: config}
}

func (l *LabelWidget) Height() int { return 1 + l.BoxOverheadH() }
func (l *LabelWidget) Width() int {
	if l.FixedWidth > 0 {
		return l.FixedWidth
	}
	return 0
}

func (l *LabelWidget) Render(surface Surface) {
	inner := l.RenderBox(surface)
	w, _ := inner.Size()
	if w <= 0 {
		return
	}
	style := l.Config.Style
	if style == 0 {
		style = term.StyleDefault
	}
	maxTextW := w
	if l.Config.Badge != "" {
		badgeRunes := []rune(l.Config.Badge)
		bx := w - len(badgeRunes)
		if bx > 0 {
			maxTextW = bx - 1
			inner.DrawText(bx, 0, l.Config.Badge, w, term.StyleMuted)
		}
	}
	inner.DrawText(0, 0, l.Config.Text, maxTextW, style)
}

func (l *LabelWidget) HandleEvent(ev tcell.Event) EventResult {
	if l.Config.OnClick == nil {
		return EventIgnored
	}
	evMouse, ok := ev.(*tcell.EventMouse)
	if !ok || evMouse.Buttons()&tcell.Button1 == 0 {
		return EventIgnored
	}
	mx, my := evMouse.Position()
	if l.GetRect().Contains(mx, my) {
		l.Config.OnClick()
		return EventConsumed
	}
	return EventIgnored
}
