package plugin

import (
	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
	lua "github.com/yuin/gopher-lua"
)

type PluginPanelWidget struct {
	widgets.BaseWidget
	plugin     *Plugin
	renderFunc *lua.LFunction
	eventFunc  *lua.LFunction
	state      *WidgetState
	focused    bool
	height     int
	// autofocus asks the next render to focus the autofocus input, when
	// FocusAutofocusInput ran before the input existed.
	autofocus bool
	// OnClose runs once, when the editor tab holding the panel closes.
	OnClose func()
	sel     widgets.TextSelection
	fileKey string
	// childSelectionOwner is the self-selecting child (e.g. a markdown widget)
	// under the most recent press. Copy prefers it so a stale selection in
	// another child cannot be copied in panels with several markdown widgets.
	childSelectionOwner widgets.Widget
	// treeCurrent reports whether the latest Render reconciled pw.state.root
	// from the current render callback. A widget-less or failed render keeps
	// the previous tree in place, which must not be used for copy delegation.
	treeCurrent bool
}

func NewPluginPanelWidget(p *Plugin, renderFunc, eventFunc *lua.LFunction) *PluginPanelWidget {
	return &PluginPanelWidget{
		plugin:     p,
		renderFunc: renderFunc,
		eventFunc:  eventFunc,
		state:      NewWidgetState(),
	}
}

func (pw *PluginPanelWidget) Height() int { return pw.height }
func (pw *PluginPanelWidget) Width() int  { return 0 }

func (pw *PluginPanelWidget) Render(surface widgets.Surface) {
	w, h := surface.Size()
	if w <= 0 || h <= 0 {
		return
	}

	surface.Fill(term.Cell{Ch: ' ', Style: term.StyleDefault})
	// The render may fail or emit no widgets, in which case Reconcile is
	// skipped and state.root keeps the previous tree. Mark it stale so copy
	// delegation never reads a selection that is no longer rendered.
	pw.treeCurrent = false

	proxy := NewPanelProxy(surface, pw.plugin)
	if err := pw.plugin.CallRenderWith(pw.renderFunc, proxy); err != nil {
		msg := "Plugin error: " + err.Error()
		surface.DrawText(0, 0, msg, w, term.StyleDanger)
		pw.sel.Snapshot(surface)
		pw.sel.Highlight(surface, term.StylePluginSelection)
		return
	}

	if proxy.UsedWidgets() {
		root := pw.state.Reconcile(proxy.Descriptors(), pw.plugin)
		pw.treeCurrent = true
		if pw.autofocus {
			pw.autofocus = false
			if pw.focused {
				pw.focusInput()
			}
		}
		r := pw.GetRect()
		root.SetRect(widgets.Rect{X: r.X, Y: r.Y, W: w, H: h})
		root.Render(surface)
		usePluginSelection(surface)
	}

	pw.sel.Snapshot(surface)
	pw.sel.Highlight(surface, term.StylePluginSelection)
}

// The shared widgets draw selections in the editor's style; a plugin panel
// redraws them in the plugin selection style from the plugins settings.
func usePluginSelection(surface widgets.Surface) {
	reader, ok := surface.(widgets.CellReader)
	if !ok {
		return
	}
	w, h := surface.Size()
	for y := range h {
		for x := range w {
			c, ok := reader.CellAt(x, y)
			if !ok {
				continue
			}
			if c.Style == term.StyleSelection || c.BgStyle == term.StyleSelection {
				if c.Style == term.StyleSelection {
					c.Style = term.StylePluginSelection
				}
				if c.BgStyle == term.StyleSelection {
					c.BgStyle = term.StylePluginSelection
				}
				surface.SetCell(x, y, c)
			}
		}
	}
}

func (pw *PluginPanelWidget) HandleEvent(ev tcell.Event) widgets.EventResult {
	switch e := ev.(type) {
	case *tcell.EventMouse:
		mx, my := e.Position()
		if e.Buttons()&tcell.Button1 != 0 && !pw.sel.Pressed() {
			pw.clearTableCells()
			// Only move the owner onto a self-selecting child. A press on a
			// label, button, or blank area must not forget the previous one, or
			// the tree-order fallback could copy a stale selection.
			if owner := pw.textSelectionCopierAt(mx, my); owner != nil {
				pw.childSelectionOwner = owner
			}
		}
		owns := pw.state != nil && pw.state.root != nil && widgets.OwnsDragAt(pw.state.root, mx, my)
		if result, ok := pw.sel.Track(e, pw.GetRect(), owns); ok {
			return result
		}
		result := pw.dispatch(ev)
		if result == widgets.EventCaptured {
			pw.sel.Block()
		}
		return result
	case *tcell.EventKey:
		if isCopyKey(e, pw.plugin) && pw.CopyTextSelection() {
			return widgets.EventConsumed
		}
		if e.Key() == tcell.KeyEscape {
			cleared := pw.sel.Clear()
			if pw.clearTableCells() || cleared {
				return widgets.EventConsumed
			}
		}
	}
	return pw.dispatch(ev)
}

