package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func editorTerminalKey(id string) string { return "terminal:" + id }

func editorTerminalTitle(spec TerminalSpec) string {
	if spec.Label != "" {
		return spec.Label
	}
	if spec.Shell != "" {
		return filepath.Base(spec.Shell)
	}
	return i18n.Text("panel.terminal")
}

func (a *App) SpawnEditorTerminal() {
	_, _ = a.SpawnTerminalSpec(TerminalSpec{InEditor: true})
}

func (a *App) SendNextTerminalKey() {
	if tw := a.focusedTerminalWidget(); tw != nil && !a.Root.HasOverlay() {
		a.Root.SendNextTerminalKey(tw)
	}
}

func (a *App) ToggleTerminalShortcutForwarding() {
	a.Root.SetForwardShortcuts(!a.Root.ForwardShortcuts)
	if a.Root.ForwardShortcuts {
		a.StatusNotify(i18n.Text("status.terminalShortcutsForwarded"))
	} else {
		a.StatusNotify(i18n.Text("status.tttShortcutsPrioritized"))
	}
}

func (a *App) NextTerminal() {
	a.switchTerminal(1)
}

func (a *App) PrevTerminal() {
	a.switchTerminal(-1)
}

func (a *App) switchTerminal(delta int) {
	count := a.TerminalPanel.Count()
	if count == 0 {
		return
	}
	index := (a.TerminalPanel.ActiveIndex() + delta + count) % count
	a.TerminalPanel.SetActive(index)
	if !a.ContentSplit.ShowBottom {
		a.ensureUsablePanelSize()
		a.showTerminalPanel()
	}
	a.BottomPanel.SetActivePanel("terminal")
	a.Root.SetFocus(a.TerminalPanel)
}

func (a *App) openEditorTerminal(entry TerminalTab, spec TerminalSpec) {
	id := entry.ID
	if entry.editorTitle == "" {
		entry.editorTitle = editorTerminalTitle(spec)
	}
	entry.Tab.OnClose = func() { a.releaseEditorTerminal(id) }
	a.EditorTerminals = append(a.EditorTerminals, entry)
	a.EditorGroup.OpenPluginTab(editorTerminalKey(id), entry.editorTitle, entry.Tab)
	a.Root.SetFocus(a.EditorGroup)
}

func (a *App) releaseEditorTerminal(id string) bool {
	idx := slices.IndexFunc(a.EditorTerminals, func(tt TerminalTab) bool { return tt.ID == id })
	if idx < 0 {
		return false
	}
	a.EditorTerminals[idx].Term.Close()
	a.forgetAppTerminal(id)
	a.EditorTerminals = slices.Delete(a.EditorTerminals, idx, idx+1)
	return true
}

// closeEditorTerminal closes the editor tab, which releases the terminal
// through the tab's OnClose.
func (a *App) closeEditorTerminal(id string) bool {
	if !slices.ContainsFunc(a.EditorTerminals, func(tt TerminalTab) bool { return tt.ID == id }) {
		return false
	}
	g := a.editorTerminalGroup(id)
	if g == nil || !g.ClosePluginTab(editorTerminalKey(id)) {
		a.releaseEditorTerminal(id)
	}
	return true
}

func (a *App) focusEditorTerminal(id string) bool {
	g := a.editorTerminalGroup(id)
	if g == nil || !g.FocusPluginTab(editorTerminalKey(id)) {
		return false
	}
	a.activateEditorGroup(g)
	a.Root.SetFocus(g)
	return true
}

// editorTerminalGroup looks the group up on each call because terminal tabs
// move between groups.
func (a *App) editorTerminalGroup(id string) *ui.EditorGroupWidget {
	key := editorTerminalKey(id)
	for _, g := range a.editorGroups() {
		if g.HasPluginTab(key) {
			return g
		}
	}
	return nil
}

// resizeEditorTerminals sizes every editor terminal, shown or not, to its
// group's content area: a hidden tab's own rect is stale.
func (a *App) resizeEditorTerminals() {
	for _, tt := range a.EditorTerminals {
		g := a.editorTerminalGroup(tt.ID)
		if g == nil {
			continue
		}
		area := g.ContentRect()
		if area.W <= 0 || area.H <= 0 {
			continue
		}
		tt.Tab.SetRect(area)
		if c := tt.Tab.ContentRect(); c.W > 0 && c.H > 0 {
			tt.Term.Resize(c.W, c.H)
		}
	}
}

func (a *App) syncActiveTerminal() {
	switch a.Root.Focused.(type) {
	case *ui.EditorGroupWidget, *ui.TerminalPanelWidget:
		a.lastTerminalArea = a.Root.Focused
	}
	id := ""
	if tw := terminalIn(a.lastTerminalArea); tw != nil {
		id = tw.ID
	}
	if id == a.activeTerminalID {
		return
	}
	a.activeTerminalID = id
	if a.PluginManager != nil {
		a.PluginManager.DispatchEvent("terminal.change", id)
	}
}

func (tt TerminalTab) location() string {
	if tt.Tab != nil {
		return plugin.TerminalLocationEditor
	}
	return plugin.TerminalLocationPanel
}

func (a *App) allTerminals() []TerminalTab {
	return slices.Concat(a.Terminals, a.EditorTerminals)
}

