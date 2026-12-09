package app

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/config/langtools"
	"github.com/eugenioenko/ttt/internal/core/clipboard"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

const (
	languageToolsTabID       = "language-tools"
	languageToolsCheckColumn = 0
)

// languageToolsView is shared by the Language Tools tab and the Settings tab;
// settings returns the copy each one edits.
type languageToolsView struct {
	filePath string
	app      *App
	settings func() *config.Settings
	changed  func()

	visible  []langtools.Tool
	search   *widgets.InputWidget
	tools    []langtools.Tool
	detector *toolDetector
	// checking holds the lookups in flight and checked counts the finished
	// ones since the last time nothing was in flight, for the progress bar.
	checking map[string]bool
	checked  int
	// detected collects results while Auto-detect runs; nil otherwise.
	detected map[string]bool
	notice   string

	table    *widgets.TableWidget
	footer   *widgets.VStackWidget
	body     []widgets.Widget
	message  *widgets.LabelWidget
	progress *widgets.ProgressWidget
	root     *widgets.VStackWidget
}

func (a *App) newLanguageToolsView(settings func() *config.Settings, changed func()) *languageToolsView {
	tools, err := langtools.Tools()
	if err != nil {
		a.LogOutput("error", "languages", err.Error())
	}
	v := &languageToolsView{filePath: a.EditorGroup.ActiveFilePath(), app: a, settings: settings, changed: changed, tools: tools, checking: map[string]bool{}}
	v.detector = newToolDetector(a, v.onDetected)

	v.table = widgets.NewTableWidget(widgets.TableConfig{
		Columns:     v.columns(),
		KeyCommands: map[rune]string{' ': "toggle"},
		OnCommand:   func(_ string, row int) { v.toggle(row) },
		OnActivate:  v.toggle,
		OnCellClick: v.cellClicked,
		EmptyText:   i18n.Text("languageTools.empty"),
	})
	v.table.Box.PaddingLeft = 1
	v.table.Box.PaddingRight = 1
	v.message = widgets.NewLabelWidget(widgets.LabelConfig{Style: term.StyleMuted})
	v.progress = widgets.NewProgressWidget(widgets.ProgressConfig{Neutral: true})
	v.footer = widgets.NewVStackWidget(v.message)

	detect := widgets.NewButtonWidget(widgets.ButtonConfig{Label: i18n.Text("languageTools.autoDetect"), Variant: widgets.ButtonFilled, OnClick: v.autoDetect})
	buttons := widgets.NewHStackWidget(v.footer, detect)
	buttons.Gap = 1
	buttons.FixedHeight = 1
	buttons.Box.PaddingLeft = 1
	buttons.Box.PaddingRight = 1

	v.search = widgets.NewInputWidget(widgets.InputConfig{
		Placeholder: i18n.Text("languageTools.search"),
		OnChange: func(string) {
			v.table.ClearCellSelection()
			v.refresh()
		},
	})
	v.search.Box.PaddingLeft, v.search.Box.PaddingRight = 1, 1
	v.body = []widgets.Widget{v.search, widgets.NewDividerWidget(widgets.DividerConfig{}), v.table, widgets.NewDividerWidget(widgets.DividerConfig{}), buttons}
	v.root = widgets.NewVStackWidget(v.body...)
	v.refresh()
	return v
}

func (v *languageToolsView) columns() []widgets.TableColumn {
	widest := func(texts ...string) int {
		w := 1
		for _, t := range texts {
			w = max(w, textwidth.String(t))
		}
		return w
	}
	language, tool := i18n.Text("languageTools.language"), i18n.Text("languageTools.tool")
	languageW, toolW := widest(language), widest(tool)
	for _, t := range v.tools {
		languageW = max(languageW, textwidth.String(t.Label))
		toolW = max(toolW, textwidth.String(toolName(t)))
	}
	kind := i18n.Text("languageTools.type")
	status := i18n.Text("languageTools.status")
	return []widgets.TableColumn{
		{Width: 1, Clickable: true},
		{Label: language, MinWidth: languageW},
		{Label: kind, Width: widest(kind, i18n.Text("languageTools.languageServer"), i18n.Text("languageTools.debugger"), i18n.Text("languageTools.formatter"))},
		{Label: tool, MinWidth: toolW},
		// One extra column keeps the longest status off the scrollbar.
		{Label: status, Width: 1 + widest(status, toolStatusText(toolChecking), toolStatusText(toolFound), toolStatusText(toolMissing), i18n.Text("languageTools.available"))},
	}
}

