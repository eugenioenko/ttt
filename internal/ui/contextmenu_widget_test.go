package ui

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func renderContextMenu(menu *ContextMenuWidget, w, h int) [][]term.Cell {
	cells := makeGrid(w, h)
	menu.Render(NewRenderSurface(cells, Rect{X: 0, Y: 0, W: w, H: h}))
	return cells
}

func TestContextMenuCheckedStateControlsIndicatorLayout(t *testing.T) {
	menus := map[string]*ContextMenuWidget{
		"omitted":   NewContextMenuWidget([]ContextMenuItem{{Label: "Long menu choice"}}, 0, 0),
		"unchecked": NewContextMenuWidget([]ContextMenuItem{{Label: "Long menu choice", Checked: MenuUnchecked}}, 0, 0),
		"checked":   NewContextMenuWidget([]ContextMenuItem{{Label: "Long menu choice", Checked: MenuChecked}}, 0, 0),
	}

	if got, want := menus["omitted"].menuWidth(), 22; got != want {
		t.Fatalf("omitted checked width = %d, want legacy width %d", got, want)
	}
	for _, state := range []string{"unchecked", "checked"} {
		if got, want := menus[state].menuWidth(), 24; got != want {
			t.Errorf("%s width = %d, want indicator width %d", state, got, want)
		}
	}

	checkedCells := renderContextMenu(menus["checked"], 40, 5)
	if got := checkedCells[1][1].Ch; got != '✓' {
		t.Errorf("checked indicator = %q, want checkmark", got)
	}
	uncheckedCells := renderContextMenu(menus["unchecked"], 40, 5)
	if got := uncheckedCells[1][1].Ch; got != ' ' {
		t.Errorf("unchecked indicator slot = %q, want space", got)
	}
	omittedCells := renderContextMenu(menus["omitted"], 40, 5)
	if got := strings.TrimRight(cellRow(omittedCells, 1), "."); !strings.HasPrefix(got, "│ Long menu choice") {
		t.Errorf("omitted checked row = %q, want indicator-free legacy spacing", got)
	}
}

func TestContextMenuSubmenuChevronHasPaddingBeforeBorder(t *testing.T) {
	menu := NewContextMenuWidget([]ContextMenuItem{{
		Label:   "Open With",
		Submenu: []ContextMenuItem{{Label: "Editor"}},
	}}, 0, 0)

	menuW := menu.menuWidth()
	cells := renderContextMenu(menu, 40, 5)
	want := []rune(icons.Get(menu.Icons, icons.Submenu))[0]
	if got := cells[1][menuW-3].Ch; got != want {
		t.Errorf("submenu chevron at col %d = %q, want %q", menuW-3, got, want)
	}
	if got := cells[1][menuW-2].Ch; got != ' ' {
		t.Errorf("cell before right border = %q, want padding space", got)
	}
}

func TestContextMenuSubmenuChevronKeepsShortcutsIntact(t *testing.T) {
	menu := NewContextMenuWidget([]ContextMenuItem{
		{Label: "Open With", Shortcut: "ctrl+k o", Submenu: []ContextMenuItem{{Label: "Editor"}}},
		{Label: "Copy Path", Shortcut: "ctrl+k c"},
	}, 0, 0)

	menuW := menu.menuWidth()
	cells := renderContextMenu(menu, 40, 6)
	chevron := []rune(icons.Get(menu.Icons, icons.Submenu))[0]
	if got := cells[1][menuW-3].Ch; got != chevron {
		t.Fatalf("submenu chevron at col %d = %q, want %q", menuW-3, got, chevron)
	}
	if got := gridRow(cells, 1, menuW); !strings.Contains(got, "ctrl+k o") {
		t.Errorf("submenu row lost its shortcut: %q", got)
	}
	if got := cells[2][menuW-3].Ch; got != 'c' {
		t.Errorf("sibling row shortcut moved: col %d = %q, want 'c'", menuW-3, got)
	}
}

