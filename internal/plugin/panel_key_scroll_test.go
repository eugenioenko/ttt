package plugin

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
	lua "github.com/yuin/gopher-lua"
)

func TestPanelKeyScrollOption(t *testing.T) {
	p := &Plugin{
		Enabled: true,
		Name:    "keyscroll",
		Granted: PermissionSet{PanelBottom: true},
	}
	p.State = NewSandbox()
	t.Cleanup(p.State.Close)
	setupTTTModule(p.State, p)

	err := p.State.DoString(`
		key_scroll = nil
		require("ttt").register({
			bottom = {
				title = "Test",
				render = function(panel)
					if key_scroll ~= nil then
						panel:markdown({ text = "hello", key_scroll = key_scroll })
						panel:scrollview({ key_scroll = key_scroll, render = function(s) s:label("line") end })
					else
						panel:markdown({ text = "hello" })
						panel:scrollview({ render = function(s) s:label("line") end })
					end
				end,
			},
		})
	`)
	if err != nil {
		t.Fatal(err)
	}

	pw := NewPluginPanelWidget(p, p.BottomRenderFunc, nil)

	assertKeyScroll := func(stage string, want bool) {
		t.Helper()
		pw.Render(newMockSurface(80, 20))
		md, ok := pw.state.items[0].(*widgets.ScrollViewWidget)
		if !ok {
			t.Fatalf("%s: expected markdown as ScrollViewWidget, got %T", stage, pw.state.items[0])
		}
		if md.KeyScroll != want {
			t.Fatalf("%s: markdown KeyScroll = %v, want %v", stage, md.KeyScroll, want)
		}
		sv, ok := pw.state.items[1].(*widgets.ScrollViewWidget)
		if !ok {
			t.Fatalf("%s: expected scrollview as ScrollViewWidget, got %T", stage, pw.state.items[1])
		}
		if sv.KeyScroll != want {
			t.Fatalf("%s: scrollview KeyScroll = %v, want %v", stage, sv.KeyScroll, want)
		}
	}

	assertKeyScroll("default", false)

	if err := p.State.DoString(`key_scroll = true`); err != nil {
		t.Fatal(err)
	}
	assertKeyScroll("enabled", true)

	if err := p.State.DoString(`key_scroll = false`); err != nil {
		t.Fatal(err)
	}
	assertKeyScroll("removed on update", false)
}

func TestPanelMarkdownKeyScrollScrolls(t *testing.T) {
	p := &Plugin{
		Enabled: true,
		Name:    "keyscrollmd",
		Granted: PermissionSet{PanelBottom: true},
	}
	p.State = NewSandbox()
	t.Cleanup(p.State.Close)
	setupTTTModule(p.State, p)

	err := p.State.DoString(`
		require("ttt").register({
			bottom = {
				title = "Test",
				render = function(panel)
					local lines = {}
					for i = 0, 49 do
						lines[#lines + 1] = string.format("Line%02d", i)
					end
					panel:markdown({ text = table.concat(lines, "\n\n"), key_scroll = true })
				end,
			},
		})
	`)
	if err != nil {
		t.Fatal(err)
	}

	pw := NewPluginPanelWidget(p, p.BottomRenderFunc, nil)
	pw.Render(newMockSurface(40, 10))
	pw.SetFocused(true)

	if got := pw.HandleEvent(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModNone)); got != widgets.EventConsumed {
		t.Fatalf("PageDown result = %v, want consumed", got)
	}

	surface := newMockSurface(40, 10)
	pw.Render(surface)
	top := surface.row(0)
	if !strings.Contains(top, "Line") || strings.Contains(top, "Line00") {
		t.Fatalf("top row after PageDown = %q, want a later line", top)
	}
}

func TestPanelScrollAncestorKeyScrollIgnoresUnfocusedSiblingTable(t *testing.T) {
	p := &Plugin{
		Enabled: true,
		Name:    "keyscrollsibling",
		Granted: PermissionSet{PanelBottom: true},
	}
	p.State = NewSandbox()
	t.Cleanup(p.State.Close)
	setupTTTModule(p.State, p)

	err := p.State.DoString(`
		selIndex = 0
		require("ttt").register({
			bottom = {
				title = "Test",
				render = function(panel)
					panel:scrollview({ key_scroll = true, render = function(s)
						s:input({ placeholder = "filter", autofocus = true })
						s:table({
							columns = { { label = "Name" } },
							rows = { { "a" }, { "b" }, { "c" } },
							on_select = function(i) selIndex = i end,
						})
					end })
				end,
			},
		})
	`)
	if err != nil {
		t.Fatal(err)
	}

	pw := NewPluginPanelWidget(p, p.BottomRenderFunc, nil)
	pw.Render(newMockSurface(40, 10))
	pw.SetFocused(true)
	pw.FocusAutofocusInput()

	if got := pw.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone)); got != widgets.EventConsumed {
		t.Fatalf("Down result = %v, want consumed by ancestor scroll view", got)
	}
	if got := p.State.GetGlobal("selIndex"); got != lua.LNumber(0) {
		t.Fatalf("unfocused sibling table moved via ancestor fallback: selIndex = %v, want 0", got)
	}
}

func TestPanelMarkdownWithDetailsKeyScrollScrolls(t *testing.T) {
	p := &Plugin{
		Enabled: true,
		Name:    "keyscrolldetails",
		Granted: PermissionSet{PanelBottom: true},
	}
	p.State = NewSandbox()
	t.Cleanup(p.State.Close)
	setupTTTModule(p.State, p)

	err := p.State.DoString(`
		require("ttt").register({
			bottom = {
				title = "Test",
				render = function(panel)
					local lines = { "<details><summary>Summary</summary>hidden</details>" }
					for i = 0, 49 do
						lines[#lines + 1] = string.format("Line%02d", i)
					end
					panel:markdown({ text = table.concat(lines, "\n\n"), key_scroll = true })
				end,
			},
		})
	`)
	if err != nil {
		t.Fatal(err)
	}

	pw := NewPluginPanelWidget(p, p.BottomRenderFunc, nil)
	pw.Render(newMockSurface(40, 10))
	pw.SetFocused(true)

	if got := pw.HandleEvent(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModNone)); got != widgets.EventConsumed {
		t.Fatalf("PageDown result = %v, want consumed", got)
	}

	surface := newMockSurface(40, 10)
	pw.Render(surface)
	top := surface.row(0)
	if !strings.Contains(top, "Line") || strings.Contains(top, "Line00") {
		t.Fatalf("top row after PageDown = %q, want a later line", top)
	}
}
