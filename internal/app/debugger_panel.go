package app

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

type debugFrame struct {
	InstructionPointerReference string
	ID, Line                    int
	Name                        string
	Source                      struct{ Path string }
}
type debugChildCounts struct{ NamedVariables, IndexedVariables int }

type debugVariable struct {
	debugChildCounts
	Name, Value, Type, EvaluateName string
	VariablesReference              int
}
type debugInspection struct {
	frameID               int
	frames                []debugFrame
	scopes                []*widgets.TreeNode
	registers, flagScopes []*widgets.TreeNode
	registerBaseline      map[string]string
	registerContext       struct {
		peer          *debugRun
		thread, depth int
		frame, file   string
	}
	pages        map[*widgets.TreeNode]debugVariablePage
	summaryFlags map[*widgets.TreeNode][]*widgets.TreeNode
	loading      map[*widgets.TreeNode]bool
	values       map[*widgets.TreeNode]debugVariable
}

type debugSidebar struct {
	debugInspection
	watch       debugWatchSection
	collapsible []*debugSidebarSection
	evaluation  *debugExpressionTree
	stale       bool

	variables, stack, points *widgets.TreeWidget
	variablesSection         *widgets.VStackWidget
	variablesHeading         *widgets.LabelWidget
	inspectionTabs           *widgets.TabsWidget
	flagsLayout              *widgets.WrapStackWidget
	flagsScroll              *widgets.ScrollViewWidget
	inspectionTab            string
	toolbar                  *widgets.HStackWidget
	adapter                  *ui.WidgetAdapter
	idle                     debugIdleAction
	controls                 debugControlState
	threadNodes              map[*widgets.TreeNode]int
	frameNodes               map[*widgets.TreeNode]debugFrame
	breakNodes               map[*widgets.TreeNode]debugLocation
	epoch                    uint64
	copyRequest              uint64
}
type debugLocation struct {
	path string
	line int
}

func (a *App) ensureDebugPanel() {
	a.restoreDebuggerWorkspace()
	p := &a.debugger.panel
	if p.adapter != nil {
		return
	}
	a.wireDebuggerGutter(a.EditorGroup)
	config := widgets.TreeConfig{Indent: 2, OnExpand: a.expandDebugNode, OnCommand: func(cmd string, n *widgets.TreeNode) {
		if cmd != "activate" {
			return
		}
		if tid, ok := p.threadNodes[n]; ok {
			a.selectDebugThread(tid)
			return
		}
		if f, ok := p.frameNodes[n]; ok && !p.stale && a.activeDebugPeer() != nil && !a.activeDebugPeer().stepping {
			next := p.debugInspection
			a.beginDebugInspection()
			a.loadDebugFrame(a.activeDebugPeer(), &next, f)
		}
		if b, ok := p.breakNodes[n]; ok {
			a.revealDebugLocation(b.path, b.line)
		}
	}}
	p.variables = widgets.NewTreeWidget(config)
	p.variables.Config.OnCommand = func(cmd string, n *widgets.TreeNode) {
		if cmd == "activate" {
			a.loadMoreDebugVariables(&p.debugInspection, n, a.refreshDebugInspectionTabs)
		}
	}
	p.variables.Config.PlainBadges = true
	p.variables.Config.OnMenu = a.showDebugVariableMenu
	p.stack = widgets.NewTreeWidget(config)
	p.points = widgets.NewTreeWidget(config)

	more := widgets.NewDropdownWidget(widgets.DropdownConfig{
		Entries: []widgets.MenuEntry{{Label: i18n.Text("debug.clearBreakpoints"), Command: "debug.clearBreakpoints"}},
		OnMenu: func(entries []widgets.MenuEntry, x, y int) {
			a.showWidgetMenu(entries, x, y, func(cmd string) {
				a.Reg.ExecuteWithSource(cmd, command.ExecutionSourceMenu)
			})
		},
	})

	p.toolbar = widgets.NewHStackWidget()
	p.toolbar.Box.PaddingLeft, p.toolbar.Box.PaddingRight = 1, 1
	p.toolbar.FixedHeight = 1
	p.toolbar.Gap = 1
	p.variablesHeading = debugHeading(i18n.Text("debug.variables"))
	p.variablesSection = widgets.NewVStackWidget(p.variablesHeading, widgets.NewDividerWidget(widgets.DividerConfig{}), p.variables)
	a.initDebugInspectionTabs()
	withWatch := a.initDebugWatch(p.variablesSection)
	stack := a.debugSectionSplit(withWatch, i18n.Text("debug.stack"), p.stack, nil, 1.0/3, 4)
	points := a.debugSectionSplit(stack.split, i18n.Text("debug.breakpoints"), p.points, more, 0.25, 6)
	a.refreshDebugConfiguration()
	p.adapter = ui.NewWidgetAdapter(widgets.NewVStackWidget(p.toolbar, widgets.NewDividerWidget(widgets.DividerConfig{}), points.split))
	a.Sidebar.AddPanel("debug", i18n.Text("debug.panel"), p.adapter)
	a.restoreDebugWatches()
	a.refreshDebugPanel()
}

