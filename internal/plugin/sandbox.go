package plugin

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	lua "github.com/yuin/gopher-lua"
)

var processStart = time.Now()

func osTime() int64 {
	return time.Now().Unix()
}

func osClock() float64 {
	return time.Since(processStart).Seconds()
}

func osDate(format string) string {
	t := time.Now()
	r := strings.NewReplacer(
		"%Y", t.Format("2006"),
		"%m", t.Format("01"),
		"%d", t.Format("02"),
		"%H", t.Format("15"),
		"%M", t.Format("04"),
		"%S", t.Format("05"),
		"%c", t.Format("Mon Jan  2 15:04:05 2006"),
		"%A", t.Format("Monday"),
		"%a", t.Format("Mon"),
		"%B", t.Format("January"),
		"%b", t.Format("Jan"),
		"%p", t.Format("PM"),
		"%I", t.Format("03"),
		"%Z", t.Format("MST"),
		"%%", "%",
	)
	return r.Replace(format)
}

func NewSandbox() *lua.LState {
	L := lua.NewState(lua.Options{SkipOpenLibs: true})

	for _, pair := range []struct {
		name string
		fn   lua.LGFunction
	}{
		{lua.LoadLibName, lua.OpenPackage},
		{lua.BaseLibName, lua.OpenBase},
		{lua.TabLibName, lua.OpenTable},
		{lua.StringLibName, lua.OpenString},
		{lua.MathLibName, lua.OpenMath},
		{lua.CoroutineLibName, lua.OpenCoroutine},
	} {
		L.Push(L.NewFunction(pair.fn))
		L.Push(lua.LString(pair.name))
		L.Call(1, 0)
	}

	for _, name := range []string{
		"dofile", "loadfile", "load", "loadstring",
		"getfenv", "setfenv",
		"rawset", "rawget",
		"print",
	} {
		L.SetGlobal(name, lua.LNil)
	}

	pkg := L.GetGlobal("package")
	if tbl, ok := pkg.(*lua.LTable); ok {
		loaders := L.GetField(tbl, "loaders")
		if lt, ok := loaders.(*lua.LTable); ok {
			preload := lt.RawGetInt(1)
			for i := lt.Len(); i >= 1; i-- {
				lt.Remove(i)
			}
			lt.RawSetInt(1, preload)
		}
	}

	osMod := L.NewTable()
	L.SetField(osMod, "time", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNumber(float64(osTime())))
		return 1
	}))
	L.SetField(osMod, "clock", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNumber(osClock()))
		return 1
	}))
	L.SetField(osMod, "date", L.NewFunction(func(L *lua.LState) int {
		format := L.OptString(1, "%c")
		L.Push(lua.LString(osDate(format)))
		return 1
	}))
	L.SetGlobal("os", osMod)

	cryptoMod := L.NewTable()
	L.SetField(cryptoMod, "random_bytes", L.NewFunction(func(L *lua.LState) int {
		n := L.CheckInt(1)
		if n < 1 || n > 1024 {
			L.ArgError(1, "byte count must be between 1 and 1024")
			return 0
		}
		buf := make([]byte, n)
		if _, err := rand.Read(buf); err != nil {
			L.RaiseError("crypto error: %s", err.Error())
			return 0
		}
		L.Push(lua.LString(hex.EncodeToString(buf)))
		return 1
	}))
	L.SetField(cryptoMod, "uuid", L.NewFunction(func(L *lua.LState) int {
		var buf [16]byte
		if _, err := rand.Read(buf[:]); err != nil {
			L.RaiseError("crypto error: %s", err.Error())
			return 0
		}
		buf[6] = (buf[6] & 0x0f) | 0x40
		buf[8] = (buf[8] & 0x3f) | 0x80
		s := hex.EncodeToString(buf[:])
		uuid := s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
		L.Push(lua.LString(uuid))
		return 1
	}))
	L.SetField(cryptoMod, "base64_encode", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LString(base64.StdEncoding.EncodeToString([]byte(L.CheckString(1)))))
		return 1
	}))
	L.SetField(cryptoMod, "base64_decode", L.NewFunction(func(L *lua.LState) int {
		s := strings.TrimSpace(L.CheckString(1))
		out, err := base64.StdEncoding.DecodeString(s)
		if err != nil && !strings.Contains(s, "=") {
			out, err = base64.RawStdEncoding.DecodeString(s)
		}
		if err != nil {
			L.Push(lua.LNil)
			L.Push(lua.LString(err.Error()))
			return 2
		}
		L.Push(lua.LString(out))
		return 1
	}))
	L.SetGlobal("crypto", cryptoMod)

	return L
}

