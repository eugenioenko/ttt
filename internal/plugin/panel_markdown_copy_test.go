package plugin

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
	lua "github.com/yuin/gopher-lua"
)

func newMarkdownPanel(t *testing.T, texts ...string) *PluginPanelWidget {
	t.Helper()
	p := &Plugin{Enabled: true, Name: "mdcopy", Granted: PermissionSet{PanelSidebar: true}}
	p.State = NewSandbox()
	t.Cleanup(p.State.Close)
	setupTTTModule(p.State, p)

	var b strings.Builder
	b.WriteString(`require("ttt").register({ sidebar = { title = "Md", render = function(panel)`)
	for _, txt := range texts {
		b.WriteString(` panel:markdown({ text = "` + txt + `" })`)
	}
	b.WriteString(` end } })`)
	if err := p.State.DoString(b.String()); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	pw := NewPluginPanelWidget(p, p.RenderFunc, p.EventFunc)
	pw.SetRect(widgets.Rect{X: 0, Y: 0, W: 80, H: 24})
	pw.Render(newMockSurface(80, 24))
	return pw
}

func markdownWidgets(w widgets.Widget) []*widgets.MarkdownWidget {
	var out []*widgets.MarkdownWidget
	var walk func(widgets.Widget)
	walk = func(w widgets.Widget) {
		if w == nil {
			return
		}
		if md, ok := w.(*widgets.MarkdownWidget); ok {
			out = append(out, md)
		}
		if c, ok := w.(widgets.ContainerWidget); ok {
			for _, ch := range c.WidgetChildren() {
				walk(ch)
			}
		}
	}
	walk(w)
	return out
}

// A MarkdownWidget inside a plugin panel keeps its own drag selection (the
// panel cell selection is blocked for markdown via widgets.OwnsDragAt). The
// command-palette / exec_command("editor.copy") path calls
// PluginPanelWidget.CopyTextSelection directly, so it must delegate to that
// child selection instead of falling through to a no-op editor copy.
func TestPanelCopyDelegatesToMarkdownWidgetSelection(t *testing.T) {
	clipboard.DisableSystem()
	pw := newMarkdownPanel(t, "alpha beta gamma")

	mds := markdownWidgets(pw.state.root)
	if len(mds) != 1 {
		t.Fatalf("markdown widgets = %d, want 1", len(mds))
	}
	mds[0].SelectAllText()

	clipboard.Set("stale-clipboard")
	if !pw.CopyTextSelection() {
		t.Fatal("CopyTextSelection returned false; expected the markdown selection to be copied")
	}
	if got, want := strings.TrimSpace(clipboard.Get()), "alpha beta gamma"; got != want {
		t.Fatalf("clipboard = %q, want %q", got, want)
	}
}

// With several markdown widgets that each retain a selection, copy must target
// the one the user most recently pressed/dragged, not the first in tree order.
func TestPanelCopyPrefersLastPressedMarkdown(t *testing.T) {
	clipboard.DisableSystem()
	pw := newMarkdownPanel(t, "FIRSTMARKDOWN alpha", "SECONDMARKDOWN beta")

	mds := markdownWidgets(pw.state.root)
	if len(mds) != 2 {
		t.Fatalf("markdown widgets = %d, want 2", len(mds))
	}

	// Press the second markdown: HandleEvent records it as the copy owner.
	// The markdown widget is one text line tall, so use its top row.
	r := mds[1].GetRect()
	pw.HandleEvent(tcell.NewEventMouse(r.X+2, r.Y, tcell.Button1, tcell.ModNone))

	// Both widgets end up with an active selection (stale first, current second).
	mds[0].SelectAllText()
	mds[1].SelectAllText()

	clipboard.Set("stale")
	if !pw.CopyTextSelection() {
		t.Fatal("CopyTextSelection returned false")
	}
	got := clipboard.Get()
	if !strings.Contains(got, "SECONDMARKDOWN") {
		t.Fatalf("clipboard = %q, want the last-pressed second markdown", got)
	}
	if strings.Contains(got, "FIRSTMARKDOWN") {
		t.Fatalf("clipboard = %q, must not copy the stale first markdown", got)
	}
}

// A later press on a non-self-selecting area (a label, button, or blank space)
// must not forget the last markdown owner; otherwise the tree-order fallback
// could copy a stale first markdown.
func TestPanelCopyKeepsOwnerAfterNeutralPress(t *testing.T) {
	clipboard.DisableSystem()
	p := &Plugin{Enabled: true, Name: "clob", Granted: PermissionSet{PanelSidebar: true}}
	p.State = NewSandbox()
	t.Cleanup(p.State.Close)
	setupTTTModule(p.State, p)
	if err := p.State.DoString(`
		require("ttt").register({ sidebar = { title = "C", render = function(panel)
			panel:label({ text = "NEUTRALLABEL" })
			panel:markdown({ text = "FIRSTMARKDOWN alpha" })
			panel:markdown({ text = "SECONDMARKDOWN beta" })
		end } })
	`); err != nil {
		t.Fatal(err)
	}
	pw := NewPluginPanelWidget(p, p.RenderFunc, p.EventFunc)
	pw.SetRect(widgets.Rect{X: 0, Y: 0, W: 80, H: 24})
	pw.Render(newMockSurface(80, 24))

	mds := markdownWidgets(pw.state.root)
	if len(mds) != 2 {
		t.Fatalf("markdown widgets = %d, want 2", len(mds))
	}
	lab := findLabelWidget(pw.state.root)
	if lab == nil {
		t.Fatal("label widget not found")
	}

	// Press the second markdown to record it as owner, then re-activate both
	// selections (a plain click can collapse the markdown selection).
	pressRelease(pw, mds[1].GetRect().X+2, mds[1].GetRect().Y)
	mds[0].SelectAllText()
	mds[1].SelectAllText()

	// Neutral press on the label: it is not a selection copier and must not
	// clear the retained markdown owner.
	lr := lab.GetRect()
	pressRelease(pw, lr.X+2, lr.Y)

	clipboard.Set("stale")
	if !pw.CopyTextSelection() {
		t.Fatal("CopyTextSelection returned false")
	}
	got := clipboard.Get()
	if !strings.Contains(got, "SECONDMARKDOWN") || strings.Contains(got, "FIRSTMARKDOWN") {
		t.Fatalf("clipboard = %q, want the retained second markdown owner", got)
	}
}

