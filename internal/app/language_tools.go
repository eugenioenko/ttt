package app

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/config/langtools"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/view"
	"github.com/eugenioenko/ttt/internal/widgets"
)

const languageToolsCheckColumn = 0

// languageToolsView is shared by the Language Tools drawer and the Settings
// tab; settings returns the copy each one edits.
type languageToolsView struct {
	app      *App
	settings func() *config.Settings
	changed  func()

	tools    []langtools.Tool
	detector *toolDetector
	scan     *languageToolsScan

	table    *widgets.TableWidget
	footer   *widgets.VStackWidget
	message  *widgets.LabelWidget
	progress *widgets.ProgressWidget
	root     *widgets.VStackWidget
}

type languageToolsScan struct {
	pending map[string]bool
	results map[string]bool
}

func (a *App) newLanguageToolsView(settings func() *config.Settings, changed func()) *languageToolsView {
	tools, err := langtools.Tools()
	if err != nil {
		a.LogOutput("error", "languages", err.Error())
	}
	v := &languageToolsView{app: a, settings: settings, changed: changed, tools: tools}
	v.detector = newToolDetector(a, v.detected)

	v.table = widgets.NewTableWidget(widgets.TableConfig{
		Columns:     v.columns(),
		KeyCommands: map[rune]string{' ': "toggle"},
		OnCommand:   func(_ string, row int) { v.toggle(row) },
		OnActivate:  v.toggle,
		OnCellClick: v.cellClicked,
		EmptyText:   i18n.Text("languageTools.empty"),
	})
	v.message = widgets.NewLabelWidget(widgets.LabelConfig{Style: term.StyleMuted})
	v.progress = widgets.NewProgressWidget(widgets.ProgressConfig{})
	v.footer = widgets.NewVStackWidget(v.message)

	detect := widgets.NewButtonWidget(widgets.ButtonConfig{Label: i18n.Text("languageTools.autoDetect"), OnClick: v.autoDetect})
	buttons := widgets.NewHStackWidget(v.footer, detect)
	buttons.Gap = 1
	buttons.FixedHeight = 1
	buttons.Box.PaddingLeft = 1
	buttons.Box.PaddingRight = 1

	v.root = widgets.NewVStackWidget(
		v.table,
		widgets.NewDividerWidget(widgets.DividerConfig{}),
		buttons,
	)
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
		toolW = max(toolW, textwidth.String(t.ID))
	}
	kind := i18n.Text("languageTools.type")
	status := i18n.Text("languageTools.status")
	return []widgets.TableColumn{
		{Width: 1},
		{Label: language, MinWidth: languageW},
		{Label: kind, Width: widest(kind, i18n.Text("languageTools.languageServer"), i18n.Text("languageTools.debugger"))},
		{Label: tool, MinWidth: toolW},
		{Label: status, Width: widest(status, toolStatusText(toolChecking), toolStatusText(toolFound), toolStatusText(toolMissing), i18n.Text("languageTools.available"))},
	}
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

// checkEnabled looks up configured tools only; scanning the whole catalog
// waits for Auto-detect.
func (v *languageToolsView) checkEnabled() {
	s := v.settings()
	for _, t := range v.tools {
		if langtools.Enabled(s, t) {
			v.detector.check(t)
		}
	}
	v.refresh()
}

func (v *languageToolsView) close() {
	v.detector.close()
	v.scan = nil
}

func (v *languageToolsView) cellClicked(row, col int) {
	if col == languageToolsCheckColumn {
		v.toggle(row)
	}
}

func (v *languageToolsView) toggle(row int) {
	if row < 0 || row >= len(v.tools) {
		return
	}
	t := v.tools[row]
	s := v.settings()
	if langtools.Enabled(s, t) {
		langtools.Disable(s, t)
	} else {
		langtools.Enable(s, t)
		v.detector.check(t)
	}
	v.changed()
	v.refresh()
}

func (v *languageToolsView) autoDetect() {
	if v.scan != nil || len(v.tools) == 0 {
		return
	}
	v.scan = &languageToolsScan{pending: map[string]bool{}, results: map[string]bool{}}
	for _, t := range v.tools {
		v.scan.pending[t.ID] = true
	}
	v.footer.Children = []widgets.Widget{v.progress}
	v.progress.Config.Value = 0
	for _, t := range v.tools {
		v.detector.check(t)
	}
	if v.scan != nil {
		v.refresh()
	}
}

func (v *languageToolsView) detected(id string, found bool) {
	scan := v.scan
	if scan == nil || !scan.pending[id] {
		v.app.rememberLanguageTools(map[string]bool{id: found})
		v.refresh()
		return
	}
	delete(scan.pending, id)
	scan.results[id] = found
	if len(scan.pending) > 0 {
		v.refresh()
		return
	}
	v.scan = nil
	v.app.rememberLanguageTools(scan.results)
	enabled := v.enableDetected(scan.results)
	v.footer.Children = []widgets.Widget{v.message}
	if len(enabled) > 0 {
		v.changed()
	}
	v.refresh()
	if len(enabled) > 0 {
		v.message.Config.Text = i18n.Format("languageTools.enabled", i18n.Args{"count": strconv.Itoa(len(enabled))})
	} else {
		v.message.Config.Text = i18n.Text("languageTools.nothingNew")
	}
}