func debugHeading(text string) *widgets.LabelWidget {
	label := widgets.NewLabelWidget(widgets.LabelConfig{Text: text, Style: term.StyleHoverBold})
	label.Box.PaddingLeft = 1
	return label
}

type debugControlState struct {
	active, paused, ready, fileReady, attached bool
	idle                                       debugIdleAction
}

func (a *App) refreshDebugControls() {
	p := &a.debugger.panel
	if p.toolbar == nil {
		return
	}
	state := debugControlState{idle: p.idle}
	if r := a.activeDebugPeer(); r != nil {
		state = debugControlState{active: true, attached: a.debugger.run.attached, paused: r.thread != nil, ready: r.session != nil && !r.busy && !a.debugger.run.restarting}
	} else {
		_, state.fileReady = a.currentFileDebugTarget()
	}
	if p.controls == state && len(p.toolbar.Children) > 0 {
		return
	}
	if a.hover.button != nil {
		a.DismissHover()
	}
	p.controls = state
	p.toolbar.Children = nil
	button := func(id, label string, icon icons.Name, enabled bool) {
		b := widgets.NewButtonWidget(widgets.ButtonConfig{Label: label, Icon: icon, Command: id, Variant: widgets.ButtonFilled, OnCommand: func(cmd string) { a.Reg.Execute(cmd) }})
		b.Disabled = !enabled
		p.toolbar.Children = append(p.toolbar.Children, b)
	}
	if !state.active {
		button(p.idle.command, p.idle.button, "", true)
		p.toolbar.Children = append(p.toolbar.Children, widgets.NewBoxWidget(widgets.BoxModel{}))
		button("debug.file", i18n.Text("debug.file"), "", state.fileReady)
	} else {
		button("debug.stepOver", i18n.Text("debug.stepOverButton"), icons.DebugStepOver, state.ready && state.paused)
		button("debug.stepIn", i18n.Text("debug.stepInButton"), icons.DebugStepIn, state.ready && state.paused)
		button("debug.stepOut", i18n.Text("debug.stepOutButton"), icons.DebugStepOut, state.ready && state.paused)
		p.toolbar.Children = append(p.toolbar.Children, widgets.NewBoxWidget(widgets.BoxModel{}))
		if state.paused {
			button("debug.continue", i18n.Text("debug.continueButton"), icons.DebugContinue, state.ready)
		} else {
			button("debug.pause", i18n.Text("debug.pauseButton"), icons.DebugPause, state.ready)
		}
		if state.attached {
			button("debug.detach", i18n.Text("debug.detachButton"), icons.DebugDetach, true)
		} else {
			button("debug.stop", i18n.Text("debug.stopButton"), icons.DebugStop, true)
		}
	}
	if p.adapter != nil {
		p.adapter.RebuildFocus()
	}
}

