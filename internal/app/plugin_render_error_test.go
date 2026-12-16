package app

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestPluginRenderErrorsDoNotScheduleFrames(t *testing.T) {
	for _, area := range []string{"sidebar", "toast"} {
		t.Run(area, func(t *testing.T) {
			a := prepareListenTestApp(t)
			defer a.CloseTasks()
			a.tasks.post = func(func()) error { return nil }
			screen := term.NewSimScreen()
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			a.Screen = term.NewTcellScreenFrom(screen)
			p := &plugin.Plugin{Name: "broken", Granted: plugin.PermissionSet{PanelSidebar: true}}
			if err := p.InitFromSource(`
local ttt = require("ttt")
renders = 0
local function render(panel)
 renders = renders + 1
 error("broken render")
end
ttt.register({sidebar = {title = "Broken", render = render}})
function show()
 ttt.open_toast({title = "Broken", duration_ms = 3600000, render = render})
end
`); err != nil {
				t.Fatal(err)
			}
			defer p.Destroy()
			a.wirePluginLog(p)
			a.wirePluginToasts(p)
			p.RequestRedraw = func() { _ = a.Screen.PostEvent(tcell.NewEventInterrupt(nil)) }
			registered := len(a.tasks.tasks)
			if err := p.State.DoString("show()"); err != nil {
				t.Fatal(err)
			}
			panel := plugin.NewPluginPanelWidget(p, p.RenderFunc, nil)
			grid := make([][]term.Cell, 24)
			for y := range grid {
				grid[y] = make([]term.Cell, 80)
			}
			surface := ui.NewRenderSurface(grid, ui.Rect{W: 80, H: 24})
			draw := func() {
				if area == "toast" {
					a.Root.Render(grid)
				} else {
					panel.Render(surface)
				}
			}
			draw()
			if len(screen.EventQ()) != 0 {
				t.Fatalf("render error scheduled %d frames", len(screen.EventQ()))
			}
			if p.LastError == nil || !strings.Contains(p.LastError.Error(), "broken render") {
				t.Fatal("render error was not recorded")
			}
			for i := 0; i < 20; i++ {
				draw()
			}
			if len(a.Output.Lines) != 11 {
				t.Fatalf("output lines = %d, want 10 errors and one disable notice", len(a.Output.Lines))
			}
			if p.Enabled {
				t.Fatal("repeated render errors did not disable plugin")
			}
			if got := p.State.GetGlobal("renders").String(); got != "10" {
				t.Fatalf("render calls = %s, want 10", got)
			}
			if a.Root.Toast != nil || a.toast != nil || len(a.tasks.tasks) != registered {
				t.Fatal("auto-disable left toast or expiry task alive")
			}
			if len(screen.EventQ()) != 1 {
				t.Fatalf("scheduled frames = %d, want one to clear the disabled toast", len(screen.EventQ()))
			}
		})
	}
}