// CopyTextSelection copies the selected text and reports whether there was any.
// A focused input with its own selection wins, so the copy goes to it; then a
// table cell, whose full value is copied rather than its truncated text; then
// the panel cell selection; and finally a child that keeps its own selection
// (the markdown widget, whose drag OwnsDragAt leaves to the widget).
func (pw *PluginPanelWidget) CopyTextSelection() bool {
	if inp := pw.FocusedInput(); inp != nil && inp.HasSelection() {
		return false
	}
	if text, ok := pw.tableCellText(); ok {
		clipboard.Set(text)
		return true
	}
	if pw.sel.Active() {
		clipboard.Set(pw.sel.Text())
		pw.sel.Clear()
		return true
	}
	return pw.copyChildTextSelection()
}

// textSelectionCopier is implemented by widgets that own and copy a text
// selection of their own, e.g. *widgets.MarkdownWidget.
type textSelectionCopier interface {
	CopyTextSelection() bool
}

// copyChildTextSelection delegates to a child that owns a text selection and
// copies it. The most recently pressed child wins, then the focused one, then
// the first child with an active selection. It returns false when no child
// handles the copy.
func (pw *PluginPanelWidget) copyChildTextSelection() bool {
	if pw.state == nil || pw.state.root == nil || !pw.treeCurrent {
		return false
	}
	if owner := pw.childSelectionOwner; owner != nil && widgetTreeContains(pw.state.root, owner) {
		if copier, ok := owner.(textSelectionCopier); ok && copier.CopyTextSelection() {
			return true
		}
	}
	if pw.state.focus != nil {
		if fw := pw.state.focus.Focused(); fw != nil {
			if copier, ok := fw.(textSelectionCopier); ok && copier.CopyTextSelection() {
				return true
			}
		}
	}
	// Tree-order fallback for a self-selecting child reached without a press
	// owner (e.g. a programmatic selection). Plugin UI selections are only made
	// by drag, so the owner path above is the normal one.
	return firstChildTextSelection(pw.state.root)
}

// textSelectionCopierAt returns the innermost self-selecting child under the
// absolute point, mirroring the geometry walk in widgets.OwnsDragAt.
func (pw *PluginPanelWidget) textSelectionCopierAt(x, y int) widgets.Widget {
	if pw.state == nil || pw.state.root == nil {
		return nil
	}
	return textSelectionCopierAt(pw.state.root, x, y)
}

func textSelectionCopierAt(w widgets.Widget, x, y int) widgets.Widget {
	if w == nil {
		return nil
	}
	r := w.GetRect()
	if x < r.X || x >= r.X+r.W || y < r.Y || y >= r.Y+r.H {
		return nil
	}
	if container, ok := w.(widgets.ContainerWidget); ok {
		for _, child := range container.WidgetChildren() {
			if hit := textSelectionCopierAt(child, x, y); hit != nil {
				return hit
			}
		}
	}
	if _, ok := w.(textSelectionCopier); ok {
		return w
	}
	return nil
}

// widgetTreeContains reports whether target is the same widget instance as a
// node in root's tree.
func widgetTreeContains(root, target widgets.Widget) bool {
	found := false
	var walk func(widgets.Widget)
	walk = func(w widgets.Widget) {
		if found || w == nil {
			return
		}
		if w == target {
			found = true
			return
		}
		if container, ok := w.(widgets.ContainerWidget); ok {
			for _, child := range container.WidgetChildren() {
				walk(child)
			}
		}
	}
	walk(root)
	return found
}

func firstChildTextSelection(w widgets.Widget) bool {
	if w == nil {
		return false
	}
	if copier, ok := w.(textSelectionCopier); ok && copier.CopyTextSelection() {
		return true
	}
	if container, ok := w.(widgets.ContainerWidget); ok {
		for _, child := range container.WidgetChildren() {
			if firstChildTextSelection(child) {
				return true
			}
		}
	}
	return false
}

// SelectAllText selects the focused input's text, or else the panel's.
func (pw *PluginPanelWidget) SelectAllText() {
	pw.clearTableCells()
	if inp := pw.FocusedInput(); inp != nil {
		inp.SelectAll()
		return
	}
	pw.sel.SelectAll()
}

func (pw *PluginPanelWidget) tableCellText() (string, bool) {
	var text string
	var ok bool
	pw.eachTable(func(t *widgets.TableWidget) {
		if !ok {
			text, ok = t.SelectedCellText()
		}
	})
	return text, ok
}

