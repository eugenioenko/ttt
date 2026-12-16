package app

import (
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func (a *App) initDebugInspectionTabs() {
	p := &a.debugger.panel
	p.flagsLayout = &widgets.WrapStackWidget{Gap: 2}
	p.flagsLayout.Box.PaddingLeft = 1
	p.flagsLayout.Box.PaddingRight = 1
	p.flagsScroll = widgets.NewScrollViewWidget(p.flagsLayout)
	p.flagsScroll.KeyScroll = true
	tabs := widgets.NewTabsWidget(widgets.TabsConfig{ForegroundOnly: true})
	p.inspectionTabs = tabs
	selectTab := func(id string) { p.inspectionTab = id; a.refreshDebugInspectionTabs() }
	tabs.Config.OnTabClick = func(index int) { selectTab(tabs.Config.Items[index].ID) }
	tabs.Config.OnOverflow = func(x, y int) {
		var entries []widgets.MenuEntry
		for _, index := range tabs.HiddenTabs() {
			item := tabs.Config.Items[index]
			entries = append(entries, widgets.MenuEntry{Label: item.Label, Command: item.ID})
		}
		a.showWidgetMenu(entries, x, y, selectTab)
	}
}

func (a *App) refreshDebugInspectionTabs() {
	p := &a.debugger.panel
	active := "variables"
	rows := p.scopes
	body := widgets.Widget(p.variables)
	var items []widgets.TabItem
	header := widgets.Widget(p.variablesHeading)
	padding := 0
	if len(p.registers)+len(p.flagScopes) > 0 {
		header = p.inspectionTabs
		items = append(items, widgets.TabItem{ID: "variables", Label: i18n.Text("debug.variables")})
		if len(p.registers) > 0 {
			items = append(items, widgets.TabItem{ID: "registers", Label: i18n.Text("debug.registers")})
		}
		flags := p.registerFlags()
		p.markRegisterChanges(flags)
		if len(flags) > 0 {
			items = append(items, widgets.TabItem{ID: "flags", Label: i18n.Text("debug.flags")})
		}
		for _, item := range items {
			if item.ID == p.inspectionTab {
				active = item.ID
			}
		}
		p.inspectionTabs.SetItems(items)
		p.inspectionTabs.SetActive(active)
		switch active {
		case "registers":
			padding = 1
			rows = p.registers
			if len(rows) == 1 && len(rows[0].Children) > 0 {
				rows = rows[0].Children
			}
		case "flags":
			body = p.flagsScroll
			p.flagsLayout.Children = a.flagCells(flags)
		}
	}
	if p.variablesSection.Children[0] != header || p.variablesSection.Children[2] != body {
		p.variablesSection.Children[2] = body
		p.variablesSection.Children[0] = header
		p.adapter.RebuildFocus()
	}
	p.variables.Config.BadgeRight = active == "registers"
	p.variables.Box.PaddingLeft, p.variables.Box.PaddingRight = padding, padding
	p.variables.SetItems(rows)
}

func (a *App) loadDebugRegisters(r *debugRun, next *debugInspection, expanded map[string]bool) {
	var load func(*widgets.TreeNode)
	load = func(n *widgets.TreeNode) {
		if !n.Expandable {
			return
		}
		a.loadDebugVariables(r, next, n, true, func() {
			for _, child := range n.Children {
				v := next.values[child]
				child.Expanded = expanded[child.ID]
				if child.Expanded || strings.EqualFold(v.Name, "General Purpose Registers") || isStatusRegister(v.Name) {
					load(child)
				}
			}
			if a.debugger.panel.adapter != nil {
				a.refreshDebugInspectionTabs()
			}
		})
	}
	for _, n := range next.registers {
		load(n)
	}
	for _, n := range next.flagScopes {
		load(n)
	}
}

func isAddressRegister(v debugVariable) bool {
	if strings.Join(strings.Fields(v.Type), "") == "void*" {
		return true
	}
	switch strings.ToLower(strings.TrimPrefix(v.Name, "$")) {
	case "rbp", "rsp", "ebp", "esp", "rip", "eip":
		return true
	}
	return false
}

func isStatusRegister(name string) bool {
	switch strings.ToLower(strings.TrimPrefix(name, "$")) {
	case "rflags", "eflags", "nzcv", "cpsr", "pstate", "flags":
		return true
	}
	return false
}

func walkDebugRows(nodes []*widgets.TreeNode, visit func(*widgets.TreeNode)) {
	for _, n := range nodes {
		visit(n)
		walkDebugRows(n.Children, visit)
	}
}

func (p *debugInspection) registerSnapshot() map[string]string {
	values := make(map[string]string)
	collect := func(n *widgets.TreeNode) { values[n.ID] = p.values[n].Value }
	walkDebugRows(p.registers, collect)
	walkDebugRows(p.flagScopes, collect)
	walkDebugRows(p.registerFlags(), collect)
	return values
}

func (p *debugInspection) markRegisterChanges(flags []*widgets.TreeNode) {
	mark := func(n *widgets.TreeNode) {
		if old, ok := p.registerBaseline[n.ID]; ok && p.values[n].Value != old {
			n.BadgeStyle = term.StyleDiffModified
		}
	}
	walkDebugRows(p.registers, mark)
	walkDebugRows(flags, mark)
}

func (p *debugInspection) registerFlags() []*widgets.TreeNode {
	var flags []*widgets.TreeNode
	add := func(n *widgets.TreeNode) {
		v := p.values[n]
		if v.Name != "" && (v.Value == "0" || v.Value == "1") {
			flags = append(flags, n)
		}
	}
	walkDebugRows(p.flagScopes, add)
	walkDebugRows(p.registers, func(n *widgets.TreeNode) {
		if isStatusRegister(p.values[n].Name) {
			if len(n.Children) == 0 {
				flags = append(flags, p.summaryFlags[n]...)
			}
			for _, child := range n.Children {
				add(child)
			}
		}
	})
	return flags
}

func (p *debugInspection) addSummaryFlags(register *widgets.TreeNode, raw string) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "[") || !strings.HasSuffix(raw, "]") {
		return
	}
	names := strings.Fields(raw[1 : len(raw)-1])
	for _, name := range names {
		if name[0] < 'A' || name[0] > 'Z' {
			return
		}
		for _, c := range name {
			if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
				return
			}
		}
	}
	for _, name := range names {
		n := &widgets.TreeNode{ID: register.ID + "/" + name, Label: name + " = 1"}
		p.values[n] = debugVariable{Name: name, Value: "1"}
		p.summaryFlags[register] = append(p.summaryFlags[register], n)
	}
}

