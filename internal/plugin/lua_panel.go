package plugin

import (
	"fmt"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	lua "github.com/yuin/gopher-lua"
)

const panelTypeName = "panel"

type PanelProxy struct {
	surface     widgets.Surface
	plugin      *Plugin
	descs       []WidgetDesc
	usedRaw     bool
	usedWidgets bool
	descCounts  map[WidgetKind]int
}

func (pp *PanelProxy) wrapSimpleCallback(fn *lua.LFunction) func() {
	p := pp.plugin
	return func() {
		_ = p.CallLuaFunc(fn)
	}
}

func (pp *PanelProxy) wrapBoolCallback(fn *lua.LFunction) func(bool) {
	p := pp.plugin
	return func(b bool) {
		if p.State != nil {
			_ = p.CallLuaFunc(fn, lua.LBool(b))
		}
	}
}

func (pp *PanelProxy) wrapStringCallback(fn *lua.LFunction) func(string) {
	p := pp.plugin
	return func(s string) {
		if p.State != nil {
			_ = p.CallLuaFunc(fn, lua.LString(s))
		}
	}
}

func (pp *PanelProxy) wrapNodeCallback(fn *lua.LFunction) func(*widgets.TreeNode) {
	p := pp.plugin
	return func(node *widgets.TreeNode) {
		if p.State != nil {
			tbl := TreeNodeToLua(p.State, node)
			_ = p.CallLuaFunc(fn, tbl)
		}
	}
}

func (pp *PanelProxy) wrapCommandCallback(fn *lua.LFunction) func(string, *widgets.TreeNode) {
	p := pp.plugin
	return func(command string, node *widgets.TreeNode) {
		if p.State != nil {
			tbl := TreeNodeToLua(p.State, node)
			_ = p.CallLuaFunc(fn, lua.LString(command), tbl)
		}
	}
}

func NewPanelProxy(surface widgets.Surface, plugin *Plugin) *PanelProxy {
	return &PanelProxy{
		surface:    surface,
		plugin:     plugin,
		descCounts: make(map[WidgetKind]int),
	}
}

func (pp *PanelProxy) Descriptors() []WidgetDesc { return pp.descs }
func (pp *PanelProxy) UsedWidgets() bool         { return pp.usedWidgets }
func (pp *PanelProxy) UsedRaw() bool             { return pp.usedRaw }

func (pp *PanelProxy) appendDesc(kind WidgetKind, desc WidgetDesc) {
	idx := pp.descCounts[kind]
	pp.descCounts[kind] = idx + 1
	desc.Kind = kind
	desc.Key = fmt.Sprintf("%s:%d", kind, idx)
	pp.descs = append(pp.descs, desc)
	pp.usedWidgets = true
}

func RegisterPanelType(L *lua.LState) {
	mt := L.NewTypeMetatable(panelTypeName)
	L.SetField(mt, "__index", L.SetFuncs(L.NewTable(), map[string]lua.LGFunction{
		"size":       panelSize,
		"cell":       panelCell,
		"text":       panelText,
		"clear":      panelClear,
		"label":      panelLabelWidget,
		"tree":       panelTreeWidget,
		"list":       panelListWidget,
		"button":     panelButtonWidget,
		"input":      panelInputWidget,
		"vstack":     panelVStackWidget,
		"box":        panelBoxWidget,
		"dropdown":   panelDropdownWidget,
		"title":      panelTitleWidget,
		"keyvalue":   panelKeyValueWidget,
		"scrollview": panelScrollViewWidget,
		"hstack":     panelHStackWidget,
		"divider":    panelDividerWidget,
		"progress":   panelProgressWidget,
		"table":      panelTableWidget,
		"tabs":       panelTabsWidget,
		"pager":      panelPagerWidget,
		"checkbox":   panelCheckboxWidget,
		"redraw":     panelRedraw,
		"markdown":   panelMarkdownWidget,
		"image":      panelImageWidget,
	}))
}

func PushPanelProxy(L *lua.LState, proxy *PanelProxy) *lua.LUserData {
	ud := L.NewUserData()
	ud.Value = proxy
	L.SetMetatable(ud, L.GetTypeMetatable(panelTypeName))
	return ud
}