func TestContextMenuLongLabelDoesNotReachSubmenuChevron(t *testing.T) {
	long := "Open With Some Extremely Long Label Text"
	menu := NewContextMenuWidget([]ContextMenuItem{
		{Label: long, Shortcut: "ctrl+k o", Submenu: []ContextMenuItem{{Label: "Editor"}}},
	}, 0, 0)

	menuW := menu.menuWidth()
	cells := renderContextMenu(menu, 60, 5)
	chevron := []rune(icons.Get(menu.Icons, icons.Submenu))[0]
	if got := cells[1][menuW-3].Ch; got != chevron {
		t.Fatalf("submenu chevron at col %d = %q, want %q", menuW-3, got, chevron)
	}
	if got := gridRow(cells, 1, menuW-1); !strings.Contains(got, long) || !strings.Contains(got, "ctrl+k o") {
		t.Errorf("label or shortcut truncated or overwritten: %q", got)
	}
}

func TestContextMenuWidthUsesTerminalColumns(t *testing.T) {
	menu := NewContextMenuWidget([]ContextMenuItem{{
		Label:    "界界界界界",
		Shortcut: "界",
	}}, 0, 0)

	if got, want := menu.menuWidth(), 20; got != want {
		t.Fatalf("menu width = %d, want %d terminal columns", got, want)
	}
}

func TestContextMenuSelectionStillSkipsSeparatorsAndExecutes(t *testing.T) {
	var commands []string
	menu := NewContextMenuWidget([]ContextMenuItem{
		MenuSep(),
		{Label: "First", Command: "first", Checked: MenuChecked},
		MenuSep(),
		{Label: "Second", Command: "second", Checked: MenuUnchecked},
	}, 4, 2)
	menu.OnExec = func(command string) { commands = append(commands, command) }

	menu.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	menu.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if len(commands) != 1 || commands[0] != "second" {
		t.Fatalf("keyboard command = %v, want [second]", commands)
	}

	renderContextMenu(menu, 40, 10)
	menu.firstEvent = false
	menu.HandleEvent(tcell.NewEventMouse(6, 4, tcell.Button1, tcell.ModNone))
	if len(commands) != 1 {
		t.Fatalf("mouse-down executed command: %v", commands)
	}
	menu.HandleEvent(tcell.NewEventMouse(6, 6, tcell.ButtonNone, tcell.ModNone))
	if len(commands) != 1 {
		t.Fatalf("release on a different item executed command: %v", commands)
	}
	menu.HandleEvent(tcell.NewEventMouse(6, 4, tcell.Button1, tcell.ModNone))
	menu.HandleEvent(tcell.NewEventMouse(6, 4, tcell.ButtonNone, tcell.ModNone))
	if len(commands) != 2 || commands[1] != "first" {
		t.Fatalf("mouse commands = %v, want second then first", commands)
	}
}

func TestContextMenuDragDoesNotRetargetPressedItem(t *testing.T) {
	var commands []string
	menu := NewContextMenuWidget([]ContextMenuItem{
		{Label: "First", Command: "first"},
		{Label: "Second", Command: "second"},
	}, 2, 1)
	menu.OnExec = func(command string) { commands = append(commands, command) }
	renderContextMenu(menu, 40, 10)
	menu.firstEvent = false

	r := menu.GetRect()
	menu.HandleEvent(tcell.NewEventMouse(r.X+2, r.Y+1, tcell.Button1, tcell.ModNone))
	menu.HandleEvent(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button1, tcell.ModNone))
	menu.HandleEvent(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.ButtonNone, tcell.ModNone))
	if len(commands) != 0 {
		t.Fatalf("dragging from First to Second executed commands: %v", commands)
	}
}

func TestContextMenuMixedFullwidthLabelsKeepExactMouseBounds(t *testing.T) {
	var commands []string
	menu := NewContextMenuWidget([]ContextMenuItem{
		{Label: "Mode 界A", Command: "first", Checked: MenuUnchecked},
		{Label: "界界 option", Command: "second", Checked: MenuChecked},
	}, 14, 1)
	menu.OnExec = func(command string) { commands = append(commands, command) }

	renderContextMenu(menu, 15, 6)
	r := menu.GetRect()
	if r.X != 0 || r.W != 15 {
		t.Fatalf("rendered bounds = %+v, want display-width-clamped 15-column menu", r)
	}

	menu.firstEvent = false
	menu.HandleEvent(tcell.NewEventMouse(r.X+r.W-1, r.Y+2, tcell.Button1, tcell.ModNone))
	if len(commands) != 0 {
		t.Fatalf("mouse-down executed command: %v", commands)
	}
	menu.HandleEvent(tcell.NewEventMouse(r.X+r.W-1, r.Y+2, tcell.ButtonNone, tcell.ModNone))
	if len(commands) != 1 || commands[0] != "second" {
		t.Fatalf("right-edge command = %v, want [second]", commands)
	}

	menu.HandleEvent(tcell.NewEventMouse(r.X+r.W, r.Y+1, tcell.Button1, tcell.ModNone))
	if len(commands) != 1 {
		t.Fatalf("outside click executed command: %v", commands)
	}
}