func (a *App) refreshDebugPanel() {
	p := &a.debugger.panel
	if p.adapter == nil {
		return
	}
	a.refreshDebugControls()
	var stack []*widgets.TreeNode
	if exception := a.activeDebugPeer().currentException(); exception != nil {
		stack = append(stack, &widgets.TreeNode{ID: "exception", Label: exception.label(), Heading: true})
	}
	p.frameNodes = make(map[*widgets.TreeNode]debugFrame)
	frames := &stack
	p.threadNodes = make(map[*widgets.TreeNode]int)
	if r := a.activeDebugPeer(); r != nil && r.thread != nil && len(r.threads) > 1 {
		for _, t := range r.threads {
			node := &widgets.TreeNode{ID: fmt.Sprintf("thread:%d", t.ID), Label: t.Name, Expanded: t.ID == *r.thread}
			stack = append(stack, node)
			p.threadNodes[node] = t.ID
			if node.Expanded {
				frames = &node.Children
			}
		}
	}
	for _, f := range p.frames {
		node := &widgets.TreeNode{ID: fmt.Sprintf("frame:%d", f.ID), Label: f.Name + "  " + filepath.Base(f.Source.Path) + ":" + strconv.Itoa(f.Line)}
		*frames = append(*frames, node)
		p.frameNodes[node] = f
	}
	var points []*widgets.TreeNode
	p.breakNodes = make(map[*widgets.TreeNode]debugLocation)
	for _, path := range slices.Sorted(maps.Keys(a.debugger.points)) {
		index := 0
		for line, pt := range a.debugger.points[path].each() {
			label := fmt.Sprintf("%s:%d", filepath.Base(path), line)
			b := a.bindingFor(path, pt)
			switch {
			case pt.confirm:
				label += "  " + i18n.Text("debug.confirmLine")
			case a.debugger.edited[path] && pt.runtimeLine == 0:
				label += "  " + i18n.Text("debug.editedSource")
			default:
				if b.Line > 0 && (b.Line != pt.runtimeLine || b.Source.Path != "" && b.Source.Path != path) {
					dest := b.Source.Path
					if dest == "" {
						dest = path
					}
					label += fmt.Sprintf(" %c %s:%d", icons.Rune(icons.ArrowRight), filepath.Base(dest), b.Line)
				}
				if b.Message != "" {
					label += "  " + b.Message
				}
			}
			n := &widgets.TreeNode{ID: fmt.Sprintf("%s:%d:%d", path, line, index), Label: label, IconName: a.breakpointIcon(path, pt), IconStyle: term.StyleDebugBreakpoint, SelectedIconStyle: term.StyleDebugBreakpoint}
			index++
			points = append(points, n)
			p.breakNodes[n] = debugLocation{path, line}
		}
	}
	p.points.SetItems(points)
	a.refreshDebugInspectionTabs()
	p.stack.SetItems(stack)
}

func (a *App) beginDebugInspection() {
	p := &a.debugger.panel
	a.dismissDebugHover()
	for _, pane := range a.assemblyPanes() {
		pane.ClearInstructionPointer()
	}
	if p.evaluation != nil {
		p.evaluation.reset()
	}
	p.epoch++
	clear(p.loading)
	p.stale = true
}

func (a *App) publishDebugInspection(next *debugInspection) {
	p := &a.debugger.panel
	p.debugInspection = *next
	p.stale = false
	a.refreshDebugWatches()
	a.restoreDebugView()
	a.refreshDisassembly()
	a.refreshDebugPanel()
	if p.stack != nil && len(next.frames) > 0 {
		p.stack.SelectByID(fmt.Sprintf("frame:%d", next.frameID))
	}
}

func (a *App) clearDebugInspection() {
	a.beginDebugInspection()
	a.debugger.file = ""
	a.publishDebugInspection(&debugInspection{})
}

func (a *App) debugResumed(r *debugRun) {
	r.thread = nil
	if a.selectPausedPeer() {
		return
	}
	if r.stepping {
		a.beginDebugInspection()
		a.debugger.file = ""
		a.refreshDebugControls()
		return
	}
	a.clearDebugInspection()
}

// DAP frame and variable references expire as soon as execution resumes.
func debugQuery[T any](a *App, r *debugRun, method string, args any, apply func(T, error)) {
	debugQueryResult(a, r, method, args, func(result T, err error) {
		if err != nil {
			a.StatusError(err.Error())
		}
		apply(result, err)
	})
}

