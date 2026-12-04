package app

import (
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/term"
)

func TestPluginToastReplacementExpiryAndTeardown(t *testing.T) {
	a := prepareListenTestApp(t)
	defer a.CloseTasks()
	posted := make(chan func(), 1)
	a.tasks.post = func(fn func()) error { posted <- fn; return nil }
	p := &plugin.Plugin{Name: "toast-test", Enabled: true}
	if err := p.InitFromSource(`
local ttt = require("ttt")
function show()
  return ttt.open_toast({title = "Build", duration_ms = 3600000,
    render = function(panel) panel:label("Build completed successfully") end})
end
`); err != nil {
		t.Fatal(err)
	}
	defer p.Destroy()
	a.wirePluginToasts(p)
	show := func() {
		t.Helper()
		if err := p.State.DoString(`assert(show())`); err != nil {
			t.Fatal(err)
		}
	}
	delivery := func() func() {
		t.Helper()
		a.pluginToast.task.Flush()
		select {
		case fn := <-posted:
			return fn
		case <-time.After(time.Second):
			t.Fatal("expiry did not post a UI wakeup")
			return nil
		}
	}
	previous := a.Root.Focused
	registered := len(a.tasks.tasks)
	show()
	grid := make([][]term.Cell, 24)
	for y := range grid {
		grid[y] = make([]term.Cell, 80)
	}
	a.Root.Render(grid)
	var screen strings.Builder
	for _, row := range grid {
		for _, cell := range row {
			screen.WriteRune(cell.Ch)
		}
	}
	if !strings.Contains(screen.String(), "Build completed successfully") || a.Root.Focused != previous || a.Root.HasOverlay() {
		t.Fatal("toast did not render without changing focus and overlays")
	}
	stale := delivery()
	show()
	current := a.Root.Toast
	stale()
	if a.Root.Toast != current || len(a.tasks.tasks) != registered+1 {
		t.Fatal("replaced toast expiry dismissed the replacement or leaked a task")
	}
	other := &plugin.Plugin{Name: "other"}
	a.wirePluginToasts(other)
	other.CloseToast()
	if a.Root.Toast != current {
		t.Fatal("another plugin closed the toast")
	}
	delivery()()
	if a.Root.Toast != nil || a.pluginToast != nil || len(a.tasks.tasks) != registered {
		t.Fatal("expiry did not clear the toast and release its task")
	}
	show()
	stale = delivery()
	a.RemovePluginPanels(p.Name)
	stale()
	if a.Root.Toast != nil || a.pluginToast != nil {
		t.Fatal("teardown left a toast or accepted its queued expiry")
	}
	show()
	a.CloseTasks()
	if a.Root.Toast != nil || a.pluginToast != nil {
		t.Fatal("shutdown left the toast open")
	}
	if err := p.State.DoString(`assert(not show())`); err != nil {
		t.Fatal(err)
	}
}
