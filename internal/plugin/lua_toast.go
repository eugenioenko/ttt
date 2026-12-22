package plugin

import (
	"math"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/widgets"
	lua "github.com/yuin/gopher-lua"
)

func setupToastFunctions(L *lua.LState, mod *lua.LTable, p *Plugin) {
	L.SetField(mod, "open_toast", L.NewFunction(func(L *lua.LState) int {
		cfg := L.CheckTable(1)
		render, ok := L.GetField(cfg, "render").(*lua.LFunction)
		if !ok {
			L.ArgError(1, "render function required")
			return 0
		}
		width := toastNumber(L, cfg, "width", 38, 8, 10000)
		height := toastNumber(L, cfg, "height", 2, 1, 10000)
		duration := toastNumber(L, cfg, "duration_ms", 4000, 1, 3600000)
		toast := widgets.NewToastWidget(width, height)
		if title := L.GetField(cfg, "title"); title != lua.LNil {
			toast.Title = title.String()
		}
		toast.Content = NewPluginPanelWidget(p, render, nil)
		shown := p.OpenToast != nil && p.OpenToast(toast, time.Duration(duration)*time.Millisecond)
		L.Push(lua.LBool(shown))
		return 1
	}))
	L.SetField(mod, "close_toast", L.NewFunction(func(_ *lua.LState) int {
		if p.CloseToast != nil {
			p.CloseToast()
		}
		return 0
	}))
}

func toastNumber(L *lua.LState, cfg *lua.LTable, field string, fallback, low, high int) int {
	v := L.GetField(cfg, field)
	if v == lua.LNil {
		return fallback
	}
	n, ok := v.(lua.LNumber)
	if !ok || math.IsNaN(float64(n)) || n < lua.LNumber(low) || n > lua.LNumber(high) || math.Trunc(float64(n)) != float64(n) {
		L.ArgError(1, field+" must be an integer within the supported range")
		return fallback
	}
	return int(n)
}