func debugQueryResult[T any](a *App, r *debugRun, method string, args any, apply func(T, error)) {
	epoch := a.debugger.panel.epoch
	post := a.tasks.post
	go func() {
		ctx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
		defer cancel()
		var result T
		err := r.session.Call(ctx, method, args, &result)
		_ = post(func() {
			if a.activeDebugPeer() != r || a.debugger.panel.epoch != epoch || r.ctx.Err() != nil {
				return
			}
			apply(result, err)
		})
	}()
}
func (a *App) loadDebugFrame(r *debugRun, next *debugInspection, f debugFrame) {
	next.frameID = f.ID
	previous := &a.debugger.panel.debugInspection
	next.registerContext.peer = r
	for i, frame := range next.frames {
		if frame.ID == f.ID {
			next.registerContext.depth = len(next.frames) - i
			break
		}
	}
	next.registerContext.frame = f.Name
	next.registerContext.file = f.Source.Path
	if r.thread != nil {
		next.registerContext.thread = *r.thread
	}
	next.registerBaseline = nil
	if previous.registerContext == next.registerContext {
		next.registerBaseline = previous.registerSnapshot()
	}
	next.summaryFlags = make(map[*widgets.TreeNode][]*widgets.TreeNode)
	next.loading = make(map[*widgets.TreeNode]bool)
	next.pages = make(map[*widgets.TreeNode]debugVariablePage)
	a.debugger.file, a.debugger.line = f.Source.Path, f.Line
	a.updateDebugExecutionLine(f.Source.Path)
	a.showDebugFrameSource(f)
	expanded := make(map[string]bool)
	for n := range a.debugger.panel.values {
		if n.Expandable {
			expanded[n.ID] = n.Expanded
		}
	}
	next.scopes = nil
	next.registers = nil
	next.flagScopes = nil
	next.values = make(map[*widgets.TreeNode]debugVariable)
	debugQuery(a, r, "scopes", map[string]int{"frameId": f.ID}, func(result struct {
		Scopes []struct {
			debugChildCounts
			Name               string
			VariablesReference int
			Expensive          bool
			PresentationHint   string
		}
	}, _ error) {
		// Count the scopes response as pending until every visible child request is scheduled.
		pending := 1
		done := func() {
			pending--
			if pending == 0 {
				a.publishDebugInspection(next)
				a.loadDebugRegisters(r, next, expanded)
			}
		}
		var loadExpanded func(*widgets.TreeNode)
		loadExpanded = func(n *widgets.TreeNode) {
			if wasOpen, ok := expanded[n.ID]; ok {
				n.Expanded = wasOpen
			}
			if !n.Expandable || !n.Expanded {
				return
			}
			pending++
			a.loadDebugVariables(r, next, n, false, func() {
				for _, child := range n.Children {
					loadExpanded(child)
				}
				done()
			})
		}
		for _, scope := range result.Scopes {
			n := &widgets.TreeNode{ID: "scope:" + strconv.Quote(scope.Name), Label: scope.Name, Expandable: scope.VariablesReference != 0, Expanded: !scope.Expensive}
			next.values[n] = debugVariable{VariablesReference: scope.VariablesReference, debugChildCounts: scope.debugChildCounts}
			switch {
			case scope.PresentationHint == "registers" || strings.EqualFold(scope.Name, "Registers"):
				next.registers = append(next.registers, n)
				n.Expanded = true
			case strings.EqualFold(scope.Name, "Flags") && scope.PresentationHint != "locals":
				next.flagScopes = append(next.flagScopes, n)
				n.Expanded = true
			default:
				next.scopes = append(next.scopes, n)
				loadExpanded(n)
			}
		}
		done()
	})
}

func (a *App) expandDebugNode(n *widgets.TreeNode) {
	p := &a.debugger.panel
	r := a.activeDebugPeer()
	if p.stale || r == nil || r.thread == nil || r.stepping {
		return
	}
	if p.values[n].VariablesReference != 0 && len(n.Children) == 0 && !p.loading[n] {
		a.loadDebugVariables(r, &p.debugInspection, n, len(p.registers) > 0 && p.inspectionTabs.ActiveID() == "registers", a.refreshDebugInspectionTabs)
	}
}

func (a *App) focusedDebugTerminal() bool {
	if tw := a.focusedTerminalWidget(); tw != nil && a.debugger.run != nil {
		return slices.Contains(a.debugger.run.terminalIDs, tw.ID)
	}
	return false
}