func checkPanelProxy(L *lua.LState) *PanelProxy {
	ud := L.CheckUserData(1)
	if proxy, ok := ud.Value.(*PanelProxy); ok {
		return proxy
	}
	L.ArgError(1, "panel expected")
	return nil
}

func resolveStyle(L *lua.LState, argPos int) term.Style {
	v := L.Get(argPos)
	if v == nil || v == lua.LNil {
		return term.StyleDefault
	}

	if tbl, ok := v.(*lua.LTable); ok {
		if s := L.GetField(tbl, "style"); s != lua.LNil {
			if mapped, ok := StyleByName(s.String()); ok {
				return mapped
			}
		}
	}

	if str, ok := v.(lua.LString); ok {
		if mapped, ok := StyleByName(string(str)); ok {
			return mapped
		}
	}

	return term.StyleDefault
}

func resolveStyleName(name string) term.Style {
	if s, ok := StyleByName(name); ok {
		return s
	}
	return term.StyleDefault
}

// Raw cell API

func panelSize(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}
	w, h := proxy.surface.Size()
	L.Push(lua.LNumber(w))
	L.Push(lua.LNumber(h))
	return 2
}

func panelCell(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}
	proxy.usedRaw = true
	x := int(L.CheckNumber(2))
	y := int(L.CheckNumber(3))
	ch := L.CheckString(4)
	style := resolveStyle(L, 5)

	runes := []rune(ch)
	if len(runes) > 0 {
		proxy.surface.SetCell(x, y, term.Cell{Ch: runes[0], Style: style})
	}
	return 0
}

func panelText(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}
	proxy.usedRaw = true
	x := int(L.CheckNumber(2))
	y := int(L.CheckNumber(3))
	text := L.CheckString(4)
	style := resolveStyle(L, 5)

	w, _ := proxy.surface.Size()
	proxy.surface.DrawText(x, y, text, w, style)
	return 0
}

func panelClear(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}
	proxy.usedRaw = true
	x := int(L.CheckNumber(2))
	y := int(L.CheckNumber(3))
	w := int(L.CheckNumber(4))
	h := int(L.CheckNumber(5))

	proxy.surface.ClearRect(x, y, w, h, term.StyleDefault)
	return 0
}

// Widget helpers

func panelLabelWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	desc := WidgetDesc{}
	arg := L.Get(2)

	switch v := arg.(type) {
	case lua.LString:
		desc.Text = string(v)
	case *lua.LTable:
		if t := L.GetField(v, "text"); t != lua.LNil {
			desc.Text = t.String()
		}
		if s := L.GetField(v, "style"); s != lua.LNil {
			desc.TextStyle = s.String()
		}
		if b := L.GetField(v, "badge"); b != lua.LNil {
			desc.Badge = b.String()
		}
		if w := L.GetField(v, "width"); w != lua.LNil {
			desc.FixedWidth = int(lua.LVAsNumber(w))
		}
		parseBorders(L, v, &desc)
		parseBoxModel(L, v, &desc)
	default:
		desc.Text = arg.String()
	}

	proxy.appendDesc(WidgetLabel, desc)
	return 0
}

func panelTitleWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	desc := WidgetDesc{}
	arg := L.Get(2)

	switch v := arg.(type) {
	case lua.LString:
		desc.Text = string(v)
	case *lua.LTable:
		if t := L.GetField(v, "text"); t != lua.LNil {
			desc.Text = t.String()
		}
		if b := L.GetField(v, "badge"); b != lua.LNil {
			desc.Badge = b.String()
		}
		if entries, ok := L.GetField(v, "menu").(*lua.LTable); ok {
			desc.Entries = parseLuaMenuEntries(L, entries)
		}
		if fn, ok := L.GetField(v, "on_menu").(*lua.LFunction); ok {
			desc.OnMenu = proxy.wrapStringCallback(fn)
		}
		if icon := L.GetField(v, "icon"); icon != lua.LNil {
			desc.Icon = icon.String()
		}
		if padded := L.GetField(v, "padded"); padded == lua.LTrue {
			desc.Padded = true
		}
		parseBoxModel(L, v, &desc)
	default:
		desc.Text = arg.String()
	}

	proxy.appendDesc(WidgetTitle, desc)
	return 0
}

func panelKeyValueWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	desc := WidgetDesc{}
	tbl := L.CheckTable(2)

	tbl.ForEach(func(_, v lua.LValue) {
		row, ok := v.(*lua.LTable)
		if !ok {
			return
		}
		entry := widgets.KeyValueEntry{}
		if k := L.GetField(row, "key"); k != lua.LNil {
			entry.Key = k.String()
		}
		if val := L.GetField(row, "value"); val != lua.LNil {
			entry.Value = val.String()
		}
		desc.KeyValueEntries = append(desc.KeyValueEntries, entry)
	})

	desc.KeyValueMuted = lua.LVAsBool(L.GetField(tbl, "muted_keys"))
	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetKeyValue, desc)
	return 0
}

func panelTreeWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{Indent: 2}

	if items, ok := L.GetField(tbl, "items").(*lua.LTable); ok {
		desc.Items = LuaTableToTreeNodes(L, items)
	}
	if v := L.GetField(tbl, "indent"); v != lua.LNil {
		desc.Indent = int(lua.LVAsNumber(v))
	}
	if fn, ok := L.GetField(tbl, "on_select").(*lua.LFunction); ok {
		desc.OnSelect = proxy.wrapNodeCallback(fn)
	}
	if fn, ok := L.GetField(tbl, "on_expand").(*lua.LFunction); ok {
		desc.OnExpand = proxy.wrapNodeCallback(fn)
	}
	if fn, ok := L.GetField(tbl, "on_command").(*lua.LFunction); ok {
		desc.OnCommand = proxy.wrapCommandCallback(fn)
	}
	if menu, ok := L.GetField(tbl, "node_menu").(*lua.LTable); ok {
		desc.NodeMenu = parseLuaMenuEntries(L, menu)
	}
	if kc, ok := L.GetField(tbl, "key_commands").(*lua.LTable); ok {
		desc.KeyCommands = parseLuaKeyCommands(L, kc)
	}
	if v := L.GetField(tbl, "select_on_click"); v == lua.LTrue {
		desc.SelectOnClick = true
	}
	if v := L.GetField(tbl, "truncate_left"); v == lua.LTrue {
		desc.TruncateLeft = true
	}
	desc.BadgeRight = L.GetField(tbl, "badge_right") == lua.LTrue
	if v, ok := L.GetField(tbl, "menu_icon").(lua.LString); ok {
		desc.MenuIcon = string(v)
	}
	if v, ok := L.GetField(tbl, "active").(lua.LString); ok {
		desc.ActiveID = string(v)
	}
	if v, ok := L.GetField(tbl, "inset").(lua.LNumber); ok {
		desc.Inset = int(v)
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetTree, desc)
	return 0
}

func panelListWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if items, ok := L.GetField(tbl, "items").(*lua.LTable); ok {
		desc.Items = LuaTableToTreeNodes(L, items)
	}
	if fn, ok := L.GetField(tbl, "on_select").(*lua.LFunction); ok {
		desc.OnSelect = proxy.wrapNodeCallback(fn)
	}
	if fn, ok := L.GetField(tbl, "on_command").(*lua.LFunction); ok {
		desc.OnCommand = proxy.wrapCommandCallback(fn)
	}
	if menu, ok := L.GetField(tbl, "node_menu").(*lua.LTable); ok {
		desc.NodeMenu = parseLuaMenuEntries(L, menu)
	}
	if kc, ok := L.GetField(tbl, "key_commands").(*lua.LTable); ok {
		desc.KeyCommands = parseLuaKeyCommands(L, kc)
	}
	if v := L.GetField(tbl, "select_on_click"); v == lua.LTrue {
		desc.SelectOnClick = true
	}
	if v := L.GetField(tbl, "truncate_left"); v == lua.LTrue {
		desc.TruncateLeft = true
	}
	desc.BadgeRight = L.GetField(tbl, "badge_right") == lua.LTrue
	if v, ok := L.GetField(tbl, "menu_icon").(lua.LString); ok {
		desc.MenuIcon = string(v)
	}
	if v, ok := L.GetField(tbl, "active").(lua.LString); ok {
		desc.ActiveID = string(v)
	}
	if v, ok := L.GetField(tbl, "inset").(lua.LNumber); ok {
		desc.Inset = int(v)
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetList, desc)
	return 0
}

func panelButtonWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if v := L.GetField(tbl, "label"); v != lua.LNil {
		desc.Label = v.String()
	}
	if spans, ok := L.GetField(tbl, "spans").(*lua.LTable); ok {
		desc.Spans = parseButtonSpans(L, spans)
	}
	if fn, ok := L.GetField(tbl, "on_click").(*lua.LFunction); ok {
		desc.OnClick = proxy.wrapSimpleCallback(fn)
	}
	desc.Disabled = lua.LVAsBool(L.GetField(tbl, "disabled"))
	desc.Variant = buttonVariant(L.GetField(tbl, "style"))

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetButton, desc)
	return 0
}

// parseButtonSpans reads {{text = "...", style = "name"}, ...}. An unknown
// style name keeps the button's own style for that run.
func parseButtonSpans(L *lua.LState, tbl *lua.LTable) []widgets.ButtonSpan {
	var spans []widgets.ButtonSpan
	l := tbl.Len()
	for i := 1; i <= l; i++ {
		entry, ok := tbl.RawGetInt(i).(*lua.LTable)
		if !ok {
			continue
		}
		text := lua.LVAsString(L.GetField(entry, "text"))
		if text == "" {
			continue
		}
		span := widgets.ButtonSpan{Text: text}
		if v := L.GetField(entry, "style"); v != lua.LNil {
			if mapped, ok := StyleByName(lua.LVAsString(v)); ok {
				span.Style = mapped
			}
		}
		spans = append(spans, span)
	}
	return spans
}

var buttonVariants = map[string]widgets.ButtonVariant{
	"filled":  widgets.ButtonFilled,
	"link":    widgets.ButtonLink,
	"bracket": widgets.ButtonBracket,
	"inverse": widgets.ButtonInverse,
	"muted":   widgets.ButtonMuted,
}

// Plugin buttons are filled unless they ask otherwise: a bare label is hard to
// tell from text in a panel.
func buttonVariant(v lua.LValue) widgets.ButtonVariant {
	if variant, ok := buttonVariants[lua.LVAsString(v)]; ok {
		return variant
	}
	return widgets.ButtonFilled
}

func panelCheckboxWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if v := L.GetField(tbl, "label"); v != lua.LNil {
		desc.Label = v.String()
	}
	if v := L.GetField(tbl, "checked"); v != lua.LNil {
		desc.Checked = lua.LVAsBool(v)
	}
	if v := L.GetField(tbl, "style"); v != lua.LNil {
		desc.StyleName = v.String()
	}
	if fn, ok := L.GetField(tbl, "on_change").(*lua.LFunction); ok {
		desc.OnChangeBool = proxy.wrapBoolCallback(fn)
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetCheckbox, desc)
	return 0
}

func panelInputWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	switch v := L.GetField(tbl, "value").(type) {
	case lua.LString, lua.LNumber:
		value := lua.LVAsString(v)
		desc.InputValue = &value
	}

	if v := L.GetField(tbl, "placeholder"); v != lua.LNil {
		desc.Placeholder = v.String()
	}
	if v := L.GetField(tbl, "prefix"); v != lua.LNil {
		desc.Prefix = v.String()
	}
	if fn, ok := L.GetField(tbl, "on_change").(*lua.LFunction); ok {
		desc.OnChange = proxy.wrapStringCallback(fn)
	}
	if fn, ok := L.GetField(tbl, "on_submit").(*lua.LFunction); ok {
		desc.OnSubmit = proxy.wrapStringCallback(fn)
	}
	if v := L.GetField(tbl, "clear_on_submit"); v != lua.LNil {
		desc.ClearOnSubmit = lua.LVAsBool(v)
	}
	desc.Multiline = lua.LVAsBool(L.GetField(tbl, "multiline"))
	desc.Wrap = desc.Multiline || lua.LVAsBool(L.GetField(tbl, "wrap"))
	if v := L.GetField(tbl, "min_rows"); v != lua.LNil {
		desc.MinRows = int(min(max(float64(lua.LVAsNumber(v)), 0), 1000))
	}
	if v := L.GetField(tbl, "max_rows"); v != lua.LNil {
		desc.MaxRows = int(min(max(float64(lua.LVAsNumber(v)), 0), 1000))
	}
	desc.Autofocus = lua.LVAsBool(L.GetField(tbl, "autofocus"))
	desc.Border = lua.LVAsBool(L.GetField(tbl, "border"))
	desc.Password = lua.LVAsBool(L.GetField(tbl, "password"))
	if v := L.GetField(tbl, "title"); v != lua.LNil {
		desc.BoxTitle = v.String()
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetInput, desc)
	return 0
}

func parseBorders(L *lua.LState, tbl *lua.LTable, desc *WidgetDesc) {
	if v := L.GetField(tbl, "border"); v != lua.LNil {
		desc.Border = lua.LVAsBool(v)
	}
	for _, field := range []struct {
		name string
		dst  *bool
	}{
		{"border_top", &desc.BorderTop},
		{"border_bottom", &desc.BorderBottom},
		{"border_left", &desc.BorderLeft},
		{"border_right", &desc.BorderRight},
	} {
		if v := L.GetField(tbl, field.name); v != lua.LNil {
			*field.dst = lua.LVAsBool(v)
		}
	}
}

func parseBoxModel(L *lua.LState, tbl *lua.LTable, desc *WidgetDesc) {
	for _, field := range []struct {
		name string
		dst  *int
	}{
		{"margin_top", &desc.MarginTop},
		{"margin_bottom", &desc.MarginBottom},
		{"margin_left", &desc.MarginLeft},
		{"margin_right", &desc.MarginRight},
		{"padding_top", &desc.PaddingTop},
		{"padding_bottom", &desc.PaddingBottom},
		{"padding_left", &desc.PaddingLeft},
		{"padding_right", &desc.PaddingRight},
	} {
		if v := L.GetField(tbl, field.name); v != lua.LNil {
			*field.dst = int(lua.LVAsNumber(v))
		}
	}
	desc.PaddingXSet = L.GetField(tbl, "padding_left") != lua.LNil || L.GetField(tbl, "padding_right") != lua.LNil
}

func parseLuaKeyCommands(_ *lua.LState, tbl *lua.LTable) map[rune]string {
	m := map[rune]string{}
	tbl.ForEach(func(k, v lua.LValue) {
		key := k.String()
		cmd := v.String()
		if len(key) == 1 && cmd != "" {
			m[rune(key[0])] = cmd
		}
	})
	return m
}

func parseLuaMenuEntries(L *lua.LState, tbl *lua.LTable) []widgets.MenuEntry {
	var entries []widgets.MenuEntry
	tbl.ForEach(func(_, v lua.LValue) {
		entry, ok := v.(*lua.LTable)
		if !ok {
			return
		}
		me := widgets.MenuEntry{}
		if label := L.GetField(entry, "label"); label != lua.LNil {
			me.Label = label.String()
		}
		if cmd := L.GetField(entry, "command"); cmd != lua.LNil {
			me.Command = cmd.String()
		}
		if sep := L.GetField(entry, "separator"); sep != lua.LNil {
			me.Separator = lua.LVAsBool(sep)
		}
		if checked := L.GetField(entry, "checked"); checked != lua.LNil {
			value := lua.LVAsBool(checked)
			me.Checked = &value
		}
		entries = append(entries, me)
	})
	return entries
}