func TestContextMenuRenderClampsToZeroAndNarrowBounds(t *testing.T) {
	tests := []struct {
		name string
		w    int
		h    int
	}{
		{name: "zero", w: 0, h: 0},
		{name: "one-column", w: 1, h: 4},
		{name: "one-row", w: 8, h: 1},
		{name: "narrow", w: 8, h: 3},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			menu := NewContextMenuWidget([]ContextMenuItem{{Label: "界界界界", Checked: MenuChecked}}, 20, 20)
			renderContextMenu(menu, test.w, test.h)
			r := menu.GetRect()
			if r.X < 0 || r.Y < 0 || r.W < 0 || r.H < 0 || r.X+r.W > test.w || r.Y+r.H > test.h {
				t.Fatalf("rendered bounds %+v escape %dx%d surface", r, test.w, test.h)
			}
		})
	}
}

func TestContextMenuKeyboardNavigatesSubmenu(t *testing.T) {
	var executed string
	menu := NewContextMenuWidget([]ContextMenuItem{{
		Label: "Diff View",
		Submenu: []ContextMenuItem{
			{Label: "Split", Command: "split", Checked: MenuChecked},
			{Label: "Unified", Command: "unified", Checked: MenuUnchecked},
		},
	}}, 2, 1)
	menu.OnExec = func(command string) { executed = command }
	renderContextMenu(menu, 50, 15)

	menu.HandleEvent(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModNone))
	if menu.Submenu == nil {
		t.Fatal("Right should open the selected submenu")
	}
	menu.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	if menu.Submenu.Selected != 1 {
		t.Fatalf("submenu selection = %d, want 1", menu.Submenu.Selected)
	}
	menu.HandleEvent(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
	if menu.Submenu != nil {
		t.Fatal("Left should return to the parent menu")
	}

	menu.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	menu.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	menu.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if executed != "unified" {
		t.Fatalf("executed %q, want unified", executed)
	}
}

func TestContextMenuSubmenuRowAlignment(t *testing.T) {
	for _, tc := range []struct {
		name    string
		x, y    int
		index   int
		wantRow int
	}{
		{name: "first item at top", x: 2, y: 0, index: 0, wantRow: 1},
		{name: "later item", x: 2, y: 2, index: 1, wantRow: 4},
		{name: "opens left", x: 36, y: 2, index: 1, wantRow: 4},
		{name: "bottom clamped", x: 2, y: 12, index: 1, wantRow: 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := []ContextMenuItem{{Label: "First"}, {Label: "Second"}}
			items[tc.index].Submenu = []ContextMenuItem{
				{Label: "Child", Command: "child"},
				{Label: "Other", Command: "other"},
			}
			menu := NewContextMenuWidget(items, tc.x, tc.y)
			menu.firstEvent = false
			var executed string
			menu.OnExec = func(command string) { executed = command }
			renderContextMenu(menu, 50, 15)
			parent := menu.GetRect()
			menu.HandleEvent(tcell.NewEventMouse(parent.X+2, parent.Y+1+tc.index, tcell.ButtonNone, tcell.ModNone))
			cells := renderContextMenu(menu, 50, 15)
			if menu.Submenu == nil {
				t.Fatal("hover should open a submenu")
			}
			child := menu.Submenu.GetRect()
			if child.Y+1 != tc.wantRow {
				t.Fatalf("first submenu item row = %d, want %d", child.Y+1, tc.wantRow)
			}
			if got := cellRow(cells, tc.wantRow); !strings.Contains(got, "Child") {
				t.Fatalf("submenu item missing from row %d: %q", tc.wantRow, got)
			}
			if child.Y < 0 || child.Y+child.H > 15 {
				t.Fatalf("submenu bounds %+v escape surface", child)
			}
			menu.HandleEvent(tcell.NewEventMouse(child.X+2, tc.wantRow, tcell.Button1, tcell.ModNone))
			menu.HandleEvent(tcell.NewEventMouse(child.X+2, tc.wantRow, tcell.ButtonNone, tcell.ModNone))
			if executed != "child" {
				t.Fatalf("click on first submenu item executed %q, want child", executed)
			}
		})
	}
}