func (pw *PluginPanelWidget) clearTableCells() bool {
	cleared := false
	pw.eachTable(func(t *widgets.TableWidget) {
		if t.ClearCellSelection() {
			cleared = true
		}
	})
	return cleared
}

func (pw *PluginPanelWidget) eachTable(fn func(*widgets.TableWidget)) {
	if pw.state != nil && pw.state.root != nil {
		eachTable(pw.state.root, fn)
	}
}

func eachTable(w widgets.Widget, fn func(*widgets.TableWidget)) {
	switch v := w.(type) {
	case nil:
	case *widgets.TableWidget:
		fn(v)
	case widgets.ContainerWidget:
		for _, child := range v.WidgetChildren() {
			eachTable(child, fn)
		}
	}
}

func (pw *PluginPanelWidget) CancelPointerCapture() bool {
	canceled := pw.sel.Release()
	if pw.state != nil && pw.state.root != nil {
		canceled = widgets.CancelPointerCapture(pw.state.root) || canceled
	}
	return canceled
}

func (pw *PluginPanelWidget) dispatch(ev tcell.Event) widgets.EventResult {
	if pw.state != nil && pw.state.focus != nil {
		if result := pw.state.focus.HandleEvent(ev); result != widgets.EventIgnored {
			return result
		}
		// A key the focused widget ignored may still belong to a
		// scroll-view ancestor (key scrolling around a focused child).
		if _, isKey := ev.(*tcell.EventKey); isKey {
			path := pw.state.focus.FocusedPath()
			for i := len(path) - 2; i >= 0; i-- {
				if sv, ok := path[i].(*widgets.ScrollViewWidget); ok {
					if result := sv.HandleKeyScroll(ev); result != widgets.EventIgnored {
						return result
					}
				}
			}
		}
	}

	// Keys reach only the focused widget above: delivering them to the
	// whole tree lets unfocused widgets act without showing focus.
	if _, isKey := ev.(*tcell.EventKey); !isKey && pw.state != nil && pw.state.root != nil {
		if result := pw.state.root.HandleEvent(ev); result != widgets.EventIgnored {
			return result
		}
	}

	if pw.eventFunc != nil && pw.plugin.State != nil {
		tbl := eventToLua(pw.plugin.State, ev, pw.plugin.ControlModifiers)
		if tbl != nil {
			_ = pw.plugin.CallLuaFunc(pw.eventFunc, tbl)
		}
	}

	return widgets.EventIgnored
}

func (pw *PluginPanelWidget) CursorPosition() (int, int, bool) {
	if pw.state != nil && pw.state.focus != nil {
		if fw := pw.state.focus.Focused(); fw != nil {
			if cp, ok := fw.(widgets.CursorPositioner); ok {
				return cp.CursorPosition()
			}
		}
	}
	return 0, 0, false
}

// FocusedInput returns the input focused inside the panel, or nil, so pastes
// reach it.
func (pw *PluginPanelWidget) FocusedInput() *widgets.InputWidget {
	if pw.state == nil || pw.state.focus == nil {
		return nil
	}
	inp, _ := pw.state.focus.Focused().(*widgets.InputWidget)
	return inp
}

func (pw *PluginPanelWidget) Focusable() bool { return true }
func (pw *PluginPanelWidget) SetFocused(focused bool) {
	pw.focused = focused
	if !focused {
		pw.autofocus = false
		pw.sel.Release()
	}
	if pw.state != nil && pw.state.focus != nil {
		pw.state.focus.SetActive(focused)
	}
}

// FocusAutofocusInput moves the panel's focus to its first input with
// autofocus set. Without one it tries once more on the next render, which
// shows an input the same plugin callback has just added.
func (pw *PluginPanelWidget) FocusAutofocusInput() {
	if !pw.focusInput() {
		pw.autofocus = true
	}
}

func (pw *PluginPanelWidget) focusInput() bool {
	for _, item := range pw.state.focus.Items() {
		if iw, ok := item.(*widgets.InputWidget); ok && iw.Config.Autofocus {
			return pw.state.focus.Focus(iw)
		}
	}
	return false
}
func (pw *PluginPanelWidget) IsFocused() bool { return pw.focused }

func (pw *PluginPanelWidget) PluginName() string { return pw.plugin.Name }

// PluginTabKey is the tab key of a panel a file handler opened; the editor
// group keys the file's tab with it so ttt.close_tab and ttt.focus_tab find it.
func (pw *PluginPanelWidget) PluginTabKey() string { return pw.fileKey }

func (pw *PluginPanelWidget) Close() {
	if pw.state != nil && pw.state.root != nil {
		closeImages(pw.state.root)
	}
	if onClose := pw.OnClose; onClose != nil {
		pw.OnClose = nil
		onClose()
	}
}