func toolName(t langtools.Tool) string {
	if t.Name != "" {
		return t.Name
	}
	if t.Kind == langtools.KindFormatter {
		return t.Command()[0]
	}
	return t.ID
}

func toolStatusText(st toolStatus) string {
	switch st {
	case toolChecking:
		return i18n.Text("languageTools.checking")
	case toolFound:
		return "✓ " + i18n.Text("languageTools.installed")
	case toolMissing:
		return "✗ " + i18n.Text("languageTools.notFound")
	}
	return ""
}

func (v *languageToolsView) check(t langtools.Tool) {
	v.checking[t.ID] = true
	cmd := slices.Clone(t.DetectCommand(v.settings()))
	if t.Kind == langtools.KindLSP && len(cmd) > 0 {
		path := v.filePath
		root := v.app.lspWorkDir(path)
		start := root
		if path != "" {
			start = filepath.Dir(path)
		}
		markers := t.Server.RootMarkers
		if langtools.Enabled(v.settings(), t) {
			markers = v.settings().LSP.Servers[t.Key].RootMarkers
		}
		if found := lsp.FindRoot(start, markers); found != "" {
			root = found
		}
		cmd[0] = lsp.CommandPath(cmd[0], root)
	}
	v.detector.check(t.ID, cmd)
}

// checkEnabled looks up configured tools only; scanning the whole catalog
// waits for Auto-detect.
func (v *languageToolsView) checkEnabled() {
	s := v.settings()
	for _, t := range v.tools {
		if langtools.Enabled(s, t) {
			v.check(t)
		}
	}
	v.refresh()
}

func (v *languageToolsView) close() {
	v.detector.close()
	v.checking = map[string]bool{}
	v.detected = nil
}

func (v *languageToolsView) cellClicked(row, col int) {
	if col == languageToolsCheckColumn {
		v.toggle(row)
	}
}

func (v *languageToolsView) toggle(row int) {
	if row < 0 || row >= len(v.visible) {
		return
	}
	t := v.visible[row]
	s := v.settings()
	v.notice = ""
	if langtools.Enabled(s, t) {
		langtools.Disable(s, t)
	} else {
		langtools.Enable(s, t)
		v.check(t)
	}
	v.changed()
	v.refresh()
}

func (v *languageToolsView) autoDetect() {
	if v.detected != nil || len(v.tools) == 0 {
		return
	}
	v.notice = ""
	v.detected = map[string]bool{}
	for _, t := range v.tools {
		v.checking[t.ID] = true
	}
	for _, t := range v.tools {
		v.check(t)
	}
	v.refresh()
}

func (v *languageToolsView) onDetected(id string, found bool) {
	if v.checking[id] {
		delete(v.checking, id)
		v.checked++
	}
	if found {
		v.restartFailedServer(id)
	}
	if v.detected != nil {
		v.detected[id] = found
	} else {
		v.app.rememberLanguageTools(map[string]bool{id: found})
	}
	if len(v.checking) == 0 {
		v.checked = 0
		if v.detected != nil {
			v.finishAutoDetect()
		}
	}
	v.refresh()
}

// restartFailedServer retries a configured server that failed to start while
// its executable was missing: the manager keeps that failure until a restart,
// so installing the tool alone would not bring the server up.
func (v *languageToolsView) restartFailedServer(id string) {
	a := v.app
	i := slices.IndexFunc(v.tools, func(t langtools.Tool) bool { return t.ID == id })
	if i < 0 || a.LspManager == nil {
		return
	}
	t := v.tools[i]
	if t.Kind == langtools.KindLSP && langtools.Enabled(a.Settings, t) && a.LspManager.State(t.Key) == lsp.ServerFailed {
		a.reloadLSPServer(t.Key)
	}
}

func (v *languageToolsView) finishAutoDetect() {
	results := v.detected
	v.detected = nil
	v.app.rememberLanguageTools(results)
	enabled := v.enableDetected(results)
	if enabled > 0 {
		v.changed()
		v.notice = i18n.Format("languageTools.enabled", i18n.Args{"count": strconv.Itoa(enabled)})
	} else {
		v.notice = i18n.Text("languageTools.nothingNew")
	}
}

