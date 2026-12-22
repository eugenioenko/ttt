package widgets

import (
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/gdamore/tcell/v3"
)

// LinkWidget draws a label and a URL on one line. The URL carries an OSC 8
// hyperlink, and a click on it, not a drag, calls OnOpen.
type LinkWidget struct {
	BaseWidget
	Label  string
	URL    string
	OnOpen func(url string)

	urlStart, urlEnd int
	pressX, pressY   int
	pressed          bool
}

func NewLinkWidget(label, url string, onOpen func(string)) *LinkWidget {
	return &LinkWidget{Label: label, URL: url, OnOpen: onOpen}
}

func (l *LinkWidget) Height() int { return 1 + l.BoxOverheadH() }
func (l *LinkWidget) Width() int  { return 0 }

func (l *LinkWidget) Render(surface Surface) {
	inner := l.RenderBox(surface)
	w, _ := inner.Size()
	l.urlStart, l.urlEnd = 0, 0
	if w <= 0 {
		return
	}
	x := 0
	if l.Label != "" {
		x = inner.DrawText(0, 0, l.Label+" ", w, term.StyleMuted)
	}
	start := x
	link := term.NewHyperlink(l.URL, "")
	for _, r := range l.URL {
		rw := textwidth.Rune(r)
		if x+rw > w {
			break
		}
		inner.SetCell(x, 0, term.Cell{Ch: r, Style: term.StyleSyntaxLink, Underline: true, Link: link})
		x += rw
	}
	ox, _ := l.contentOrigin()
	l.urlStart, l.urlEnd = ox+start, ox+x
}

func (l *LinkWidget) overURL(x, y int) bool {
	_, oy := l.contentOrigin()
	return y == oy && x >= l.urlStart && x < l.urlEnd
}

func (l *LinkWidget) HandleEvent(ev tcell.Event) EventResult {
	e, ok := ev.(*tcell.EventMouse)
	if !ok {
		return EventIgnored
	}
	x, y := e.Position()
	switch {
	case e.Buttons()&tcell.Button1 != 0:
		l.pressed = l.overURL(x, y)
		l.pressX, l.pressY = x, y
		if l.pressed {
			return EventConsumed
		}
	case e.Buttons() == tcell.ButtonNone && l.pressed:
		l.pressed = false
		if x == l.pressX && y == l.pressY && l.overURL(x, y) && l.OnOpen != nil {
			l.OnOpen(l.URL)
			return EventConsumed
		}
	}
	return EventIgnored
}

func (l *LinkWidget) PointerShapeAt(mx, my int) string {
	if l.overURL(mx, my) {
		return term.PointerHand
	}
	return ""
}
