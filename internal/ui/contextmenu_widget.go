package ui

import (
	"time"

	"github.com/eugenioenko/ttt/v2/internal/anim"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

type ContextMenuItem struct {
	Label    string
	Shortcut string
	Command  string
	IsSep    bool
	Disabled bool
	Checked  int // 0 = no indicator, 1 = unchecked, 2 = checked
	Submenu  []ContextMenuItem
}

const (
	MenuUnchecked = 1
	MenuChecked   = 2
)

func MenuSep() ContextMenuItem {
	return ContextMenuItem{IsSep: true}
}

func (it ContextMenuItem) selectable() bool { return !it.IsSep && !it.Disabled }

type ContextMenuWidget struct {
	BaseWidget
	Items            []ContextMenuItem
	Selected         int
	AnchorX          int
	AnchorY          int
	Borders          *term.BorderSet
	OnExec           func(command string)
	OnDismiss        func()
	OnNavigate       func(dir int)
	OnMouseOutside   func(ev tcell.Event)
	Icons            string
	Submenu          *ContextMenuWidget
	parent           *ContextMenuWidget
	submenuIndex     int
	firstEvent       bool
	mouseButton1Down bool
	pressedMenu      *ContextMenuWidget
	pressedItem      int
	reveal           panelReveal
}

var _ widgets.PointerShaper = (*ContextMenuWidget)(nil)

func NewContextMenuWidget(items []ContextMenuItem, x, y int) *ContextMenuWidget {
	sel := 0
	for i, it := range items {
		if it.selectable() {
			sel = i
			break
		}
	}
	return &ContextMenuWidget{
		Items:       items,
		Selected:    sel,
		AnchorX:     x,
		AnchorY:     y,
		firstEvent:  true,
		pressedItem: -1,
	}
}

func (c *ContextMenuWidget) Focusable() bool { return true }

// AnimateOpen unrolls the menu downward from its top border. Closing stays
// instant, so a dismissed menu never takes the next click.
func (c *ContextMenuWidget) AnimateOpen(engine *anim.Engine, duration time.Duration) {
	c.reveal.start(engine, false, true, duration)
}

func (c *ContextMenuWidget) Animating() bool {
	_, ok := c.reveal.progress()
	return ok
}

func (c *ContextMenuWidget) hasCheckedItems() bool {
	for _, it := range c.Items {
		if it.Checked != 0 {
			return true
		}
	}
	return false
}

func (c *ContextMenuWidget) hasSubmenus() bool {
	for _, item := range c.Items {
		if len(item.Submenu) > 0 {
			return true
		}
	}
	return false
}

func (c *ContextMenuWidget) menuWidth() int {
	maxLabel := 0
	maxShort := 0
	for _, it := range c.Items {
		if it.IsSep {
			continue
		}
		lr := textwidth.String(it.Label)
		if lr > maxLabel {
			maxLabel = lr
		}
		sr := textwidth.String(it.Shortcut)
		if sr > maxShort {
			maxShort = sr
		}
	}
	w := maxLabel + 6
	if c.hasCheckedItems() {
		w += 2
	}
	if maxShort > 0 {
		w += maxShort + 2
	}
	if c.hasSubmenus() {
		w += 2
	}
	if w < 15 {
		w = 15
	}
	return w
}

func (c *ContextMenuWidget) Render(surface Surface) {
	sw, sh := surface.Size()
	c.renderAt(surface, c.AnchorX, c.AnchorY, sw, sh)
}

func (c *ContextMenuWidget) renderAt(surface Surface, x, y, sw, sh int) {
	if sw <= 0 || sh <= 0 {
		c.storeRect(0, 0, 0, 0)
		return
	}

	menuW := c.menuWidth()
	menuH := len(c.Items) + 2
	if menuW > sw {
		menuW = sw
	}
	if menuH > sh {
		menuH = sh
	}

	if x+menuW > sw {
		x = sw - menuW
	}
	if x < 0 {
		x = 0
	}
	if y+menuH > sh {
		y = sh - menuH
	}
	if y < 0 {
		y = 0
	}
	// The full height places the menu, so it unrolls in place rather than
	// sliding up as it grows near the bottom edge.
	unrolling := false
	if p, ok := c.reveal.progress(); ok {
		unrolling = true
		menuH = max(revealSize(p, menuH), min(menuH, 2))
	}
	c.storeRect(x, y, menuW, menuH)
	if menuW < 2 || menuH < 2 {
		return
	}
	// The menu anchors at the click, which can be the second column of a
	// fullwidth glyph. The terminal paints that glyph from the head cell
	// across the border unless the head is cleared first.
	c.clearWideHeadLeftOfBorder(surface, x, y, menuH)
	c.clearWideContinuationRightOfBorder(surface, x+menuW-1, y, menuH)

	b := term.SingleBorderSet()
	if c.Borders != nil {
		b = *c.Borders
	}
	bs := term.StyleBorder
	surface.DrawBorder(x, y, menuW, menuH, b, bs)

	for i, it := range c.Items {
		row := y + 1 + i
		if row >= y+menuH-1 {
			break
		}
		if it.IsSep {
			for bx := x + 1; bx < x+menuW-1; bx++ {
				surface.SetCell(bx, row, term.Cell{Ch: b.Horizontal, Style: bs})
			}
			continue
		}

		style := term.StylePaletteItem
		if it.Disabled {
			style = term.StyleMuted
		} else if i == c.Selected {
			style = term.StylePaletteSelected
		}

		surface.ClearRect(x+1, row, menuW-2, 1, style)
		labelX := x + 2
		if it.Checked != 0 {
			if it.Checked == MenuChecked {
				surface.SetCell(x+1, row, term.Cell{Ch: '✓', Style: style})
			}
			labelX = x + 3
		}
		// Submenu labels stop before the chevron and its padding cell.
		labelEnd := x + menuW - 1
		if len(it.Submenu) > 0 && menuW >= 3 {
			labelEnd = x + menuW - 3
		}
		surface.DrawText(labelX, row, it.Label, labelEnd, style)

		if it.Shortcut != "" {
			shortStyle := term.StyleMuted
			if i == c.Selected && !it.Disabled {
				shortStyle = style
			}
			shortEnd := x + menuW - 2
			if len(it.Submenu) > 0 {
				shortEnd -= 2
			}
			sx := shortEnd - textwidth.String(it.Shortcut)
			// Omit the shortcut rather than let it overwrite a clipped label.
			labelUsed := min(labelX+textwidth.String(it.Label), labelEnd)
			if sx > labelUsed {
				surface.DrawText(sx, row, it.Shortcut, x+menuW-1, shortStyle)
			}
		}
		if len(it.Submenu) > 0 && menuW >= 3 {
			chevron := []rune(icons.Get(c.Icons, icons.Submenu))
			surface.SetCell(x+menuW-3, row, term.Cell{Ch: chevron[0], Style: style})
		}
	}

	if c.Submenu == nil || unrolling {
		return
	}
	childW := c.Submenu.menuWidth()
	childH := len(c.Submenu.Items) + 2
	childX := x + menuW - 1
	if childX+childW > sw {
		childX = x - childW + 1
	}
	childY := y + c.submenuIndex
	if childY+childH > sh {
		childY = sh - childH
	}
	c.Submenu.renderAt(surface, childX, childY, sw, sh)
}

func (c *ContextMenuWidget) clearWideHeadLeftOfBorder(surface Surface, x, y, h int) {
	reader, ok := surface.(widgets.CellReader)
	if !ok || x <= 0 {
		return
	}
	for row := y; row < y+h; row++ {
		head, ok := reader.CellAt(x-1, row)
		if !ok || !glyphCoversNextColumn(head) {
			continue
		}
		head.Ch = ' '
		head.Text = ""
		surface.SetCell(x-1, row, head)
	}
}

// A wide glyph head replaced by the right border leaves its continuation
// outside the menu; blank it so the terminal does not keep the trailing half.
func (c *ContextMenuWidget) clearWideContinuationRightOfBorder(surface Surface, x, y, h int) {
	reader, ok := surface.(widgets.CellReader)
	if !ok {
		return
	}
	for row := y; row < y+h; row++ {
		head, ok := reader.CellAt(x, row)
		if !ok || !glyphCoversNextColumn(head) {
			continue
		}
		cont, ok := reader.CellAt(x+1, row)
		if !ok || cont.Ch != 0 || cont.Text != "" {
			continue
		}
		cont.Ch = ' '
		surface.SetCell(x+1, row, cont)
	}
}

// Text wins: a multi-codepoint emoji is wider than its first rune.
func glyphCoversNextColumn(c term.Cell) bool {
	if c.Text != "" {
		return textwidth.GraphemeWidth(c.Text) > 1
	}
	return c.Ch != 0 && textwidth.Rune(c.Ch) > 1
}

func (c *ContextMenuWidget) storeRect(x, y, w, h int) {
	c.SetRect(Rect{X: x, Y: y, W: w, H: h})
}

func (c *ContextMenuWidget) PointerShapeAt(mx, my int) string {
	menu := c.menuAt(mx, my)
	if menu == nil {
		return term.PointerDefault
	}
	r := menu.GetRect()
	if mx <= r.X || mx >= r.X+r.W-1 || my <= r.Y || my >= r.Y+r.H-1 {
		return term.PointerDefault
	}
	itemIdx := my - r.Y - 1
	if itemIdx < 0 || itemIdx >= len(menu.Items) {
		return term.PointerDefault
	}
	it := menu.Items[itemIdx]
	if !it.selectable() {
		return term.PointerDefault
	}
	if it.Command != "" || len(it.Submenu) > 0 {
		return term.PointerHand
	}
	return term.PointerDefault
}

func (c *ContextMenuWidget) HandleEvent(ev tcell.Event) EventResult {
	switch tev := ev.(type) {
	case *tcell.EventKey:
		// Keys act on rows the user cannot see yet while the menu unrolls.
		c.reveal.stop()
		active := c.activeMenu()
		switch tev.Key() {
		case tcell.KeyEscape:
			if c.OnDismiss != nil {
				c.OnDismiss()
			}
			return EventConsumed
		case tcell.KeyUp:
			active.moveSelection(-1)
			return EventConsumed
		case tcell.KeyDown:
			active.moveSelection(1)
			return EventConsumed
		case tcell.KeyLeft:
			if active.parent != nil {
				active.parent.Submenu = nil
			} else if c.OnNavigate != nil {
				c.OnNavigate(-1)
			}
			return EventConsumed
		case tcell.KeyRight:
			if active.openSelectedSubmenu() {
				return EventConsumed
			}
			if active.parent == nil && c.OnNavigate != nil {
				c.OnNavigate(1)
			}
			return EventConsumed
		case tcell.KeyEnter:
			if active.Selected >= 0 && active.Selected < len(active.Items) && active.Items[active.Selected].selectable() {
				if active.openSelectedSubmenu() {
					return EventConsumed
				}
				if c.OnExec != nil && active.Items[active.Selected].Command != "" {
					c.OnExec(active.Items[active.Selected].Command)
				}
			}
			return EventConsumed
		}
	case *tcell.EventMouse:
		btn := tev.Buttons()
		button1WasDown := c.mouseButton1Down
		c.mouseButton1Down = btn&tcell.Button1 != 0
		mx, my := tev.Position()
		if c.firstEvent {
			c.firstEvent = false
			return EventConsumed
		}

		menu := c.menuAt(mx, my)
		if btn&tcell.Button1 != 0 {
			if button1WasDown {
				return EventConsumed
			}
			if menu == nil {
				c.pressedMenu = nil
				c.pressedItem = -1
				if c.OnDismiss != nil {
					c.OnDismiss()
				}
				return EventConsumed
			}
			itemIdx := my - menu.GetRect().Y - 1
			c.pressedMenu = nil
			c.pressedItem = -1
			if itemIdx >= 0 && itemIdx < len(menu.Items) && menu.Items[itemIdx].selectable() {
				menu.selectItem(itemIdx)
				c.pressedMenu = menu
				c.pressedItem = itemIdx
			}
			return EventConsumed
		}

		if btn == tcell.ButtonNone {
			if c.pressedMenu != nil {
				pressedMenu, pressedItem := c.pressedMenu, c.pressedItem
				c.pressedMenu = nil
				c.pressedItem = -1
				itemIdx := -1
				if menu == pressedMenu {
					itemIdx = my - menu.GetRect().Y - 1
				}
				if itemIdx == pressedItem {
					menu.selectItem(itemIdx)
					if !menu.openSelectedSubmenu() && c.OnExec != nil && menu.Items[itemIdx].Command != "" {
						c.OnExec(menu.Items[itemIdx].Command)
					}
				}
				return EventConsumed
			}
			if menu == nil {
				c.Selected = -1
				if c.OnMouseOutside != nil {
					c.OnMouseOutside(ev)
				}
				return EventConsumed
			}
			itemIdx := my - menu.GetRect().Y - 1
			if itemIdx >= 0 && itemIdx < len(menu.Items) && menu.Items[itemIdx].selectable() {
				menu.selectItem(itemIdx)
				menu.openSelectedSubmenu()
			}
			return EventConsumed
		}
	}
	return EventConsumed
}

func (c *ContextMenuWidget) activeMenu() *ContextMenuWidget {
	if c.Submenu != nil {
		return c.Submenu.activeMenu()
	}
	return c
}

func (c *ContextMenuWidget) menuAt(x, y int) *ContextMenuWidget {
	if c.Submenu != nil {
		if menu := c.Submenu.menuAt(x, y); menu != nil {
			return menu
		}
	}
	r := c.GetRect()
	if x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
		return c
	}
	return nil
}

func (c *ContextMenuWidget) selectItem(index int) {
	if c.Selected != index {
		c.Selected = index
		c.Submenu = nil
	}
}

func (c *ContextMenuWidget) openSelectedSubmenu() bool {
	if c.Selected < 0 || c.Selected >= len(c.Items) {
		return false
	}
	items := c.Items[c.Selected].Submenu
	if len(items) == 0 {
		return false
	}
	if c.Submenu != nil && c.submenuIndex == c.Selected {
		return true
	}
	// An unrolling menu does not draw its submenu, which must never be live
	// while hidden.
	c.reveal.stop()
	child := NewContextMenuWidget(items, 0, 0)
	child.Borders = c.Borders
	child.Icons = c.Icons
	child.parent = c
	child.firstEvent = false
	c.Submenu = child
	c.submenuIndex = c.Selected
	return true
}

func (c *ContextMenuWidget) moveSelection(dir int) {
	n := len(c.Items)
	if n == 0 {
		return
	}
	next := c.Selected
	for i := 0; i < n; i++ {
		next = (next + dir + n) % n
		if c.Items[next].selectable() {
			c.Selected = next
			c.Submenu = nil
			return
		}
	}
}