// enableDetected never replaces a configured server or adapter. v.tools is
// ordered by priority, so the first alternative found wins.
func (v *languageToolsView) enableDetected(results map[string]bool) int {
	s := v.settings()
	enabled := 0
	for _, t := range v.tools {
		if !results[t.ID] {
			continue
		}
		if t.Kind == langtools.KindFormatter {
			if langtools.EnableMissingFormatter(s, t) {
				enabled++
			}
			continue
		}
		if langtools.Enabled(s, t) {
			continue
		}
		if _, taken := s.LSP.Servers[t.Key]; t.Kind == langtools.KindLSP && taken {
			continue
		}
		if t.Kind == langtools.KindDebug && langtools.DebugKeyTaken(s, t) {
			continue
		}
		langtools.Enable(s, t)
		enabled++
	}
	return enabled
}

func (v *languageToolsView) status(t langtools.Tool, enabled bool) string {
	switch st := v.detector.status[t.ID]; {
	case st == toolChecking, enabled:
		return toolStatusText(st)
	case st == toolFound, st == toolUnknown && slices.Contains(v.app.State.LanguageToolsFound, t.ID):
		return i18n.Text("languageTools.available")
	}
	return ""
}

func (v *languageToolsView) refresh() {
	s := v.settings()
	selected := ""
	if i := v.table.SelectedIndex(); i >= 0 && i < len(v.visible) {
		selected = v.visible[i].ID
	}
	v.visible = nil
	var rows [][]string
	query := strings.Fields(strings.ToLower(v.search.Text()))
	var missing []langtools.Tool
	for _, t := range v.tools {
		enabled := langtools.Enabled(s, t)
		check := icons.MergeUnchecked
		if enabled {
			check = icons.MergeChecked
		}
		kind := i18n.Text("languageTools.languageServer")
		if t.Kind == langtools.KindDebug {
			kind = i18n.Text("languageTools.debugger")
		} else if t.Kind == langtools.KindFormatter {
			kind = i18n.Text("languageTools.formatter")
		}
		searchable := strings.ToLower(strings.Join([]string{t.Label, kind, t.ID, toolName(t), strings.Join(t.Extensions, " ")}, " "))
		if slices.ContainsFunc(query, func(word string) bool { return !strings.Contains(searchable, word) }) {
			continue
		}
		if enabled && v.detector.status[t.ID] == toolMissing {
			missing = append(missing, t)
		}
		v.visible = append(v.visible, t)
		rows = append(rows, []string{string(icons.Rune(check)), t.Label, kind, toolName(t), v.status(t, enabled)})
	}
	v.table.Config.Rows = rows
	v.table.Config.EmptyText = i18n.Text("languageTools.empty")
	if len(query) > 0 {
		v.table.Config.EmptyText = i18n.Text("languageTools.noMatches")
	}
	v.table.SetSelectedIndex(max(0, slices.IndexFunc(v.visible, func(t langtools.Tool) bool { return t.ID == selected })))
	v.root.Children = append(slices.Clone(v.body), v.installLinks(missing)...)
	if len(v.checking) > 0 {
		v.footer.Children = []widgets.Widget{v.progress}
		v.progress.Config.Value = float64(v.checked) / float64(v.checked+len(v.checking))
		return
	}
	v.footer.Children = []widgets.Widget{v.message}
	switch {
	case v.notice != "":
		v.message.Config.Text = v.notice
	case len(missing) > 0:
		v.message.Config.Text = i18n.Format("languageTools.missingCount", i18n.Args{"count": strconv.Itoa(len(missing))})
	default:
		v.message.Config.Text = ""
	}
}

func (v *languageToolsView) openURL(url string) {
	if open := v.app.EditorGroup.OnOpenURL; open != nil {
		open(url)
	}
}

func (v *languageToolsView) installLinks(missing []langtools.Tool) []widgets.Widget {
	links := make([]widgets.Widget, 0, len(missing))
	for _, t := range missing {
		link := widgets.NewLinkWidget(toolName(t)+":", t.Docs, v.openURL)
		link.Box.PaddingLeft, link.Box.PaddingRight = 1, 1
		links = append(links, link)
	}
	return links
}