func TestContextMenuFullwidthSubmenuFlipsAndKeepsMouseBounds(t *testing.T) {
	var executed string
	menu := NewContextMenuWidget([]ContextMenuItem{{
		Label: "Diff 界 View",
		Submenu: []ContextMenuItem{
			{Label: "Split 界", Command: "split", Checked: MenuUnchecked},
			{Label: "Unified", Command: "unified", Checked: MenuChecked},
		},
	}}, 31, 1)
	menu.OnExec = func(command string) { executed = command }
	menu.firstEvent = false
	cells := makeGrid(36, 15)
	surface := NewRenderSurface(cells, Rect{W: 36, H: 15})
	menu.Render(surface)

	parent := menu.GetRect()
	menu.HandleEvent(tcell.NewEventMouse(parent.X+2, parent.Y+1, tcell.ButtonNone, tcell.ModNone))
	menu.Render(surface)
	if menu.Submenu == nil {
		t.Fatal("hover should open a submenu")
	}
	child := menu.Submenu.GetRect()
	if child.X >= parent.X {
		t.Fatalf("submenu x = %d, parent x = %d; expected it to flip left", child.X, parent.X)
	}
	if child.X < 0 || child.X+child.W > 36 {
		t.Fatalf("submenu bounds %+v escape surface", child)
	}

	menu.HandleEvent(tcell.NewEventMouse(child.X+child.W-1, child.Y+2, tcell.Button1, tcell.ModNone))
	if executed != "" {
		t.Fatalf("mouse-down executed submenu command %q", executed)
	}
	menu.HandleEvent(tcell.NewEventMouse(child.X+child.W-1, child.Y+2, tcell.ButtonNone, tcell.ModNone))
	if executed != "unified" {
		t.Fatalf("right-edge submenu command = %q, want unified", executed)
	}
}

func TestContextMenuMouseReleaseOpensSubmenu(t *testing.T) {
	var executed string
	menu := NewContextMenuWidget([]ContextMenuItem{{
		Label: "Views",
		Submenu: []ContextMenuItem{
			{Label: "Split", Command: "split"},
			{Label: "Unified", Command: "unified"},
		},
	}}, 2, 1)
	menu.firstEvent = false
	menu.OnExec = func(command string) { executed = command }
	renderContextMenu(menu, 40, 10)

	parent := menu.GetRect()
	x, y := parent.X+2, parent.Y+1
	menu.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	if menu.Submenu != nil {
		t.Fatal("mouse-down opened submenu before release")
	}
	menu.HandleEvent(tcell.NewEventMouse(parent.X+parent.W+1, y, tcell.ButtonNone, tcell.ModNone))
	if menu.Submenu != nil || executed != "" {
		t.Fatal("release outside parent item activated submenu")
	}

	menu.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	menu.HandleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	if menu.Submenu == nil {
		t.Fatal("mouse-up on parent item did not open submenu")
	}
	renderContextMenu(menu, 40, 10)
	child := menu.Submenu.GetRect()
	childX, childY := child.X+2, child.Y+1
	menu.HandleEvent(tcell.NewEventMouse(childX, childY, tcell.Button1, tcell.ModNone))
	if executed != "" {
		t.Fatalf("mouse-down executed submenu command %q", executed)
	}
	menu.HandleEvent(tcell.NewEventMouse(childX, childY, tcell.ButtonNone, tcell.ModNone))
	if executed != "split" {
		t.Fatalf("submenu command = %q, want split", executed)
	}
}

func TestContextMenuSubmenuChevronFollowsIconMode(t *testing.T) {
	nerd := icons.Get(config.IconsNerdFont, icons.Submenu)
	cases := []struct {
		name string
		mode string
		want rune
	}{
		{name: "plain", mode: config.IconsNone, want: icons.PlainChevronRight},
		{name: "nerd font", mode: config.IconsNerdFont, want: []rune(nerd)[0]},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			menu := NewContextMenuWidget([]ContextMenuItem{
				{Label: "File", Submenu: []ContextMenuItem{{Label: "New"}}},
			}, 0, 0)
			menu.Icons = tc.mode
			cells := renderContextMenu(menu, 30, 6)
			row := cells[1]
			found := false
			for _, cell := range row {
				if cell.Ch == tc.want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("icon mode %q: want chevron %q in the rendered menu", tc.mode, tc.want)
			}
		})
	}
}