func (a *App) revealDebugLocation(path string, line int) {
	if a.Root.HasModalOverlay() {
		return
	}
	defer a.beginEditorJump()()
	focus := a.Root.Focused
	follow := focus == a.EditorGroup || focus == a.debugger.panel.adapter || a.focusedDebugTerminal()
	if a.EditorGroup.ActiveFilePath() != path {
		for _, g := range a.editorGroups() {
			if g.BufferForPath(path) != nil {
				a.activateEditorGroup(g)
				g.SwitchToTabByPath(path)
				break
			}
		}
	}
	if a.EditorGroup.ActiveFilePath() != path {
		if err := a.EditorGroup.OpenFile(path); err != nil {
			return
		}
	}
	a.EditorGroup.GoToLine(line)
	if follow {
		a.Root.SetFocus(a.EditorGroup)
	} else if focus != nil && a.Root.Focused != focus {
		a.Root.SetFocus(focus)
	}
}

func (a *App) showDebugVariableMenu(_ []widgets.MenuEntry, n *widgets.TreeNode, x, y int) {
	p := &a.debugger.panel
	peer, epoch := a.activeDebugPeer(), p.epoch
	v, ok := p.values[n]
	if p.stale || !ok || slices.Contains(p.scopes, n) || slices.Contains(p.registers, n) || slices.Contains(p.flagScopes, n) {
		return
	}
	entries := []widgets.MenuEntry{
		{Label: i18n.Text("debug.copyKey"), Command: "copyKey"},
		{Label: i18n.Text("debug.copyValue"), Command: "copyValue"},
	}
	expr := v.EvaluateName
	if expr == "" {
		for _, scope := range p.scopes {
			if slices.Contains(scope.Children, n) {
				expr = v.Name
				break
			}
		}
	}
	if expr != "" {
		entries = append(entries, widgets.MenuEntry{Label: i18n.Text("debug.addToWatch"), Command: "watch"})
	}
	a.showWidgetMenu(entries, x, y, func(command string) {
		switch command {
		case "watch":
			a.changeDebugWatch("", expr)
		case "copyKey":
			clipboard.Set(v.Name)
		case "copyValue":
			if a.activeDebugPeer() != peer || p.epoch != epoch {
				return
			}
			a.copyDebugValue(v)
		}
	})
}

func (a *App) selectDebugThread(tid int) {
	r := a.activeDebugPeer()
	if a.debugger.panel.stale || r == nil || r.thread == nil || r.busy || r.stepping || *r.thread == tid {
		return
	}
	generation := r.generation
	previous := a.debugger.panel.debugInspection
	a.beginDebugInspection()
	debugQuery(a, r, "stackTrace", map[string]int{"threadId": tid, "levels": 50}, func(result struct{ StackFrames []debugFrame }, err error) {
		if r.generation != generation || r.busy || r.stepping {
			return
		}
		if err != nil {
			a.publishDebugInspection(&previous)
			return
		}
		for i := range result.StackFrames {
			p := result.StackFrames[i].Source.Path
			if p != "" && !filepath.IsAbs(p) {
				result.StackFrames[i].Source.Path = filepath.Join(r.folder, p)
			}
		}
		r.frames = result.StackFrames
		a.presentDebugStop(r, tid, r.frames, false)
	})
}

func (a *App) showDebugStop(r *debugRun, tid int, frames []debugFrame) {
	a.presentDebugStop(r, tid, frames, !r.stepping)
}

func (a *App) presentDebugStop(r *debugRun, tid int, frames []debugFrame, announce bool) {
	r.generation++
	r.busy = false
	r.stepping = false
	r.thread = &tid
	r.lastThread = &tid
	a.beginDebugInspection()
	a.refreshDebugControls()
	exception := r.currentException()
	if exception != nil {
		a.notifyDebugException(exception, frames)
		a.loadDebugException(r, tid, exception)
	}
	next := &debugInspection{frames: frames}
	if len(frames) == 0 {
		a.debugger.file = ""
		a.publishDebugInspection(next)
		return
	}
	f := frames[0]
	a.debugger.file, a.debugger.line = f.Source.Path, f.Line
	a.updateDebugExecutionLine(f.Source.Path)
	if announce && exception == nil && f.Source.Path != "" && f.Line > 0 {
		a.StatusNotify(i18n.Format("debug.stoppedAt", i18n.Args{"file": filepath.Base(f.Source.Path), "line": f.Line}))
	}
	a.loadDebugFrame(r, next, f)
}

