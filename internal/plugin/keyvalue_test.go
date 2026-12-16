package plugin

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func TestKeyValueMutedKeysDrawsValuesInItemStyle(t *testing.T) {
	p := &Plugin{Enabled: true, Name: "test", Granted: PermissionSet{PanelSidebar: true}}
	p.State = NewSandbox()
	defer p.State.Close()
	setupTTTModule(p.State, p)
	err := p.State.DoString(`
		local ttt = require("ttt")
		ttt.register({
			sidebar = {
				title = "Test",
				render = function(panel)
					panel:keyvalue({ muted_keys = true, { key = "Name", value = "acme" } })
				end,
			},
		})
	`)
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
	pw := NewPluginPanelWidget(p, p.RenderFunc, p.EventFunc)
	surface := newMockSurface(30, 2)
	pw.Render(surface)

	styles := map[rune]term.Style{}
	for _, text := range surface.texts {
		styles[[]rune(text.text)[0]] = text.style
	}
	if styles['N'] != term.StyleMuted {
		t.Errorf("key style = %v, want muted", styles['N'])
	}
	if got, ok := styles['a']; !ok || got != term.StylePaletteItem {
		t.Errorf("value style = %v (drawn %v), want the item style", got, ok)
	}
}

func TestReconcileUpdatesKeyValueMutedKeys(t *testing.T) {
	ws := NewWidgetState()
	p := &Plugin{Name: "test"}
	desc := WidgetDesc{Kind: WidgetKeyValue, KeyValueEntries: []widgets.KeyValueEntry{{Key: "Name", Value: "acme"}}}

	first := ws.Reconcile([]WidgetDesc{desc}, p).Children[0].(*widgets.KeyValueListWidget)
	desc.KeyValueMuted = true
	again := ws.Reconcile([]WidgetDesc{desc}, p).Children[0].(*widgets.KeyValueListWidget)
	if again != first || !again.InvertStyles {
		t.Fatalf("reused %v, InvertStyles %v: muted_keys should update the existing widget", again == first, again.InvertStyles)
	}
}