func TestContextMenuClippedSubmenuLabelKeepsChevronPadding(t *testing.T) {
	menu := NewContextMenuWidget([]ContextMenuItem{{
		Label:   "Open With",
		Submenu: []ContextMenuItem{{Label: "Editor"}},
	}}, 0, 0)

	const w = 10
	cells := renderContextMenu(menu, w, 5)
	menuW := w
	chevron := []rune(icons.Get(menu.Icons, icons.Submenu))[0]
	if got := cells[1][menuW-3].Ch; got != chevron {
		t.Fatalf("submenu chevron at col %d = %q, want %q", menuW-3, got, chevron)
	}
	if got := cells[1][menuW-2].Ch; got != ' ' {
		t.Errorf("cell before right border = %q, want padding space; label overran the padding", got)
	}
}

func TestContextMenuClippedShortcutDoesNotOverwriteLabel(t *testing.T) {
	menu := NewContextMenuWidget([]ContextMenuItem{{
		Label:    "Open With",
		Shortcut: "ctrl+k o",
		Submenu:  []ContextMenuItem{{Label: "Editor"}},
	}}, 0, 0)

	const w = 22
	cells := renderContextMenu(menu, w, 5)
	if got := gridRow(cells, 1, w); !strings.Contains(got, "Open With") {
		t.Errorf("label overwritten by shortcut in clipped menu: %q", got)
	}
}

func TestContextMenuDisabledItemsCannotBeSelectedOrExecuted(t *testing.T) {
	var commands []string
	menu := NewContextMenuWidget([]ContextMenuItem{
		{Label: "Off", Command: "off", Disabled: true},
		MenuSep(),
		{Label: "On", Command: "on"},
	}, 0, 0)
	menu.OnExec = func(command string) { commands = append(commands, command) }
	if menu.Selected != 2 {
		t.Fatalf("initial selection = %d, want the first enabled item", menu.Selected)
	}
	menu.HandleEvent(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModNone))
	if menu.Selected != 2 {
		t.Fatalf("keyboard moved onto a disabled item: selected = %d", menu.Selected)
	}

	cells := renderContextMenu(menu, 40, 10)
	if got := cells[1][2].Style; got != term.StyleMuted {
		t.Errorf("disabled label style = %v, want muted", got)
	}
	menu.firstEvent = false
	menu.HandleEvent(tcell.NewEventMouse(3, 1, tcell.Button1, tcell.ModNone))
	menu.HandleEvent(tcell.NewEventMouse(3, 1, tcell.ButtonNone, tcell.ModNone))
	if len(commands) != 0 {
		t.Fatalf("clicking a disabled item executed %v", commands)
	}
	if got := menu.PointerShapeAt(3, 1); got != term.PointerDefault {
		t.Errorf("pointer over disabled item = %q, want default", got)
	}
}

func renderMenuOn(menu *ContextMenuWidget, cells [][]term.Cell) {
	menu.Render(NewRenderSurface(cells, Rect{W: len(cells[0]), H: len(cells)}))
}