func collectChildren(L *lua.LState, proxy *PanelProxy, fn *lua.LFunction) []WidgetDesc {
	child := &PanelProxy{
		surface:    proxy.surface,
		plugin:     proxy.plugin,
		descCounts: make(map[WidgetKind]int),
	}
	ud := PushPanelProxy(L, child)
	if err := L.CallByParam(lua.P{Fn: fn, NRet: 0, Protect: true}, ud); err != nil {
		proxy.plugin.logError("widget builder", err)
	}
	return child.descs
}

func panelVStackWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if fn, ok := L.GetField(tbl, "render").(*lua.LFunction); ok {
		desc.Children = collectChildren(L, proxy, fn)
	}
	if v := L.GetField(tbl, "gap"); v != lua.LNil {
		desc.Gap = int(lua.LVAsNumber(v))
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetVStack, desc)
	return 0
}

func panelHStackWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if fn, ok := L.GetField(tbl, "render").(*lua.LFunction); ok {
		desc.Children = collectChildren(L, proxy, fn)
	}
	if v := L.GetField(tbl, "gap"); v != lua.LNil {
		desc.Gap = int(lua.LVAsNumber(v))
	}
	if v := L.GetField(tbl, "height"); v != lua.LNil {
		desc.FixedHeight = int(lua.LVAsNumber(v))
	}
	if v, ok := L.GetField(tbl, "align").(lua.LString); ok {
		desc.Align = string(v)
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetHStack, desc)
	return 0
}

func panelDividerWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	desc := WidgetDesc{}
	proxy.appendDesc(WidgetDivider, desc)
	return 0
}

func panelScrollViewWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if fn, ok := L.GetField(tbl, "render").(*lua.LFunction); ok {
		desc.Children = collectChildren(L, proxy, fn)
	}
	desc.Follow = lua.LVAsBool(L.GetField(tbl, "follow"))
	desc.KeyScroll = lua.LVAsBool(L.GetField(tbl, "key_scroll"))

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetScrollView, desc)
	return 0
}

func panelBoxWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if fn, ok := L.GetField(tbl, "render").(*lua.LFunction); ok {
		desc.Children = collectChildren(L, proxy, fn)
	}
	parseBorders(L, tbl, &desc)
	if v := L.GetField(tbl, "height"); v != lua.LNil {
		desc.FixedHeight = int(lua.LVAsNumber(v))
	}
	if v := L.GetField(tbl, "title"); v != lua.LNil {
		desc.BoxTitle = v.String()
	}
	if v := L.GetField(tbl, "width"); v != lua.LNil {
		desc.FixedWidth = int(lua.LVAsNumber(v))
	}
	parseBoxModel(L, tbl, &desc)

	proxy.appendDesc(WidgetBox, desc)
	return 0
}

func panelDropdownWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if v := L.GetField(tbl, "label"); v != lua.LNil {
		desc.Label = v.String()
	}

	if entries, ok := L.GetField(tbl, "entries").(*lua.LTable); ok {
		desc.Entries = parseLuaMenuEntries(L, entries)
	}

	if fn, ok := L.GetField(tbl, "on_menu").(*lua.LFunction); ok {
		desc.OnMenu = proxy.wrapStringCallback(fn)
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetDropdown, desc)
	return 0
}

func panelProgressWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if v := L.GetField(tbl, "value"); v != lua.LNil {
		desc.Value = float64(lua.LVAsNumber(v))
	}
	if v := L.GetField(tbl, "style"); v != lua.LNil {
		desc.StyleName = v.String()
	}
	if v := L.GetField(tbl, "char"); v != lua.LNil {
		s := v.String()
		if len([]rune(s)) > 0 {
			desc.Char = []rune(s)[0]
		}
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetProgress, desc)
	return 0
}

func panelTableWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}

	if cols, ok := L.GetField(tbl, "columns").(*lua.LTable); ok {
		cols.ForEach(func(_, v lua.LValue) {
			ct, ok := v.(*lua.LTable)
			if !ok {
				return
			}
			col := widgets.TableColumn{
				Label: L.GetField(ct, "label").String(),
			}
			if w := L.GetField(ct, "width"); w != lua.LNil {
				col.Width = int(lua.LVAsNumber(w))
			}
			if w := L.GetField(ct, "min_width"); w != lua.LNil {
				col.MinWidth = int(lua.LVAsNumber(w))
			}
			if a := L.GetField(ct, "align"); a != lua.LNil {
				col.Align = a.String()
			}
			if acts, ok := L.GetField(ct, "actions").(*lua.LTable); ok {
				col.Actions = parseLuaTableActions(L, acts)
			}
			desc.Columns = append(desc.Columns, col)
		})
	}

	if rows, ok := L.GetField(tbl, "rows").(*lua.LTable); ok {
		rows.ForEach(func(_, rv lua.LValue) {
			rt, ok := rv.(*lua.LTable)
			if !ok {
				return
			}
			var row []string
			rt.ForEach(func(_, cv lua.LValue) {
				row = append(row, cv.String())
			})
			desc.Rows = append(desc.Rows, row)
		})
	}

	if fn, ok := L.GetField(tbl, "on_select").(*lua.LFunction); ok {
		luaFn := fn
		desc.OnSelectIndex = func(rowIndex int) {
			if proxy.plugin != nil && proxy.plugin.State != nil {
				_ = proxy.plugin.CallLuaFunc(luaFn, lua.LNumber(rowIndex+1))
			}
		}
	}
	if fn, ok := L.GetField(tbl, "on_activate").(*lua.LFunction); ok {
		luaFn := fn
		desc.OnActivateIndex = func(rowIndex int) {
			if proxy.plugin != nil && proxy.plugin.State != nil {
				_ = proxy.plugin.CallLuaFunc(luaFn, lua.LNumber(rowIndex+1))
			}
		}
	}
	if fn, ok := L.GetField(tbl, "on_command").(*lua.LFunction); ok {
		luaFn := fn
		desc.OnCommandStr = func(command string, rowIndex int) {
			if proxy.plugin != nil && proxy.plugin.State != nil {
				_ = proxy.plugin.CallLuaFunc(luaFn, lua.LString(command), lua.LNumber(rowIndex+1))
			}
		}
	}
	if menu, ok := L.GetField(tbl, "node_menu").(*lua.LTable); ok {
		desc.NodeMenu = parseLuaMenuEntries(L, menu)
	}
	if kc, ok := L.GetField(tbl, "key_commands").(*lua.LTable); ok {
		desc.KeyCommands = parseLuaKeyCommands(L, kc)
	}
	if rs, ok := L.GetField(tbl, "row_styles").(*lua.LTable); ok {
		desc.RowStyles = make([]term.Style, rs.MaxN())
		for i := range desc.RowStyles {
			if name := rs.RawGetInt(i + 1); name != lua.LNil {
				desc.RowStyles[i] = resolveStyleName(name.String())
			}
		}
	}
	if v, ok := L.GetField(tbl, "selected").(lua.LNumber); ok {
		desc.Selected = int(v)
	}
	desc.Loading = lua.LVAsBool(L.GetField(tbl, "loading"))
	if v := L.GetField(tbl, "empty"); v != lua.LNil {
		desc.EmptyText = v.String()
	}
	if v, ok := L.GetField(tbl, "inset").(lua.LNumber); ok {
		desc.Inset = int(v)
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetTable, desc)
	return 0
}

func parseLuaTableActions(L *lua.LState, tbl *lua.LTable) []widgets.TableAction {
	var actions []widgets.TableAction
	tbl.ForEach(func(_, v lua.LValue) {
		at, ok := v.(*lua.LTable)
		if !ok {
			return
		}
		a := widgets.TableAction{
			Label:   lua.LVAsString(L.GetField(at, "label")),
			Command: lua.LVAsString(L.GetField(at, "command")),
		}
		if name := L.GetField(at, "style"); name != lua.LNil {
			a.Style = resolveStyleName(name.String())
		}
		switch menu := L.GetField(at, "menu").(type) {
		case *lua.LTable:
			a.Menu = true
			a.Entries = parseLuaMenuEntries(L, menu)
		case lua.LBool:
			a.Menu = bool(menu)
		}
		if a.Label == "" && !a.Menu {
			return
		}
		actions = append(actions, a)
	})
	return actions
}

func panelTabsWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}
	if items, ok := L.GetField(tbl, "items").(*lua.LTable); ok {
		items.ForEach(func(_, v lua.LValue) {
			it, ok := v.(*lua.LTable)
			if !ok {
				return
			}
			id := L.GetField(it, "id").String()
			label := id
			if l := L.GetField(it, "label"); l != lua.LNil {
				label = l.String()
			}
			desc.TabItems = append(desc.TabItems, widgets.TabItem{ID: id, Label: label})
		})
	}
	if v := L.GetField(tbl, "active"); v != lua.LNil {
		desc.ActiveTab = v.String()
	}
	if fn, ok := L.GetField(tbl, "on_change").(*lua.LFunction); ok {
		desc.OnTabChange = proxy.wrapStringCallback(fn)
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetTabs, desc)
	return 0
}

func panelPagerWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	tbl := L.CheckTable(2)
	desc := WidgetDesc{}
	desc.PagerOffset = int(lua.LVAsNumber(L.GetField(tbl, "offset")))
	desc.PagerLimit = int(lua.LVAsNumber(L.GetField(tbl, "limit")))
	desc.PagerTotal = int(lua.LVAsNumber(L.GetField(tbl, "total")))
	if fn, ok := L.GetField(tbl, "on_change").(*lua.LFunction); ok {
		p := proxy.plugin
		desc.OnPage = func(offset int) {
			if p != nil && p.State != nil {
				_ = p.CallLuaFunc(fn, lua.LNumber(offset))
			}
		}
	}

	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetPager, desc)
	return 0
}

func panelMarkdownWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}

	desc := WidgetDesc{}
	arg := L.Get(2)
	switch v := arg.(type) {
	case lua.LString:
		desc.MarkdownContent = string(v)
	case *lua.LTable:
		if t := L.GetField(v, "text"); t != lua.LNil {
			desc.MarkdownContent = t.String()
		}
		desc.Follow = lua.LVAsBool(L.GetField(v, "follow"))
		desc.KeyScroll = lua.LVAsBool(L.GetField(v, "key_scroll"))
		if w := L.GetField(v, "wrap_width"); w != lua.LNil {
			num, ok := w.(lua.LNumber)
			if !ok || int(num) <= 0 || float64(int(num)) != float64(num) {
				L.ArgError(2, "wrap_width must be a positive integer")
				return 0
			}
			desc.WrapWidth = int(num)
		}
		desc.FullWidthDividers = lua.LVAsBool(L.GetField(v, "full_width_dividers"))
		parseBoxModel(L, v, &desc)
	}
	proxy.appendDesc(WidgetMarkdown, desc)
	return 0
}

func panelRedraw(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}
	if proxy.plugin != nil && proxy.plugin.RequestRedraw != nil {
		proxy.plugin.RequestRedraw()
	}
	return 0
}

func panelImageWidget(L *lua.LState) int {
	proxy := checkPanelProxy(L)
	if proxy == nil {
		return 0
	}
	tbl := L.CheckTable(2)
	data, ok := L.GetField(tbl, "data").(lua.LString)
	if !ok {
		L.ArgError(2, "image requires data (encoded PNG, JPEG or GIF bytes)")
		return 0
	}
	desc := WidgetDesc{ImageData: string(data)}
	if v, ok := L.GetField(tbl, "fit").(lua.LString); ok {
		switch string(v) {
		case widgets.ImageFitContain, widgets.ImageFitNone:
			desc.ImageFit = string(v)
		default:
			L.ArgError(2, "image fit must be \"contain\" or \"none\"")
			return 0
		}
	}
	if v := L.GetField(tbl, "alt"); v != lua.LNil {
		desc.ImageAlt = v.String()
	}
	if v := L.GetField(tbl, "height"); v != lua.LNil {
		desc.ImageHeight = int(lua.LVAsNumber(v))
	}
	parseBoxModel(L, tbl, &desc)
	proxy.appendDesc(WidgetImage, desc)
	return 0
}