func (a *App) toggleDebugToolbar() {
	r := a.debugger.run
	if r == nil || a.Root.DebugToolbar != nil {
		a.Root.DebugToolbar = nil
		return
	}
	a.Root.DebugToolbar = &ui.DebugToolbar{
		Corner:       a.debugger.toolbarCorner,
		EditorBounds: func() ui.Rect { return a.EditorGroup.ContentRect() },
		Borders:      a.Borders,
		Attached:     r.attached,
		CanStep: func() bool {
			peer := a.activeDebugPeer()
			return !r.restarting && peer != nil && peer.session != nil && peer.thread != nil && !peer.busy && !peer.stepping
		},
		OnCommand: func(cmd string) { a.Reg.Execute(cmd) },
		OnMenu:    a.showDebugToolbarDropdown,
		ViewLabel: a.debugViewLabel, OnViewMenu: a.showDebugViewMenu,
	}
}

type toolbarPosition struct {
	corner               ui.ToolbarCorner
	dock, setting, label string
}

func toolbarPositions() []toolbarPosition {
	return []toolbarPosition{
		{ui.ToolbarTopLeft, "dockTopLeft", "top-left", i18n.Text("debug.dockTopLeft")},
		{ui.ToolbarTopRight, "dockTopRight", "top-right", i18n.Text("debug.dockTopRight")},
		{ui.ToolbarBottomLeft, "dockBottomLeft", "bottom-left", i18n.Text("debug.dockBottomLeft")},
		{ui.ToolbarBottomRight, "dockBottomRight", "bottom-right", i18n.Text("debug.dockBottomRight")},
	}
}

func (a *App) debugToolbarMenu() []ui.ContextMenuItem {
	label := i18n.Text("debug.showToolbar")
	if a.Root.DebugToolbar != nil {
		label = i18n.Text("debug.hideToolbar")
	}
	return []ui.ContextMenuItem{
		a.debugRestartMenuItem(),
		{Label: label, Command: "debug.toggleToolbar", Disabled: a.debugger.run == nil},
		{Label: i18n.Text("debug.toolbarPosition"), Submenu: a.debugToolbarPositionItems()},
		{Label: i18n.Text("debug.sidebarView"), Submenu: a.debugViewItems()},
	}
}

func (a *App) debugToolbarPositionItems() []ui.ContextMenuItem {
	var positions []ui.ContextMenuItem
	for _, pos := range toolbarPositions() {
		positions = append(positions, ui.ContextMenuItem{Label: pos.label, Command: "debug." + pos.dock, Checked: menuChecked(pos.corner == a.debugger.toolbarCorner)})
	}
	return positions
}

func (a *App) showDebugToolbarDropdown(x, y int) {
	viewLabel := i18n.Text("debug.hideView")
	if a.State.DebugToolbarViewHidden {
		viewLabel = i18n.Text("debug.showView")
	}
	items := append([]ui.ContextMenuItem{a.debugRestartMenuItem(), ui.MenuSep()}, a.debugToolbarPositionItems()...)
	items = append(items, ui.MenuSep(),
		ui.ContextMenuItem{Label: viewLabel, Command: "debug.toggleToolbarView"},
		ui.ContextMenuItem{Label: i18n.Text("debug.toolbarHidden"), Command: "debug.toggleToolbar"},
	)
	openContextMenu(a, items, x, y)
}

func (a *App) copyDebugValue(v debugVariable) {
	a.debugger.panel.copyRequest++
	request, version := a.debugger.panel.copyRequest, clipboard.Version()
	r := a.debugExpressionPeer()
	if r == nil || !r.clipboardContext || v.EvaluateName == "" {
		clipboard.Set(v.Value)
		return
	}
	args := map[string]any{"expression": v.EvaluateName, "frameId": a.debugger.panel.frameID, "context": "clipboard"}
	debugQueryResult(a, r, "evaluate", args, func(reply struct{ Result string }, err error) {
		if a.debugger.panel.copyRequest != request || clipboard.Version() != version {
			return
		}
		value := v.Value
		if err == nil {
			value = reply.Result
		}
		clipboard.Set(value)
	})
}