// The menu anchors at the click column. A click on the second cell of a
// fullwidth glyph places the left border on that continuation while the
// head cell, just outside, still holds the glyph.
func TestContextMenuClearsFullwidthAtLeftBorder(t *testing.T) {
	const (
		anchorX = 20
		anchorY = 1
		headX   = 19
	)
	vertical := term.SingleBorderSet().Vertical
	glyph := func(text string) term.Cell {
		return term.Cell{Ch: []rune(text)[0], Text: text, Style: term.StyleDefault, BgStyle: term.StyleActiveLine}
	}
	// Editor cells store the rune alone. Widget cells (tabs, labels) store a
	// multi-codepoint emoji in Text; ❤️ is two columns only as a grapheme.
	wide := term.Cell{Ch: '界', Style: term.StyleDefault, BgStyle: term.StyleActiveLine}

	t.Run("zero continuation", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		cells := makeGrid(80, 12)
		for _, row := range []int{anchorY, anchorY + 1, anchorY + 2} {
			cells[row][headX] = wide
			cells[row][headX+1] = term.Cell{}
		}
		cells[5][headX] = wide
		cells[5][headX+1] = term.Cell{}
		renderMenuOn(menu, cells)

		for _, row := range []int{anchorY, anchorY + 1, anchorY + 2} {
			if got := cells[row][headX]; got.Ch != ' ' || got.Text != "" || got.BgStyle != term.StyleActiveLine || got.Style != term.StyleDefault {
				t.Fatalf("row %d glyph head not cleared: %+v", row, got)
			}
		}
		if got := cells[anchorY][anchorX]; got.Ch != term.SingleBorderSet().TopLeft || got.Style != term.StyleBorder {
			t.Fatalf("top-left corner = %+v", got)
		}
		if got := cells[anchorY+1][anchorX]; got.Ch != vertical || got.Style != term.StyleBorder {
			t.Fatalf("left border = %+v", got)
		}
		if got := cells[anchorY+2][anchorX]; got.Ch != term.SingleBorderSet().BottomLeft {
			t.Fatalf("bottom-left corner = %+v", got)
		}
		if got := cells[anchorY+1][headX-1].Ch; got != '.' {
			t.Fatalf("column left of the glyph head changed: %q", got)
		}
		if got := cells[5][headX]; got.Ch != '界' {
			t.Fatalf("glyph below the menu was cleared: %+v", got)
		}
	})

	t.Run("space continuation", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		cells := makeGrid(80, 12)
		cells[anchorY+1][headX] = wide
		cells[anchorY+1][headX+1] = term.Cell{Ch: ' ', Style: term.StyleDefault, BgStyle: term.StyleActiveLine}
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][headX]; got.Ch != ' ' || got.BgStyle != term.StyleActiveLine {
			t.Fatalf("glyph head not cleared: %+v", got)
		}
		if got := cells[anchorY+1][anchorX]; got.Ch != vertical {
			t.Fatalf("left border = %+v, want %q", got, vertical)
		}
	})

	t.Run("single rune emoji", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		cells := makeGrid(80, 12)
		cells[anchorY+1][headX] = term.Cell{Ch: '😀', Style: term.StyleDefault}
		cells[anchorY+1][headX+1] = term.Cell{}
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][headX]; got.Ch != ' ' {
			t.Fatalf("emoji head not cleared: %+v", got)
		}
		if got := cells[anchorY+1][anchorX].Ch; got != vertical {
			t.Fatalf("left border = %q, want %q", got, vertical)
		}
	})

	t.Run("emoji grapheme", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		cells := makeGrid(80, 12)
		cells[anchorY+1][headX] = glyph("❤️")
		cells[anchorY+1][headX+1] = term.Cell{}
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][headX]; got.Ch != ' ' || got.Text != "" || got.BgStyle != term.StyleActiveLine {
			t.Fatalf("emoji grapheme not cleared: %+v", got)
		}
		if got := cells[anchorY+1][anchorX].Ch; got != vertical {
			t.Fatalf("left border = %q, want %q", got, vertical)
		}
	})

	t.Run("narrow neighbor kept", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		cells := makeGrid(80, 12)
		cells[anchorY+1][headX] = term.Cell{Ch: 'Z', Style: term.StyleSyntaxKeyword}
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][headX]; got.Ch != 'Z' || got.Style != term.StyleSyntaxKeyword {
			t.Fatalf("narrow cell left of the border changed: %+v", got)
		}
		if got := cells[anchorY+1][anchorX].Ch; got != vertical {
			t.Fatalf("left border = %q, want %q", got, vertical)
		}
	})

	t.Run("glyph ending before the border kept", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		cells := makeGrid(80, 12)
		cells[anchorY+1][headX-1] = wide
		cells[anchorY+1][headX] = term.Cell{}
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][headX-1]; got.Ch != '界' {
			t.Fatalf("glyph that does not reach the border was cleared: %+v", got)
		}
		if got := cells[anchorY+1][headX].Ch; got != 0 {
			t.Fatalf("continuation beside the menu changed: %+v", got)
		}
		if got := cells[anchorY+1][anchorX].Ch; got != vertical {
			t.Fatalf("left border = %q, want %q", got, vertical)
		}
	})

	t.Run("interior fullwidth label preserved", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "閉じる"}}, anchorX, anchorY)
		cells := makeGrid(80, 12)
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][anchorX+2].Ch; got != '閉' {
			t.Fatalf("label glyph = %q, want 閉", got)
		}
		if got := cells[anchorY+1][anchorX].Ch; got != vertical {
			t.Fatalf("left border = %q, want %q", got, vertical)
		}
		right := anchorX + menu.menuWidth() - 1
		if got := cells[anchorY+1][right].Ch; got != vertical {
			t.Fatalf("right border = %q, want %q", got, vertical)
		}
	})

	// The head sits on the border column, so drawing the border replaces it
	// and the interior clear replaces the continuation. No extra blanking.
	t.Run("head on left border", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		cells := makeGrid(80, 12)
		cells[anchorY+1][anchorX] = wide
		cells[anchorY+1][anchorX+1] = term.Cell{}
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][anchorX]; got.Ch != vertical {
			t.Fatalf("left border = %+v, want %q", got, vertical)
		}
		if got := cells[anchorY+1][anchorX+1].Ch; got != ' ' {
			t.Fatalf("interior continuation = %+v, want a space", got)
		}
	})

	t.Run("submenu opened to the left", func(t *testing.T) {
		const sw = 30
		items := []ContextMenuItem{{
			Label:   "Open",
			Submenu: []ContextMenuItem{{Label: "Editor"}},
		}}
		menu := NewContextMenuWidget(items, anchorX, anchorY)
		if !menu.openSelectedSubmenu() {
			t.Fatal("submenu did not open")
		}
		menuW := menu.menuWidth()
		x := anchorX
		if x+menuW > sw {
			x = sw - menuW
		}
		childW := menu.Submenu.menuWidth()
		childX := x + menuW - 1
		if childX+childW > sw {
			childX = x - childW + 1
		}
		cells := makeGrid(sw, 12)
		cells[anchorY+1][childX-1] = wide
		cells[anchorY+1][childX] = term.Cell{}
		renderMenuOn(menu, cells)

		r := menu.Submenu.GetRect()
		if r.X != childX {
			t.Fatalf("submenu left = %d, want %d", r.X, childX)
		}
		if got := cells[r.Y+1][r.X-1]; got.Ch != ' ' || got.BgStyle != term.StyleActiveLine {
			t.Fatalf("glyph head left of submenu not cleared: %+v", got)
		}
		if got := cells[r.Y+1][r.X].Ch; got != vertical {
			t.Fatalf("submenu left border = %q, want %q", got, vertical)
		}
	})
}