// enableDetected never replaces a language's configured server. v.tools is
// ordered by priority, so the first alternative found wins.
func (v *languageToolsView) enableDetected(results map[string]bool) []string {
	s := v.settings()
	var enabled []string
	for _, t := range v.tools {
		if !results[t.ID] || langtools.Enabled(s, t) {
			continue
		}
		if t.Kind == langtools.KindLSP {
			if _, taken := s.LSP.Servers[t.Key]; taken {
				continue
			}
		}
		langtools.Enable(s, t)
		enabled = append(enabled, t.ID)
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
	rows := make([][]string, len(v.tools))
	missing := 0
	for i, t := range v.tools {
		enabled := langtools.Enabled(s, t)
		check := icons.MergeUnchecked
		if enabled {
			check = icons.MergeChecked
		}
		kind := i18n.Text("languageTools.languageServer")
		if t.Kind == langtools.KindDebug {
			kind = i18n.Text("languageTools.debugger")
		}
		if enabled && v.detector.status[t.ID] == toolMissing {
			missing++
		}
		rows[i] = []string{string(icons.Rune(check)), t.Label, kind, t.ID, v.status(t, enabled)}
	}
	v.table.Config.Rows = rows
	if v.scan != nil {
		done := len(v.scan.results)
		v.message.Config.Text = ""
		v.progress.Config.Value = float64(done) / float64(done+len(v.scan.pending))
		return
	}
	if missing > 0 {
		v.message.Config.Text = i18n.Format("languageTools.missingCount", i18n.Args{"count": strconv.Itoa(missing)})
	} else {
		v.message.Config.Text = ""
	}
}

func (a *App) ShowLanguageTools() {
	if a.languageTools != nil {
		a.Root.SetFocus(a.languageTools.adapter)
		return
	}
	if a.Root.HasModalOverlay() {
		return
	}
	v := a.newLanguageToolsView(func() *config.Settings { return a.Settings }, func() { a.SaveAndApplySettings() })
	drawer := widgets.NewDrawerWidget(widgets.DrawerConfig{
		Width:     92,
		MinWidth:  48,
		Side:      "right",
		Borders:   *a.Borders,
		OnDismiss: a.closeLanguageTools,
	})
	title := widgets.NewTitleWidget(widgets.TitleConfig{Title: i18n.Text("languageTools.title"), Padded: true})
	drawer.SetContent(widgets.NewVStackWidget(title, v.root))
	a.languageTools = &languageToolsDrawer{view: v, adapter: a.ShowDrawer(drawer)}
	v.checkEnabled()
	v.selectActiveFile()
}

func (v *languageToolsView) selectActiveFile() {
	a := v.app
	h := a.EditorGroup.Editor.Highlighter
	if a.EditorGroup.ActiveBuffer() == nil || h == nil {
		return
	}
	ext := strings.ToLower(filepath.Ext(a.EditorGroup.ActiveFilePath()))
	match := -1
	for i, t := range v.tools {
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

type languageToolsDrawer struct {
	view    *languageToolsView
	adapter *ui.WidgetAdapter
}

func (a *App) closeLanguageTools() {
	d := a.languageTools
	if d == nil {
		return
	}
	a.languageTools = nil
	d.view.close()
	a.restoreFocus(a.Root.RemoveOverlay(d.adapter))
	a.SyncLanguageSegment()
}

func (a *App) syncLanguageToolsSegment() {
	text := string(icons.Rune(icons.LanguageTools))
	if a.languageToolAvailable() {
		text += " " + i18n.Text("languageTools.available")
	}
	a.Status.SetSegment(view.StatusSegment{ID: "languageTools", Side: "right", Priority: 502, Text: text, OnClick: a.ShowLanguageTools})
}

// languageToolAvailable reads the detection cache only: the status bar syncs
// on every keystroke and must not look anything up on PATH.
func (a *App) languageToolAvailable() bool {
	if len(a.State.LanguageToolsFound) == 0 || a.EditorGroup.ActiveBuffer() == nil {
		return false
	}
	h := a.EditorGroup.Editor.Highlighter
	if h == nil {
		return false
	}
	tools, _ := langtools.Tools()
	ext := strings.ToLower(filepath.Ext(a.EditorGroup.ActiveFilePath()))
	for _, t := range tools {
		if !slices.Contains(a.State.LanguageToolsFound, t.ID) || !t.Serves(ext, h.Language(), h.LanguageID()) || langtools.Enabled(a.Settings, t) {
			continue
		}
		if _, taken := a.Settings.LSP.Servers[t.Key]; t.Kind == langtools.KindLSP && taken {
			continue
		}
		return true
	}
	return false
}
