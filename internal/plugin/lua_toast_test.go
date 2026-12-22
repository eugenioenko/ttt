package plugin

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func TestToastLuaDefaultsAndValidation(t *testing.T) {
	p, cleanup := newTestPluginBase(PermissionSet{})
	defer cleanup()
	if err := p.State.DoString(`assert(not require("ttt").open_toast({render = function() end}))`); err != nil {
		t.Fatal(err)
	}
	var got *widgets.ToastWidget
	var duration time.Duration
	p.OpenToast = func(toast *widgets.ToastWidget, d time.Duration) bool { got, duration = toast, d; return true }
	if err := p.State.DoString(`assert(require("ttt").open_toast({title = "Build", render = function() end}))`); err != nil {
		t.Fatal(err)
	}
	if got.Title != "Build" || got.Width() != 38 || got.ContentHeight != 2 || duration != 4*time.Second {
		t.Fatalf("unexpected defaults: %+v, %s", got, duration)
	}
	for _, config := range []string{`{}`, `{render = true}`, `{render = function() end, width = 7}`, `{render = function() end, height = 0}`, `{render = function() end, duration_ms = 0}`, `{render = function() end, duration_ms = 1/0}`, `{render = function() end, width = 0/0}`, `{render = function() end, height = 1.5}`, `{render = function() end, duration_ms = "4000"}`} {
		if err := p.State.DoString(`require("ttt").open_toast(` + config + `)`); err == nil {
			t.Errorf("accepted invalid configuration: %s", config)
		}
	}
	closed := false
	p.CloseToast = func() { closed = true }
	if err := p.State.DoString(`require("ttt").close_toast()`); err != nil || !closed {
		t.Fatalf("close_toast: %v, closed=%t", err, closed)
	}
}