func TestContextMenuClearsFullwidthContinuationAtRightBorder(t *testing.T) {
	const (
		anchorX = 20
		anchorY = 1
	)
	vertical := term.SingleBorderSet().Vertical
	wide := term.Cell{Ch: '界', Style: term.StyleDefault, BgStyle: term.StyleActiveLine}

	t.Run("zero continuation", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		right := anchorX + menu.menuWidth() - 1
		cells := makeGrid(80, 12)
		cells[anchorY+1][right] = wide
		cells[anchorY+1][right+1] = term.Cell{Style: term.StyleDefault, BgStyle: term.StyleActiveLine}
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][right]; got.Ch != vertical {
			t.Fatalf("right border = %+v, want %q", got, vertical)
		}
		if got := cells[anchorY+1][right+1]; got.Ch != ' ' || got.BgStyle != term.StyleActiveLine {
			t.Fatalf("orphan continuation not cleared: %+v", got)
		}
	})

	t.Run("emoji grapheme", func(t *testing.T) {
		menu := NewContextMenuWidget([]ContextMenuItem{{Label: "Copy"}}, anchorX, anchorY)
		right := anchorX + menu.menuWidth() - 1
		cells := makeGrid(80, 12)
		cells[anchorY+1][right] = term.Cell{Ch: '❤', Text: "❤️", Style: term.StyleDefault, BgStyle: term.StyleActiveLine}
		cells[anchorY+1][right+1] = term.Cell{Style: term.StyleDefault, BgStyle: term.StyleActiveLine}
		renderMenuOn(menu, cells)

		if got := cells[anchorY+1][right]; got.Ch != vertical {
			t.Fatalf("right border = %+v, want %q", got, vertical)
		}
		if got := cells[anchorY+1][right+1]; got.Ch != ' ' || got.BgStyle != term.StyleActiveLine {
			t.Fatalf("orphan emoji continuation not cleared: %+v", got)
		}
	})
}