func findLabelWidget(w widgets.Widget) *widgets.LabelWidget {
	if l, ok := w.(*widgets.LabelWidget); ok {
		return l
	}
	if c, ok := w.(widgets.ContainerWidget); ok {
		for _, ch := range c.WidgetChildren() {
			if l := findLabelWidget(ch); l != nil {
				return l
			}
		}
	}
	return nil
}

func pressRelease(pw *PluginPanelWidget, x, y int) {
	pw.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	pw.HandleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
}

// When the latest render produces no widget tree (the callback renders only
// immediate text or nothing), Render skips reconciliation and the previous
// markdown tree stays in pw.state.root. Its selection is no longer on screen,
// so child delegation must not copy that stale selection.
func TestPanelCopySkipsStaleTreeAfterEmptyRerender(t *testing.T) {
	clipboard.DisableSystem()
	p := &Plugin{Enabled: true, Name: "stale", Granted: PermissionSet{PanelSidebar: true}}
	p.State = NewSandbox()
	t.Cleanup(p.State.Close)
	setupTTTModule(p.State, p)
	if err := p.State.DoString(`
		show_md = true
		require("ttt").register({ sidebar = { title = "S", render = function(panel)
			if show_md then panel:markdown({ text = "STALEMARKDOWNTEXT" }) end
		end } })
	`); err != nil {
		t.Fatal(err)
	}
	pw := NewPluginPanelWidget(p, p.RenderFunc, p.EventFunc)
	pw.SetRect(widgets.Rect{X: 0, Y: 0, W: 80, H: 24})
	surface := newMockSurface(80, 24)
	pw.Render(surface)

	mds := markdownWidgets(pw.state.root)
	if len(mds) != 1 {
		t.Fatalf("markdown widgets = %d, want 1", len(mds))
	}
	mds[0].SelectAllText()

	// Re-render with a callback that emits no widgets; reconciliation is
	// skipped, so the old markdown tree (with its active selection) remains.
	p.State.SetGlobal("show_md", lua.LFalse)
	pw.Render(surface)
	if pw.treeCurrent {
		t.Fatal("treeCurrent should be false after a widget-less render")
	}

	clipboard.Set("keep")
	if pw.CopyTextSelection() {
		t.Fatal("CopyTextSelection copied a selection from the stale, no-longer-rendered tree")
	}
	if got := clipboard.Get(); got != "keep" {
		t.Fatalf("clipboard = %q, want it unchanged", got)
	}
}

// A render error likewise invalidates the widget tree for copy delegation.
func TestPanelCopySkipsStaleTreeAfterRenderError(t *testing.T) {
	clipboard.DisableSystem()
	p := &Plugin{Enabled: true, Name: "staleerr", Granted: PermissionSet{PanelSidebar: true}}
	p.State = NewSandbox()
	t.Cleanup(p.State.Close)
	setupTTTModule(p.State, p)
	if err := p.State.DoString(`
		broken = false
		require("ttt").register({ sidebar = { title = "S", render = function(panel)
			if broken then error("boom") end
			panel:markdown({ text = "STALEERRORTEXT" })
		end } })
	`); err != nil {
		t.Fatal(err)
	}
	pw := NewPluginPanelWidget(p, p.RenderFunc, p.EventFunc)
	pw.SetRect(widgets.Rect{X: 0, Y: 0, W: 80, H: 24})
	surface := newMockSurface(80, 24)
	pw.Render(surface)
	mds := markdownWidgets(pw.state.root)
	mds[0].SelectAllText()

	p.State.SetGlobal("broken", lua.LTrue)
	pw.Render(surface)
	if pw.treeCurrent {
		t.Fatal("treeCurrent should be false after a render error")
	}
	clipboard.Set("keep")
	if pw.CopyTextSelection() {
		t.Fatal("CopyTextSelection copied stale markdown after a render error")
	}
	if got := clipboard.Get(); got != "keep" {
		t.Fatalf("clipboard = %q, want it unchanged", got)
	}
}

// An active panel cell selection takes precedence over any child selection:
// the panel branch copies and clears pw.sel, while child delegation leaves it.
func TestPanelCellSelectionWinsOverChildDelegation(t *testing.T) {
	clipboard.DisableSystem()
	pw := newMarkdownPanel(t, "MARKDOWNTOKEN alpha beta")
	mds := markdownWidgets(pw.state.root)
	mds[0].SelectAllText()

	pw.sel.SelectAll()
	if !pw.sel.Active() {
		t.Fatal("panel SelectAll did not activate the panel selection")
	}
	clipboard.Set("stale")
	if !pw.CopyTextSelection() {
		t.Fatal("panel selection should copy")
	}
	if pw.sel.Active() {
		t.Fatal("the panel selection should be cleared after copying; child delegation ran instead")
	}
	if clipboard.Get() == "stale" {
		t.Fatal("clipboard was not updated by the panel selection")
	}
}