// parsePanelIcon drops an invalid icon rather than failing the plugin's load:
// the panel still works, identified by its title.
func parsePanelIcon(L *lua.LState, p *Plugin, value lua.LValue) PanelIcon {
	switch v := value.(type) {
	case *lua.LNilType:
		return PanelIcon{}
	case lua.LString:
		icon := validPanelGlyph(p, "sidebar.icon", v)
		return PanelIcon{Plain: icon, Nerd: icon}
	case *lua.LTable:
		return PanelIcon{
			Plain: validPanelGlyph(p, "sidebar.icon.plain", L.GetField(v, "plain")),
			Nerd:  validPanelGlyph(p, "sidebar.icon.nerd", L.GetField(v, "nerd")),
		}
	}
	p.warnInvalidIcon("sidebar.icon", fmt.Sprintf("must be a string or a table with plain and nerd, got %s", value.Type()))
	return PanelIcon{}
}

// warnInvalidIcon bypasses logError: an icon the tab can do without must not
// count toward the errors that disable a plugin.
func (p *Plugin) warnInvalidIcon(field, problem string) {
	slog.Warn("plugin icon ignored", "plugin", p.Name, "field", field, "problem", problem)
	if p.Log != nil {
		p.Log("warn", field+": "+problem)
	}
}

func validPanelGlyph(p *Plugin, field string, value lua.LValue) string {
	if value == lua.LNil {
		return ""
	}
	glyph, ok := value.(lua.LString)
	r := []rune(string(glyph))
	// Private-use glyphs measure two columns under RUNEWIDTH_EASTASIAN, but
	// that must not reject a Nerd Font icon.
	if !ok || len(r) != 1 || (textwidth.Rune(r[0]) != 1 && !unicode.Is(unicode.Co, r[0])) {
		p.warnInvalidIcon(field, fmt.Sprintf("must be one single-width character, got %q", value.String()))
		return ""
	}
	return string(glyph)
}