func (a *App) terminalByID(id string) *TerminalTab {
	for _, list := range [][]TerminalTab{a.Terminals, a.EditorTerminals} {
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
	}
	return nil
}

// MoveTerminalToPanel moves an editor terminal tab into the terminal panel
// without closing its underlying PTY session.
func (a *App) MoveTerminalToPanel(id string) bool {
	idx := slices.IndexFunc(a.EditorTerminals, func(tt TerminalTab) bool { return tt.ID == id })
	if idx < 0 {
		return false
	}
	entry := a.EditorTerminals[idx]
	g := a.editorTerminalGroup(id)
	a.EditorTerminals = slices.Delete(a.EditorTerminals, idx, idx+1)
	if entry.Tab != nil {
		entry.Tab.OnClose = nil
	}
	if g != nil {
		g.ClosePluginTab(editorTerminalKey(id))
	}
	entry.detachedEditorTab = entry.Tab
	entry.Tab = nil
	a.Terminals = append(a.Terminals, entry)
	a.TerminalPanel.AddTerminalLabeled(entry.Widget, entry.Label)
	if !a.ContentSplit.ShowBottom ||
		(a.ContentSplit.Position == ui.SplitRight && a.ContentSplit.RightW < ui.MinPanelWidth) ||
		(a.ContentSplit.Position != ui.SplitRight && a.ContentSplit.BottomH < ui.MinPanelHeight) {
		a.ensureUsablePanelSize()
	}
	a.showTerminalPanel()
	return true
}

// MoveTerminalToEditor moves a panel terminal into the active editor split
// without closing its underlying PTY session.
func (a *App) MoveTerminalToEditor(id string) bool {
	idx := slices.IndexFunc(a.Terminals, func(tt TerminalTab) bool { return tt.ID == id })
	if idx < 0 {
		return false
	}
	entry := a.Terminals[idx]
	a.Terminals = slices.Delete(a.Terminals, idx, idx+1)
	a.TerminalPanel.RemoveTerminal(idx)
	if a.TerminalPanel.Count() == 0 && a.BottomPanel.ActivePanel == "terminal" {
		a.setBottomPanelVisible(false)
	}
	entry.Tab = entry.detachedEditorTab
	entry.detachedEditorTab = nil
	if entry.Tab == nil {
		entry.Tab = ui.NewTerminalTabWidget(entry.Widget)
		entry.Tab.PaddingX = a.Settings.Terminal.PaddingX
		if entry.Widget.PaddingX != nil {
			entry.Tab.PaddingX = *entry.Widget.PaddingX
		}
	}
	a.openEditorTerminal(entry, TerminalSpec{Label: entry.Label})
	return true
}

func (a *App) activeEditorTerminalID() string {
	key := a.EditorGroup.PluginTabKey(a.EditorGroup.ActiveTabIndex())
	id, ok := strings.CutPrefix(key, "terminal:")
	if !ok || !slices.ContainsFunc(a.EditorTerminals, func(tt TerminalTab) bool { return tt.ID == id }) {
		return ""
	}
	return id
}

func (a *App) activePanelTerminalID() string {
	idx := a.TerminalPanel.ActiveIndex()
	if idx >= 0 && idx < len(a.Terminals) {
		return a.Terminals[idx].ID
	}
	return ""
}

func (a *App) moveActiveEditorTerminalToPanel() {
	if id := a.activeEditorTerminalID(); id != "" {
		a.MoveTerminalToPanel(id)
	}
}

func (a *App) moveActivePanelTerminalToEditor() {
	if id := a.activePanelTerminalID(); id != "" {
		a.MoveTerminalToEditor(id)
	}
}

func (a *App) RenameActiveEditorTerminal() {
	id := a.activeEditorTerminalID()
	if id == "" || a.Root.HasModalOverlay() {
		return
	}
	a.ShowInputDialogEx(i18n.Text("general.rename"), i18n.Text("general.newName"), a.terminalByID(id).editorTitle, i18n.Text("general.rename"), func(name string) {
		a.renameEditorTerminal(id, name)
	})
}

// Label is the panel badge, so a rename changes only editorTitle: panel tabs
// stay numbered.
func (a *App) renameEditorTerminal(id, name string) bool {
	name = strings.TrimSpace(name)
	tt := a.terminalByID(id)
	if name == "" || tt == nil {
		return false
	}
	tt.editorTitle = name
	if g := a.editorTerminalGroup(id); g != nil {
		g.SetPluginTabTitle(editorTerminalKey(id), name)
	}
	return true
}

func (a *App) appendEditorTerminalMenuItems(items []ui.ContextMenuItem) []ui.ContextMenuItem {
	if a.activeEditorTerminalID() != "" {
		return append(items,
			ui.ContextMenuItem{Label: i18n.Text("menu.renameTerminal"), Command: "terminal.rename"},
			ui.ContextMenuItem{Label: i18n.Text("menu.moveToSidepanel"), Command: "terminal.moveToPanel"},
		)
	}
	return items
}

func (a *App) appendMoveToEditorMenuItem(items []ui.ContextMenuItem) []ui.ContextMenuItem {
	if a.activePanelTerminalID() != "" {
		return append(items, ui.ContextMenuItem{Label: i18n.Text("menu.moveToEditor"), Command: "terminal.moveToEditor"})
	}
	return items
}