type debugFlagCell struct {
	*widgets.VStackWidget
	width  int
	onMenu func(int, int)
}

func (c *debugFlagCell) Width() int { return c.width }

func (c *debugFlagCell) HandleEvent(ev tcell.Event) widgets.EventResult {
	if mouse, ok := ev.(*tcell.EventMouse); ok && mouse.Buttons()&tcell.Button2 != 0 {
		x, y := mouse.Position()
		if c.GetRect().Contains(x, y) {
			c.onMenu(x, y)
			return widgets.EventConsumed
		}
	}
	return c.VStackWidget.HandleEvent(ev)
}

func (a *App) flagCells(flags []*widgets.TreeNode) []widgets.Widget {
	p := &a.debugger.panel
	cells := make([]widgets.Widget, 0, len(flags))
	for _, n := range flags {
		v := p.values[n]
		width := max(textwidth.String(v.Name), textwidth.String(v.Value))
		style := term.StyleMuted
		if v.Value == "1" {
			style = term.StyleHoverBold
		}
		if n.BadgeStyle == term.StyleDiffModified {
			style = n.BadgeStyle
		}
		name := widgets.NewLabelWidget(widgets.LabelConfig{Text: v.Name})
		value := widgets.NewLabelWidget(widgets.LabelConfig{Text: v.Value, Style: style})
		value.Box.PaddingLeft = (width - textwidth.String(v.Value)) / 2
		cells = append(cells, &debugFlagCell{widgets.NewVStackWidget(name, value), width, func(x, y int) { a.showDebugVariableMenu(nil, n, x, y) }})
	}
	return cells
}