func setupTTTModule(L *lua.LState, p *Plugin) {
	RegisterPanelType(L)

	loader := func(L *lua.LState) int {
		mod := L.NewTable()
		setupDialogFunctions(L, mod, p)
		setupToastFunctions(L, mod, p)
		setupChangesFunctions(L, mod, p)

		L.SetField(mod, "register", L.NewFunction(func(L *lua.LState) int {
			tbl := L.CheckTable(1)

			sidebar := L.GetField(tbl, "sidebar")
			if st, ok := sidebar.(*lua.LTable); ok {
				if err := p.Granted.Check("panel.sidebar"); err != nil {
					L.ArgError(1, "panel.sidebar permission not granted")
					return 0
				}
				if title := L.GetField(st, "title"); title != lua.LNil {
					p.SidebarTitle = title.String()
				}
				p.SidebarIcon = parsePanelIcon(L, p, L.GetField(st, "icon"))
				if fn, ok := L.GetField(st, "render").(*lua.LFunction); ok {
					p.RenderFunc = fn
				}
				if fn, ok := L.GetField(st, "on_event").(*lua.LFunction); ok {
					p.EventFunc = fn
				}
				if actions, ok := L.GetField(st, "actions").(*lua.LTable); ok {
					p.SidebarMenuEntries = parseLuaMenuEntries(L, actions)
				}
				if fn, ok := L.GetField(st, "on_action").(*lua.LFunction); ok {
					p.sidebarMenuFunc = fn
				}
			}

			bottom := L.GetField(tbl, "bottom")
			if bt, ok := bottom.(*lua.LTable); ok {
				if err := p.Granted.Check("panel.bottom"); err != nil {
					L.ArgError(1, "panel.bottom permission not granted")
					return 0
				}
				if title := L.GetField(bt, "title"); title != lua.LNil {
					p.BottomTitle = title.String()
				}
				if fn, ok := L.GetField(bt, "render").(*lua.LFunction); ok {
					p.BottomRenderFunc = fn
				}
				if fn, ok := L.GetField(bt, "on_event").(*lua.LFunction); ok {
					p.BottomEventFunc = fn
				}
			}

			commands := L.GetField(tbl, "commands")
			if ct, ok := commands.(*lua.LTable); ok {
				if err := p.Granted.Check("commands"); err != nil {
					L.ArgError(1, "commands permission not granted")
					return 0
				}
				ct.ForEach(func(_ lua.LValue, v lua.LValue) {
					entry, ok := v.(*lua.LTable)
					if !ok {
						return
					}
					id := L.GetField(entry, "id")
					title := L.GetField(entry, "title")
					handler, hOk := L.GetField(entry, "handler").(*lua.LFunction)
					if id == lua.LNil || title == lua.LNil || !hOk {
						return
					}
					fn := handler
					p.Commands = append(p.Commands, PluginCommand{
						ID:      id.String(),
						Title:   title.String(),
						Handler: func() error { return p.CallLuaFunc(fn) },
					})
				})
			}

			keybindings := L.GetField(tbl, "keybindings")
			if kt, ok := keybindings.(*lua.LTable); ok {
				if err := p.Granted.Check("keybindings"); err != nil {
					L.ArgError(1, "keybindings permission not granted")
					return 0
				}
				kt.ForEach(func(_ lua.LValue, v lua.LValue) {
					entry, ok := v.(*lua.LTable)
					if !ok {
						return
					}
					key := L.GetField(entry, "key")
					cmd := L.GetField(entry, "command")
					if key == lua.LNil || cmd == lua.LNil {
						return
					}
					p.PluginKeybindings = append(p.PluginKeybindings, PluginKeybinding{
						Key:     key.String(),
						Command: cmd.String(),
					})
				})
			}

			if ft, ok := L.GetField(tbl, "file_handlers").(*lua.LTable); ok {
				if err := p.Granted.Check("editor.file_handlers"); err != nil {
					L.ArgError(1, "editor.file_handlers permission not granted")
					return 0
				}
				p.FileHandlers = append(p.FileHandlers, parseFileHandlers(L, ft)...)
			}

			return 0
		}))

		L.SetField(mod, "log", L.NewFunction(func(L *lua.LState) int {
			nargs := L.GetTop()
			var level, message string
			if nargs >= 2 {
				level = L.CheckString(1)
				message = L.CheckString(2)
			} else {
				level = "info"
				message = L.CheckString(1)
			}
			if p.Log != nil {
				p.Log(level, message)
			}
			return 0
		}))

		L.SetField(mod, "notify", L.NewFunction(func(L *lua.LState) int {
			msg := L.CheckString(1)
			level := L.OptString(2, "info")
			if p.Notify != nil {
				p.Notify(msg, level)
			}
			return 0
		}))

		L.SetField(mod, "set_status_item", L.NewFunction(func(L *lua.LState) int {
			side := L.CheckString(1)
			id := L.CheckString(2)
			text := L.CheckString(3)
			priority := 1000
			var onClick func()
			if opts := L.OptTable(4, nil); opts != nil {
				if pv := L.GetField(opts, "priority"); pv != lua.LNil {
					if n, ok := pv.(lua.LNumber); ok {
						priority = int(n)
					}
				}
				if cb := L.GetField(opts, "on_click"); cb != lua.LNil {
					if fn, ok := cb.(*lua.LFunction); ok {
						onClick = func() {
							if err := L.CallByParam(lua.P{Fn: fn, Protect: true}); err != nil {
								p.logError("status_item.on_click", err)
							}
						}
					}
				}
			}
			if p.SetStatusItem != nil {
				p.SetStatusItem(side, p.Name+":"+id, text, priority, onClick)
			}
			return 0
		}))

		L.SetField(mod, "remove_status_item", L.NewFunction(func(L *lua.LState) int {
			id := L.CheckString(1)
			if p.RemoveStatusItem != nil {
				p.RemoveStatusItem(p.Name + ":" + id)
			}
			return 0
		}))

		L.SetField(mod, "set_echo", L.NewFunction(func(L *lua.LState) int {
			text := L.CheckString(1)
			if p.SetEcho != nil {
				p.SetEcho(text)
			}
			return 0
		}))

		L.SetField(mod, "clear_echo", L.NewFunction(func(L *lua.LState) int {
			if p.SetEcho != nil {
				p.SetEcho("")
			}
			return 0
		}))

		L.SetField(mod, "exec_command", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("commands"); err != nil {
				L.ArgError(1, "commands permission not granted")
				return 0
			}
			id := L.CheckString(1)
			ok := false
			if p.ExecCommand != nil {
				ok = p.ExecCommand(id)
			}
			L.Push(lua.LBool(ok))
			return 1
		}))

		L.SetField(mod, "command_line", newCommandLineModule(L, p))

		L.SetField(mod, "list_commands", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("commands"); err != nil {
				L.ArgError(1, "commands permission not granted")
				return 0
			}
			tbl := L.NewTable()
			if p.ListCommands != nil {
				for _, cmd := range p.ListCommands() {
					entry := L.NewTable()
					L.SetField(entry, "id", lua.LString(cmd.ID))
					L.SetField(entry, "title", lua.LString(cmd.Title))
					tbl.Append(entry)
				}
			}
			L.Push(tbl)
			return 1
		}))

		L.SetField(mod, "clipboard_write", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("commands"); err != nil {
				L.ArgError(1, "commands permission not granted")
				return 0
			}
			text := L.CheckString(1)
			if p.ClipboardWrite != nil {
				p.ClipboardWrite(text)
			}
			return 0
		}))

		L.SetField(mod, "clipboard_read", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("clipboard.read"); err != nil {
				L.ArgError(1, "clipboard.read permission not granted")
				return 0
			}
			text := ""
			if p.ClipboardRead != nil {
				text = p.ClipboardRead()
			}
			L.Push(lua.LString(text))
			return 1
		}))

		L.SetField(mod, "show_info", L.NewFunction(func(L *lua.LState) int {
			title := L.CheckString(1)
			tbl := L.CheckTable(2)
			var entries []widgets.KeyValueEntry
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
				entries = append(entries, entry)
			})
			if p.ShowInfoDialog != nil {
				p.ShowInfoDialog(title, entries)
			}
			return 0
		}))

		L.SetField(mod, "confirm", L.NewFunction(func(L *lua.LState) int {
			message := L.CheckString(1)
			callback := L.CheckFunction(2)
			confirmLabel := L.OptString(3, "OK")
			cancelLabel := L.OptString(4, "Cancel")
			if p.ShowConfirmDialog != nil {
				p.ShowConfirmDialog(message, confirmLabel, cancelLabel, func() {
					if err := p.CallLuaFunc(callback); err != nil {
						p.logError("confirm callback", err)
					}
				})
			}
			return 0
		}))

		L.SetField(mod, "open_drawer", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("panel.drawer"); err != nil {
				L.ArgError(1, "panel.drawer permission not granted")
				return 0
			}
			tbl := L.CheckTable(1)
			renderFunc, ok := L.GetField(tbl, "render").(*lua.LFunction)
			if !ok {
				L.ArgError(1, "render function required")
				return 0
			}
			width := 40
			minWidth := 20
			if w := L.GetField(tbl, "width"); w != lua.LNil {
				if n, ok := w.(lua.LNumber); ok {
					width = int(n)
				}
			}
			if mw := L.GetField(tbl, "min_width"); mw != lua.LNil {
				if n, ok := mw.(lua.LNumber); ok {
					minWidth = int(n)
				}
			}
			side := "right"
			if s := L.GetField(tbl, "side"); s != lua.LNil {
				if sv := s.String(); sv == "left" || sv == "right" {
					side = sv
				}
			}
			panel := NewPluginPanelWidget(p, renderFunc, nil)
			if p.OpenDrawer != nil {
				p.OpenDrawer(panel, width, minWidth, side)
			} else {
				p.pendingDrawer = &pendingDrawerCall{
					panel: panel, width: width, minWidth: minWidth, side: side,
				}
			}
			return 0
		}))

		showPanel := func(focus bool) lua.LGFunction {
			return func(L *lua.LState) int {
				area := L.CheckString(1)
				perm := map[string]string{"bottom": "panel.bottom", "sidebar": "panel.sidebar"}[area]
				if perm == "" {
					L.ArgError(1, `area must be "bottom" or "sidebar"`)
					return 0
				}
				if err := p.Granted.Check(perm); err != nil {
					L.ArgError(1, perm+" permission not granted")
					return 0
				}
				if p.ShowPanel == nil {
					L.Push(lua.LFalse)
					return 1
				}
				shown, err := p.ShowPanel(area, focus)
				if err != nil {
					L.RaiseError("%s", err.Error())
					return 0
				}
				L.Push(lua.LBool(shown))
				return 1
			}
		}
		L.SetField(mod, "show_panel", L.NewFunction(showPanel(false)))
		L.SetField(mod, "focus_panel", L.NewFunction(showPanel(true)))

		L.SetField(mod, "close_drawer", L.NewFunction(func(L *lua.LState) int {
			if p.CloseDrawer != nil {
				p.CloseDrawer()
			}
			return 0
		}))

		L.SetField(mod, "open_tab", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("panel.editor"); err != nil {
				L.ArgError(1, "panel.editor permission not granted")
				return 0
			}
			tbl := L.CheckTable(1)
			title := "Plugin"
			if t := L.GetField(tbl, "title"); t != lua.LNil {
				title = t.String()
			}
			renderFunc, ok := L.GetField(tbl, "render").(*lua.LFunction)
			if !ok {
				L.ArgError(1, "render function required")
				return 0
			}
			var eventFunc *lua.LFunction
			if fn, ok := L.GetField(tbl, "on_event").(*lua.LFunction); ok {
				eventFunc = fn
			}
			focus := L.GetField(tbl, "focus") != lua.LFalse
			id, key := title, title
			if v := L.GetField(tbl, "id"); v != lua.LNil {
				id, key = v.String(), p.tabKey(v.String())
				if p.FocusTab != nil && p.FocusTab(key, focus) {
					L.Push(lua.LString(id))
					return 1
				}
			}
			if p.OpenTab != nil {
				panel := NewPluginPanelWidget(p, renderFunc, eventFunc)
				if fn, ok := L.GetField(tbl, "on_close").(*lua.LFunction); ok {
					// Deferred to the main loop: the tab list is mid-update when
					// Close runs, and the callback may open or close tabs.
					panel.OnClose = func() {
						p.SafePostAsync(&PluginAsyncResult{Plugin: p, Callback: func() {
							_ = p.CallLuaFunc(fn)
						}})
					}
				}
				p.OpenTab(key, title, panel)
				if focus && p.FocusTab != nil {
					p.FocusTab(key, true)
				}
			}
			L.Push(lua.LString(id))
			return 1
		}))

		L.SetField(mod, "focus_tab", L.NewFunction(func(L *lua.LState) int {
			if p.Granted.Check("panel.editor") != nil && p.Granted.Check("editor.file_handlers") != nil {
				L.ArgError(1, "panel.editor permission not granted")
				return 0
			}
			id := L.CheckString(1)
			focused := p.FocusTab != nil && (p.FocusTab(p.tabKey(id), true) || p.FocusTab(id, true))
			L.Push(lua.LBool(focused))
			return 1
		}))

		L.SetField(mod, "close_tab", L.NewFunction(func(L *lua.LState) int {
			id := L.CheckString(1)
			if p.CloseTab != nil {
				if !p.CloseTab(p.tabKey(id)) {
					p.CloseTab(id)
				}
			}
			return 0
		}))

		L.SetField(mod, "click", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("input"); err != nil {
				L.ArgError(1, "input permission not granted")
				return 0
			}
			x := L.CheckInt(1)
			y := L.CheckInt(2)
			if p.SimulateClick != nil {
				p.SimulateClick(x, y)
			}
			return 0
		}))

		L.SetField(mod, "drag", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("input"); err != nil {
				L.ArgError(1, "input permission not granted")
				return 0
			}
			x1 := L.CheckInt(1)
			y1 := L.CheckInt(2)
			x2 := L.CheckInt(3)
			y2 := L.CheckInt(4)
			if p.SimulateDrag != nil {
				p.SimulateDrag(x1, y1, x2, y2)
			}
			return 0
		}))

		L.SetField(mod, "key", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("input"); err != nil {
				L.ArgError(1, "input permission not granted")
				return 0
			}
			combo := L.CheckString(1)
			if p.SimulateKeys != nil {
				if err := p.SimulateKeys(combo); err != nil {
					L.ArgError(1, err.Error())
				}
			}
			return 0
		}))

		L.SetField(mod, "type", L.NewFunction(func(L *lua.LState) int {
			if err := p.Granted.Check("input"); err != nil {
				L.ArgError(1, "input permission not granted")
				return 0
			}
			text := L.CheckString(1)
			if p.SimulateText != nil {
				if err := p.SimulateText(text); err != nil {
					L.ArgError(1, err.Error())
				}
			}
			return 0
		}))

		L.SetField(mod, "screenshot", L.NewFunction(func(L *lua.LState) int {
			text := ""
			if p.ScreenText != nil {
				text = p.ScreenText()
			}
			return pushScreenCapture(L, p, text, nil)
		}))

		L.SetField(mod, "debug", L.NewFunction(func(L *lua.LState) int {
			for _, perm := range []string{"screen.read", "editor.read", "terminal.read"} {
				if err := p.Granted.Check(perm); err != nil {
					L.ArgError(1, perm+" permission not granted")
					return 0
				}
			}
			var text string
			var err error
			if p.DebugState != nil {
				text, err = p.DebugState()
			}
			return pushScreenCapture(L, p, text, err)
		}))

		L.SetField(mod, "quit", L.NewFunction(func(L *lua.LState) int {
			if p.QuitApp != nil {
				p.QuitApp()
			}
			return 0
		}))

		L.SetField(mod, "open_file", L.NewFunction(func(L *lua.LState) int {
			path := L.CheckString(1)
			line := L.OptInt(2, 0)
			readonly := false
			if L.Get(3) == lua.LTrue {
				readonly = true
			}
			if p.OpenFile != nil {
				p.OpenFile(path, line, readonly)
			}
			return 0
		}))

		L.SetField(mod, "open_diff", L.NewFunction(func(L *lua.LState) int {
			title := L.CheckString(1)
			oldTbl := L.CheckTable(2)
			newTbl := L.CheckTable(3)
			filePath := L.OptString(4, "")
			extended := true
			if L.GetTop() >= 5 {
				extended = L.ToBool(5)
			}
			diffText := ""
			if L.GetTop() >= 6 {
				diffText = L.OptString(6, "")
			}
			oldLines := luaTableToStrings(L, oldTbl)
			newLines := luaTableToStrings(L, newTbl)
			if p.OpenDiff != nil {
				p.OpenDiff(title, oldLines, newLines, filePath, extended, diffText)
			}
			return 0
		}))

		L.SetField(mod, "open_readonly", L.NewFunction(func(L *lua.LState) int {
			title := L.CheckString(1)
			linesTbl := L.CheckTable(2)
			filePath := L.OptString(3, "")
			lines := luaTableToStrings(L, linesTbl)
			if p.OpenReadOnly != nil {
				p.OpenReadOnly(title, filePath, lines)
			}
			return 0
		}))

		L.SetField(mod, "plugin_dir", L.NewFunction(func(L *lua.LState) int {
			L.Push(lua.LString(p.Dir))
			return 1
		}))

		L.SetField(mod, "graphics", L.NewFunction(func(L *lua.LState) int {
			g := p.graphics()
			tbl := L.NewTable()
			L.SetField(tbl, "protocol", lua.LString(g.Protocol.String()))
			L.SetField(tbl, "cell_w", lua.LNumber(g.CellW))
			L.SetField(tbl, "cell_h", lua.LNumber(g.CellH))
			L.Push(tbl)
			return 1
		}))

		L.SetField(mod, "platform", L.NewFunction(func(L *lua.LState) int {
			L.Push(lua.LString(runtime.GOOS))
			return 1
		}))

		L.SetField(mod, "arch", L.NewFunction(func(L *lua.LState) int {
			L.Push(lua.LString(runtime.GOARCH))
			return 1
		}))

		L.SetField(mod, "version", L.NewFunction(func(L *lua.LState) int {
			L.Push(lua.LString(p.AppVersion))
			return 1
		}))

		L.SetField(mod, "executable_path", L.NewFunction(func(L *lua.LState) int {
			exe, err := os.Executable()
			if err != nil {
				L.Push(lua.LNil)
				L.Push(lua.LString(err.Error()))
				return 2
			}
			L.Push(lua.LString(exe))
			return 1
		}))

		L.SetField(mod, "set_timeout", L.NewFunction(func(L *lua.LState) int {
			ms := L.CheckInt(1)
			fn := L.CheckFunction(2)
			id := p.SetTimeout(ms, func() { _ = p.CallLuaFunc(fn) })
			L.Push(lua.LNumber(id))
			return 1
		}))

		L.SetField(mod, "set_interval", L.NewFunction(func(L *lua.LState) int {
			ms := L.CheckInt(1)
			fn := L.CheckFunction(2)
			id := p.SetInterval(ms, func() { _ = p.CallLuaFunc(fn) })
			L.Push(lua.LNumber(id))
			return 1
		}))

		L.SetField(mod, "debounce", L.NewFunction(func(L *lua.LState) int {
			ms := L.CheckInt(1)
			fn := L.CheckFunction(2)
			// A cleared timer may already be queued on the main loop, so each
			// call bumps gen and stale callbacks drop themselves.
			id, gen := 0, 0
			cancel := func() {
				gen++
				p.ClearTimer(id)
			}
			L.Push(L.NewFunction(func(L *lua.LState) int {
				cancel()
				args := make([]lua.LValue, L.GetTop())
				for i := range args {
					args[i] = L.Get(i + 1)
				}
				mine := gen
				id = p.SetTimeout(ms, func() {
					if mine != gen {
						return
					}
					_ = p.CallLuaFunc(fn, args...)
				})
				return 0
			}))
			L.Push(L.NewFunction(func(L *lua.LState) int {
				cancel()
				return 0
			}))
			return 2
		}))

		clearTimer := L.NewFunction(func(L *lua.LState) int {
			p.ClearTimer(L.CheckInt(1))
			return 0
		})
		L.SetField(mod, "clear_timeout", clearTimer)
		L.SetField(mod, "clear_interval", clearTimer)

		L.SetField(mod, "on_install", L.NewFunction(func(L *lua.LState) int {
			fn := L.CheckFunction(1)
			p.InstallFunc = fn
			return 0
		}))

		L.SetField(mod, "on_uninstall", L.NewFunction(func(L *lua.LState) int {
			fn := L.CheckFunction(1)
			p.UninstallFunc = fn
			return 0
		}))

		L.SetField(mod, "markdown", L.NewFunction(func(L *lua.LState) int {
			if p.RenderMarkdown == nil {
				L.Push(L.NewTable())
				return 1
			}
			text := L.CheckString(1)
			rendered := p.RenderMarkdown(text)
			result := L.NewTable()
			for i, line := range rendered {
				lineTable := L.NewTable()
				for j, span := range line.Spans {
					spanTable := L.NewTable()
					L.SetField(spanTable, "text", lua.LString(span.Text))
					L.SetField(spanTable, "style", lua.LString(NameByStyle(span.Style)))
					lineTable.RawSetInt(j+1, spanTable)
				}
				result.RawSetInt(i+1, lineTable)
			}
			L.Push(result)
			return 1
		}))

		L.Push(mod)
		return 1
	}

	L.PreloadModule("ttt", loader)

	allowedModules := map[string]bool{
		"ttt":             true,
		"ttt.editor":      true,
		"ttt.diagnostics": true,
		"ttt.decorations": true,
		"ttt.bookmarks":   true,
		"ttt.fs":          true,
		"ttt.system":      true,
		"ttt.terminal":    true,
		"ttt.net":         true,
		"ttt.rpc":         true,
		"ttt.automation":  true,
		"ttt.events":      true,
		"ttt.json":        true,
		"ttt.regex":       true,
		"ttt.text":        true,
		"ttt.settings":    true,
		"ttt.storage":     true,
	}

	origRequire := L.GetGlobal("require")
	L.SetGlobal("require", L.NewFunction(func(L *lua.LState) int {
		name := L.CheckString(1)
		if !allowedModules[name] {
			L.ArgError(1, fmt.Sprintf("module %q is not available", name))
			return 0
		}
		L.Push(origRequire)
		L.Push(lua.LString(name))
		L.Call(1, 1)
		return 1
	}))
}

func luaTableToStrings(_ *lua.LState, tbl *lua.LTable) []string {
	var result []string
	tbl.ForEach(func(k, v lua.LValue) {
		if _, ok := k.(lua.LNumber); ok {
			result = append(result, v.String())
		}
	})
	return result
}

// pushScreenCapture returns the capture to Lua, or writes it to the path in
// argument 1 through the plugin filesystem so the write stays inside fs.write.
func pushScreenCapture(L *lua.LState, p *Plugin, text string, err error) int {
	if permErr := p.Granted.Check("screen.read"); permErr != nil {
		L.ArgError(1, "screen.read permission not granted")
		return 0
	}
	if err != nil {
		L.RaiseError("%s", err.Error())
		return 0
	}
	if L.Get(1) == lua.LNil {
		L.Push(lua.LString(text))
		return 1
	}
	path := L.CheckString(1)
	if p.Filesystem == nil {
		L.ArgError(1, "filesystem API not available")
		return 0
	}
	if err := p.Filesystem.WriteFile(path, text); err != nil {
		L.ArgError(1, err.Error())
	}
	return 0
}
