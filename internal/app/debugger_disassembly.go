package app

import (
	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

const (
	debugSourceOnly   = "source"
	debugAssemblyOnly = "disassembly"
	debugSideBySide   = "sourceAndDisassembly"
)

const assemblyTab = "ttt:debug/disassembly"

func debugViews() []struct{ mode, id, label string } {
	return []struct{ mode, id, label string }{
		{debugSourceOnly, "debug.showSource", i18n.Text("debug.sourceView")},
		{debugAssemblyOnly, "debug.showDisassembly", i18n.Text("debug.assemblyView")},
		{debugSideBySide, "debug.showSourceAndDisassembly", i18n.Text("debug.splitView")},
	}
}

func (a *App) registerDebugViews() {
	for _, v := range debugViews() {
		a.Reg.Register(command.Command{ID: v.id, Title: v.label, PaletteHidden: true, Handler: func() { a.setDebugView(v.mode) }})
	}
}

func (a *App) selectedDebugFrame() debugFrame {
	p := &a.debugger.panel
	for _, f := range p.frames {
		if f.ID == p.frameID {
			return f
		}
	}
	return debugFrame{}
}

func (a *App) canDisassemble() bool {
	r := a.activeDebugPeer()
	return r != nil && r.session != nil && r.disassembles && r.thread != nil && !r.busy && !r.stepping && !a.debugger.panel.stale && a.selectedDebugFrame().InstructionPointerReference != ""
}

func groupDebugMode(g *ui.EditorGroupWidget) string {
	pane := g.ActiveDisassemblyPane()
	if pane == nil {
		return debugSourceOnly
	}
	if pane == g.SplitDisassemblyPane() {
		return debugSideBySide
	}
	return debugAssemblyOnly
}

func (a *App) toggleDebugToolbarView() {
	state := config.LoadState()
	state.DebugToolbarViewHidden = !a.State.DebugToolbarViewHidden
	if err := config.SaveState(state); err != nil {
		a.StatusError(err.Error())
		return
	}
	a.State.DebugToolbarViewHidden = state.DebugToolbarViewHidden
}

func (a *App) debugViewLabel() string {
	if a.State.DebugToolbarViewHidden {
		return ""
	}
	r := a.activeDebugPeer()
	stepping := r != nil && (r.stepping || r.thread != nil && a.debugger.panel.stale)
	if groupDebugMode(a.EditorGroup) != debugSourceOnly {
		a.debugger.viewLabelShown = true
	} else if !stepping {
		a.debugger.viewLabelShown = a.canDisassemble()
	}
	if !a.debugger.viewLabelShown {
		return ""
	}
	return i18n.Text("debug.view")
}

func (a *App) preferredDebugView() string {
	switch a.State.DebugView {
	case debugAssemblyOnly, debugSideBySide:
		return a.State.DebugView
	default:
		return debugSourceOnly
	}
}

func (a *App) canApplyDebugView(mode string) bool {
	return mode == debugSourceOnly || a.canDisassemble() && (mode != debugSideBySide || a.selectedDebugFrame().Source.Path != "")
}

func (a *App) debugViewItems() []ui.ContextMenuItem {
	selected := a.preferredDebugView()
	running := a.debugger.run != nil
	if running {
		selected = groupDebugMode(a.EditorGroup)
	}
	var items []ui.ContextMenuItem
	for _, v := range debugViews() {
		items = append(items, ui.ContextMenuItem{Label: v.label, Command: v.id, Checked: menuChecked(v.mode == selected), Disabled: running && !a.canApplyDebugView(v.mode)})
	}
	return items
}

func (a *App) showDebugViewMenu(x, y int) { openContextMenu(a, a.debugViewItems(), x, y) }

func (a *App) showDebugFrameSource(f debugFrame) {
	g := a.EditorGroup
	if g == nil || f.Source.Path == "" {
		return
	}
	path := f.Source.Path
	for _, group := range a.editorGroups() {
		pane := group.SplitDisassemblyPane()
		if pane == nil || group.ActiveFilePath() == path {
			continue
		}
		if group.ActiveDisassemblyPane() == pane && f.Line > 0 {
			if group.SwitchToTabByPath(path) || group.OpenFile(path) == nil {
				group.SetDisassemblyPane(pane)
				group.GoToLine(a.debugRuntimeBufferLine(path, f.Line))
				continue
			}
		}
		group.SetDisassemblyPane(nil)
		pane.Close()
	}
	if f.Line > 0 && groupDebugMode(g) != debugAssemblyOnly {
		a.revealDebugLocation(path, a.debugRuntimeBufferLine(path, f.Line))
	}
}

func (a *App) closeGroupDisassembly(g *ui.EditorGroupWidget) {
	if pane := g.SplitDisassemblyPane(); pane != nil {
		a.debugger.assemblyFraction = pane.Fraction()
		g.SetDisassemblyPane(nil)
		pane.Close()
	}
	for i := g.TabCount() - 1; i >= 0; i-- {
		if pane, ok := g.TabContent(i).(*ui.DisassemblyPane); ok {
			restore := g.ActiveTabIndex() == i
			g.ClosePluginTab(assemblyTab)
			if restore {
				g.SwitchToTabByPath(pane.PreviousTab)
			}
		}
	}
}

func (a *App) setDebugView(mode string) {
	run := a.debugger.run
	if run != nil && !a.canApplyDebugView(mode) {
		return
	}
	if mode != a.State.DebugView {
		state := config.LoadState()
		state.DebugView = mode
		if err := config.SaveState(state); err != nil {
			a.StatusError(err.Error())
		} else {
			a.State.DebugView = mode
		}
	}
	if run == nil {
		return
	}
	run.viewInitialized = true
	if groupDebugMode(a.EditorGroup) != mode {
		a.applyDebugView(mode)
		a.refreshDisassembly()
	}
}

func (a *App) restoreDebugView() {
	run := a.debugger.run
	if run == nil || run.viewInitialized || !a.canDisassemble() {
		return
	}
	mode := a.preferredDebugView()
	if !a.canApplyDebugView(mode) {
		return
	}
	run.viewInitialized = true
	if mode != debugSourceOnly && groupDebugMode(a.EditorGroup) != mode {
		a.applyDebugView(mode)
	}
}

func (a *App) applyDebugView(mode string) {
	g := a.EditorGroup
	f := a.selectedDebugFrame()
	reveal := mode != debugAssemblyOnly && f.Source.Path != "" && g.ActiveFilePath() != f.Source.Path
	if reveal && !g.SwitchToTabByPath(f.Source.Path) {
		if err := g.OpenFile(f.Source.Path); err != nil {
			a.StatusError(err.Error())
			return
		}
	}
	a.closeGroupDisassembly(g)
	if reveal && f.Line > 0 {
		g.GoToLine(f.Line)
	}
	if mode == debugSourceOnly {
		return
	}
	pane := ui.NewDisassemblyPane(a.debugger.assemblyFraction, g.SyntaxHighlight)
	pane.MouseScrollLines = g.Editor.MouseScrollLines
	if mode == debugSideBySide {
		g.SetDisassemblyPane(pane)
	} else {
		pane.PreviousTab = g.ActiveFilePath()
		g.OpenPluginTab(assemblyTab, i18n.Text("debug.assemblyView"), pane)
	}
}

func (a *App) assemblyPanes() []*ui.DisassemblyPane {
	var panes []*ui.DisassemblyPane
	for _, g := range a.editorGroups() {
		if pane := g.SplitDisassemblyPane(); pane != nil {
			panes = append(panes, pane)
		}
		for i := range g.TabCount() {
			if pane, ok := g.TabContent(i).(*ui.DisassemblyPane); ok {
				panes = append(panes, pane)
			}
		}
	}
	return panes
}

func (a *App) showNoDisassembly() {
	for _, pane := range a.assemblyPanes() {
		pane.SetInstructions([]string{i18n.Text("debug.noInstructions")}, -1)
	}
}

type disassemblyResult struct {
	Instructions []struct{ Address, Instruction, PresentationHint string }
}

func (a *App) refreshDisassembly() {
	if r := a.activeDebugPeer(); r != nil && r.stepping {
		return
	}
	if !a.canDisassemble() {
		a.showNoDisassembly()
		return
	}
	panes := a.assemblyPanes()
	if len(panes) == 0 {
		return
	}
	rows := 24
	for _, g := range a.editorGroups() {
		rows = max(rows, g.ContentRect().H)
	}
	a.fetchDisassembly(rows, rows/3)
}

func (a *App) fetchDisassembly(rows, before int) {
	ref := a.selectedDebugFrame().InstructionPointerReference
	args := map[string]any{"memoryReference": ref, "instructionOffset": -before, "instructionCount": rows + before, "resolveSymbols": true}
	debugQueryResult(a, a.activeDebugPeer(), "disassemble", args, func(result disassemblyResult, err error) {
		panes := a.assemblyPanes()
		if len(panes) == 0 {
			return
		}
		if before > 0 && (err != nil || len(result.Instructions) <= before || result.Instructions[before].PresentationHint == "invalid") {
			a.fetchDisassembly(rows, 0)
			return
		}
		if err != nil {
			a.StatusError(err.Error())
			a.showNoDisassembly()
			return
		}
		var lines []string
		current := -1
		for i, ins := range result.Instructions {
			if ins.Instruction == "" || ins.PresentationHint == "invalid" {
				continue
			}
			if i == before {
				current = len(lines)
			}
			lines = append(lines, ins.Address+"  "+ins.Instruction)
		}
		if len(lines) == 0 {
			a.showNoDisassembly()
			return
		}
		for _, pane := range panes {
			pane.SetInstructions(lines, current)
		}
	})
}