func (v *languageToolsView) selectActiveFile() {
	a := v.app
	h := a.EditorGroup.Editor.Highlighter
	if a.EditorGroup.ActiveBuffer() == nil || h == nil {
		return
	}
	ext := strings.ToLower(filepath.Ext(a.EditorGroup.ActiveFilePath()))
	match := -1
	for i, t := range v.visible {
		if !t.Serves(ext, h.Language(), h.LanguageID()) {
			continue
		}
		if t.Kind == langtools.KindLSP {
			match = i
			break
		}
		if match < 0 {
			match = i
		}
	}
	if match >= 0 {
		v.table.SetSelectedIndex(match)
	}
}

type languageToolsTab struct {
	view    *languageToolsView
	adapter *languageToolsContent
}

type languageToolsContent struct {
	*ui.WidgetAdapter
	table *widgets.TableWidget
	sel   widgets.TextSelection
}

func (c *languageToolsContent) Render(surface ui.Surface) {
	c.WidgetAdapter.Render(surface)
	c.sel.Snapshot(surface)
	c.sel.Highlight(surface, term.StyleSelection)
}

func (c *languageToolsContent) HandleEvent(ev tcell.Event) widgets.EventResult {
	switch e := ev.(type) {
	case *tcell.EventMouse:
		if e.Buttons()&tcell.Button1 != 0 && !c.sel.Pressed() {
			c.table.ClearCellSelection()
		}
		mx, my := e.Position()
		if result, ok := c.sel.Track(e, c.GetRect(), widgets.OwnsDragAt(c.W, mx, my)); ok {
			return result
		}
		result := c.WidgetAdapter.HandleEvent(ev)
		if result == widgets.EventCaptured {
			c.sel.Block()
		}
		return result
	case *tcell.EventKey:
		if e.Key() == tcell.KeyEscape {
			cleared := c.sel.Clear()
			if c.table.ClearCellSelection() || cleared {
				return widgets.EventConsumed
			}
		}
	}
	return c.WidgetAdapter.HandleEvent(ev)
}

func (c *languageToolsContent) CopyTextSelection() bool {
	if input, ok := c.FocusedWidget().(*widgets.InputWidget); ok {
		input.CopySelection()
		return true
	}
	if text, ok := c.table.SelectedCellText(); ok {
		clipboard.Set(text)
		return true
	}
	if !c.sel.Active() {
		return false
	}
	clipboard.Set(c.sel.Text())
	c.sel.Clear()
	return true
}

func (c *languageToolsContent) SelectAllText() {
	if input, ok := c.FocusedWidget().(*widgets.InputWidget); ok {
		input.SelectAll()
		return
	}
	c.table.ClearCellSelection()
	c.sel.SelectAll()
}

func (c *languageToolsContent) SetFocused(focused bool) {
	if !focused {
		c.sel.Release()
	}
	c.WidgetAdapter.SetFocused(focused)
}

func (c *languageToolsContent) CancelPointerCapture() bool {
	canceled := c.sel.Release()
	return c.WidgetAdapter.CancelPointerCapture() || canceled
}

func (a *App) ShowLanguageTools() {
	a.showLanguageTools((*languageToolsView).selectActiveFile)
}

func (a *App) showLanguageTools(selectTool func(*languageToolsView)) {
	if t := a.languageTools; t != nil {
		if path := a.EditorGroup.ActiveFilePath(); path != "" && !a.EditorGroup.IsActiveVirtual() {
			t.view.filePath = path
		}
		selectTool(t.view)
		t.view.checkEnabled()
		if !a.EditorGroup.SwitchToTabByPath(languageToolsTabID) {
			a.EditorGroup.OpenPluginTab(languageToolsTabID, i18n.Text("command.languageTools"), t.adapter)
		}
		a.FocusEditor()
		t.adapter.SetFocused(true)
		return
	}
	v := a.newLanguageToolsView(func() *config.Settings { return a.Settings }, func() { a.SaveAndApplySettings() })
	selectTool(v)
	t := &languageToolsTab{view: v, adapter: &languageToolsContent{WidgetAdapter: ui.NewWidgetAdapter(v.root), table: v.table}}
	a.languageTools = t
	a.EditorGroup.OpenPluginTab(languageToolsTabID, i18n.Text("command.languageTools"), t.adapter)
	a.FocusEditor()
	t.adapter.SetFocused(true)
	v.checkEnabled()
}

func (a *App) cleanupLanguageToolsTab(id string) {
	if id == languageToolsTabID && a.languageTools != nil {
		a.languageTools.view.close()
		a.languageTools = nil
	}
}
