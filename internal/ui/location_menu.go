package ui

import (
	"strconv"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type LocationMenu struct {
	*widgets.TreeWidget
	anchorX, anchorY          int
	width                     int
	detailWidth, detailHeight int
	borders                   *term.BorderSet
	OnDismiss                 func()
	OnSelect                  func(int)
}

func NewLocationMenu(labels []string, x, y int, borders *term.BorderSet) *LocationMenu {
	m := &LocationMenu{anchorX: x, anchorY: y, borders: borders}
	m.TreeWidget = widgets.NewListWidgetFromConfig(widgets.ListConfig{OnCommand: func(_ string, _ *widgets.TreeNode) {
		m.OnSelect(m.SelectedIndex())
	}})
	m.Config.TruncateLeft = true
	m.Config.Inset = 1
	nodes := make([]*widgets.TreeNode, len(labels))
	for i, label := range labels {
		nodes[i] = &widgets.TreeNode{ID: strconv.Itoa(i), Label: label}
		m.width = max(m.width, textwidth.String(label)+5)
	}
	m.SetItems(nodes)
	return m
}

func (m *LocationMenu) Render(surface Surface) {
	sw, sh := surface.Size()
	if sw < 3 || sh < 3 {
		m.SetRect(Rect{})
		return
	}
	if sw != m.detailWidth {
		m.detailWidth, m.detailHeight = sw, 0
		if sw >= 6 && sw <= m.width {
			for _, item := range m.Config.Items {
				m.detailHeight = max(m.detailHeight, widgets.NewParagraphWidget(item.Label).HeightForWidth(sw-4))
			}
		}
	}
	h := min(sh, min(len(m.Config.Items), 10)+2+m.detailHeight)
	y := m.anchorY + 1
	if y+h > sh && m.anchorY > sh-y {
		h = min(h, max(3, m.anchorY))
		y = m.anchorY - h
	} else {
		h = min(h, max(3, sh-y))
	}
	y = max(0, min(y, sh-h))
	detail := min(m.detailHeight, max(0, h-4))
	w := m.width
	if h-2-detail < len(m.Config.Items) {
		w++
	}
	w = min(w, sw)
	x := max(0, min(sw-w, m.anchorX))
	b := term.SingleBorderSet()
	if m.borders != nil {
		b = *m.borders
	}
	surface.DrawBorder(x, y, w, h, b, term.StyleBorder)
	if detail > 0 {
		top := y + h - 1 - detail
		surface.ClearRect(x+1, top, w-2, detail, term.StylePaletteItem)
		label := widgets.NewParagraphWidget(m.Selected().Label)
		label.Style = term.StylePaletteItem
		label.Render(surface.Sub(Rect{X: x + 2, Y: top, W: w - 4, H: detail}))
	}
	content := Rect{X: x + 1, Y: y + 1, W: w - 2, H: h - 2 - detail}
	m.SetRect(content)
	m.TreeWidget.Render(surface.Sub(content))
}

func (m *LocationMenu) HandleEvent(ev tcell.Event) EventResult {
	switch e := ev.(type) {
	case *tcell.EventKey:
		if e.Key() == tcell.KeyEscape {
			m.OnDismiss()
			return EventConsumed
		}
	case *tcell.EventMouse:
		if !m.OwnsPointerCapture() && e.Buttons()&(tcell.Button1|tcell.Button2) != 0 && !m.GetRect().Contains(e.Position()) {
			m.OnDismiss()
			return EventConsumed
		}
	}
	return m.TreeWidget.HandleEvent(ev)
}
