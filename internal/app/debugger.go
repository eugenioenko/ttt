package app

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/command"
	"github.com/eugenioenko/ttt/internal/core/buffer"
	"github.com/eugenioenko/ttt/internal/dap"
	"github.com/eugenioenko/ttt/internal/dap/providers"
	"github.com/eugenioenko/ttt/internal/highlight"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"
)

type debuggerState struct {
	assemblyFraction       float64
	toolbarCorner          ui.ToolbarCorner
	lastFolder, lastTarget string
	picker                 *asynctask.Task[[]dap.Process]
	panel                  debugSidebar
	points                 map[string]debugPoints
	sources                map[string]debugSourceVersion
	runtimeEdits           map[string][]buffer.Change
	closedSources          map[string]os.FileInfo
	edited                 map[string]bool
	workspaceKey           string
	run                    *debugRun
	selected               *debugRun
	peers                  []*debugRun
	file                   string
	line                   int
	displayLine            int
}

func registerDebuggerCommands(a *App) {
	a.registerDebugViews()
	a.Reg.Register(command.Command{ID: "debug.evaluate", Title: i18n.Text("debug.evaluateExpression"), Handler: a.evaluateDebugExpression})
	a.Reg.Register(command.Command{ID: "debug.addWatch", Title: i18n.Text("debug.addWatch"), Handler: a.promptDebugWatch})
	a.Reg.Register(command.Command{ID: "debug.toggleToolbarView", Title: i18n.Text("debug.view"), PaletteHidden: true, Handler: a.toggleDebugToolbarView})
	for _, pos := range toolbarPositions() {
		a.Reg.Register(command.Command{ID: "debug." + pos.dock, Title: pos.label, PaletteHidden: true, Handler: func() {
			a.debugger.toolbarCorner = pos.corner
			if bar := a.Root.DebugToolbar; bar != nil {
				bar.Corner = pos.corner
			}
		}})
	}
	a.Reg.Register(command.Command{ID: "debug.toggleToolbar", Title: i18n.Text("debug.toggleToolbar"), Handler: a.toggleDebugToolbar})
	a.Reg.Register(command.Command{ID: "debug.pause", Title: i18n.Text("debug.pause"), Handler: a.DebugPause})
	a.Reg.Register(command.Command{ID: "debug.continue", Title: i18n.Text("debug.continue"), Handler: a.DebugContinue})
	a.Reg.Register(command.Command{ID: "debug.stepOver", Title: i18n.Text("debug.stepOver"), Handler: a.DebugStepOver})
	a.Reg.Register(command.Command{ID: "debug.stepIn", Title: i18n.Text("debug.stepIn"), Handler: a.DebugStepIn})
	a.Reg.Register(command.Command{ID: "debug.stepOut", Title: i18n.Text("debug.stepOut"), Handler: a.DebugStepOut})
	a.Reg.Register(command.Command{ID: "debug.file", Title: i18n.Text("debug.file"), Handler: a.debugFile})
	a.Reg.Register(command.Command{ID: "debug.clearBreakpoints", Title: i18n.Text("debug.clearBreakpoints"), Handler: a.clearDebugBreakpoints})
	a.Reg.Register(command.Command{ID: "sidebar.debug", Title: i18n.Text("command.showDebug"), Handler: func() { a.ShowPanel("debug", a.debugger.panel.adapter) }})
	a.Reg.Register(command.Command{ID: "debug.configure", Title: i18n.Text("debug.createConfiguration"), Handler: a.configureDebugger})

	a.Reg.Register(command.Command{ID: "debug.startOrContinue", Title: i18n.Text("debug.startOrContinue"), Handler: a.startOrContinueDebugging})
	a.Reg.Register(command.Command{ID: "debug.start", Title: i18n.Text("debug.start"), Handler: a.StartDebugging})
	a.Reg.Register(command.Command{ID: "debug.detach", Title: i18n.Text("debug.detach"), Handler: a.DetachDebugger})
	a.Reg.Register(command.Command{ID: "debug.restart", Title: i18n.Text("debug.restart"), Handler: a.restartDebugging})
	a.Reg.Register(command.Command{ID: "debug.stop", Title: i18n.Text("debug.stop"), Handler: a.StopDebugging})
	a.Reg.Register(command.Command{ID: "debug.toggleBreakpoint", Title: i18n.Text("debug.toggleBreakpoint"), Handler: a.ToggleDebugBreakpoint})
}

func (a *App) wireDebuggerGutter(g *ui.EditorGroupWidget) {
	g.OnFileTabClose = a.rememberClosedDebugSource
	g.OnGutterClick = func(path string, line int) bool {
		plugin := a.PluginManager != nil && a.PluginManager.HasEventListeners("gutter.click")
		if (!plugin || a.debugger.run != nil || a.Sidebar.Visible && a.Sidebar.ActivePanel == "debug") && a.toggleEditorBreakpoint(g, line+1) {
			return true
		}
		if plugin {
			a.PluginManager.DispatchEvent("gutter.click", path, line+1)
		}
		return plugin
	}
	g.Editor.BookmarkOverlay = func(line int) (ui.Bookmark, bool) {
		path := g.ActiveFilePath()
		if path != "" && path == a.debugger.file && line+1 == a.debugger.displayLine {
			return ui.Bookmark{Icon: icons.Rune(icons.DebugExecution), Style: term.StyleDebugExecution}, true
		}
		if pt := a.debugger.points[path].at(line + 1); pt != nil {
			return ui.Bookmark{Icon: icons.Rune(a.breakpointIcon(path, pt)), Style: term.StyleDebugBreakpoint}, true
		}
		return ui.Bookmark{}, false
	}
}

func (a *App) ToggleDebugBreakpoint() {
	g := a.EditorGroup
	a.toggleEditorBreakpoint(g, g.Editor.Cursor.Line+1)
}
func (a *App) toggleEditorBreakpoint(g *ui.EditorGroupWidget, line int) bool {
	path := g.ActiveFilePath()
	buf := g.ActiveBuffer()
	if buf == nil || g.IsActiveVirtual() || g.ActiveDiffWidget() != nil || !filepath.IsAbs(path) || line < 1 || line > len(buf.Lines) {
		return false
	}
	lang := highlight.DetectLanguageID(path, buf.Lines)
	for _, adapter := range a.Settings.Debug.Adapters {
		if !slices.Contains(adapter.Languages, lang) {
			continue
		}
		a.updateDebugSource(path, buf)
		if a.debugger.points == nil {
			a.debugger.points = make(map[string]debugPoints)
		}
		points := a.debugger.points[path]
		if points == nil {
			points = make(debugPoints)
			a.debugger.points[path] = points
		}
		if p := points.at(line); p != nil && !p.confirm {
			delete(points, line)
		} else {
			runtime := line
			if a.debugger.edited[path] {
				runtime = 0
			}
			points[line] = []*debugBreakpoint{{savedLine: a.debugSavedLine(path, line), runtimeLine: runtime}}
		}
		if len(points) == 0 {
			delete(a.debugger.points, path)
		}
		a.persistBreakpoints()

		if r := a.debugger.run; r != nil {
			a.queueDebugPoints(r)
		}
		a.refreshDebugPanel()
		return true
	}
	return false
}

func (a *App) queueDebugPoints(r *debugRun) {
	points := make(map[string][]int)
	for path, lines := range a.debugger.points {
		owner := a.Workspace.FolderForFile(path)
		if path != r.file && (owner == nil || owner.Path != r.folder) {
			continue
		}
		lang := highlight.DetectLanguageID(path, nil)
		for _, g := range a.editorGroups() {
			if b := g.BufferForPath(path); b != nil {
				lang = highlight.DetectLanguageID(path, b.Lines)
				break
			}
		}
		if slices.Contains(r.languages, lang) {
			for line, p := range lines.each() {
				if a.debugger.edited[path] {
					line = p.runtimeLine
				}
				if line > 0 && !p.confirm {
					points[path] = append(points[path], line)
				}
			}
			slices.Sort(points[path])
			points[path] = slices.Compact(points[path])
		}
	}
	for _, peer := range append([]*debugRun{r}, a.debugger.peers...) {
		offerDebugPoints(peer, points)
	}
}
func offerDebugPoints(r *debugRun, points map[string][]int) {
	select {
	case <-r.points:
	default:
	}
	r.points <- points
}

func (a *App) StopDebugging() {
	if a.debugger.picker != nil {
		a.debugger.picker.Stop()
	}
	if r := a.debugger.run; r != nil {
		a.dismissDebugHover()
		r.relaunch = false
		r.cancel()
	}
}
func (a *App) DetachDebugger() {
	if r := a.debugger.run; r != nil && r.attached {
		a.dismissDebugHover()
		r.relaunch = false
		r.cancel()
	}
}
func (a *App) startOrContinueDebugging() {
	if a.debugger.run == nil {
		a.StartDebugging()
		return
	}
	a.DebugContinue()
}

func (a *App) StartDebugging() {
	if a.debugger.run != nil || a.Root.HasModalOverlay() {
		return
	}
	if a.debugger.picker != nil {
		a.debugger.picker.Stop()
	}
	for _, g := range a.editorGroups() {
		for _, folder := range a.Workspace.Folders {
			for _, dir := range []string{".ttt", ".vscode"} {
				path := filepath.Join(folder.Path, dir, "launch.json")
				if g.IsDirtyPath(path) {
					a.activateEditorGroup(g)
					g.SwitchToTabByPath(path)
					a.saveFile(a.StartDebugging)
					return
				}
			}
		}
	}

	var targets []dap.Target
	for _, folder := range a.Workspace.Folders {
		list, err := dap.LoadTargets(folder.Path)
		if err != nil {
			a.StatusError(err.Error())
			return
		}
		targets = append(targets, list...)
	}
	switch len(targets) {
	case 0:
		a.StatusError(i18n.Text("debug.noTargets"))
	case 1:
		a.prepareDebugTarget(targets[0])
	default:
		selected := ""
		items := make([]widgets.SelectItem, 0, len(targets))
		for i, t := range targets {
			if t.Folder == a.debugger.lastFolder && t.Name == a.debugger.lastTarget {
				selected = strconv.Itoa(i)
			}
			items = append(items, widgets.SelectItem{ID: strconv.Itoa(i), Label: t.Name + " (" + t.Folder + ")"})
		}
		a.showSelectDialog(i18n.Text("debug.start"), items, selected, func(id string) {
			i, err := strconv.Atoi(id)
			if err == nil && i >= 0 && i < len(targets) {
				a.prepareDebugTarget(targets[i])
			}
		}, nil)
	}
}

func (a *App) prepareDebugTarget(t dap.Target) {
	if a.debugger.run != nil || a.tasks.post == nil {
		return
	}
	adapter, err := dap.LookupAdapter(a.Settings.Debug.Adapters, t.Type)
	if err != nil {
		a.StatusError(err.Error())
		return
	}
	if t.Request == "attach" {
		for _, key := range []string{"pid", "processId"} {
			if t.Arguments[key] == "${command:pickProcess}" {
				if adapter.Provider == "generic" {
					if _, err := adapter.Arguments(t); err != nil {
						a.StatusError(err.Error())
						return
					}
				}
				a.pickDebugProcess(t, key)
				return
			}
		}
	}
	provider := providers.For(adapter)
	args, err := provider.Arguments(t)
	if err != nil {
		a.StatusError(err.Error())
		return
	}
	if a.saveDirtyDebugSource(t.Folder, t.File, func() { a.prepareDebugTarget(t) }) {
		return
	}
	if a.debugger.picker != nil {
		a.debugger.picker.Stop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &debugRun{target: t, ctx: ctx, cancel: cancel, attached: t.Request == "attach", folder: t.Folder, file: t.File, languages: adapter.Languages, points: make(chan map[string][]int, 1), closed: make(chan struct{})}
	for path, points := range a.debugger.points {
		a.checkDebugSource(path)
		for _, pt := range points.each() {
			pt.runtimeLine = pt.savedLine
		}
	}
	a.debugger.edited = make(map[string]bool)
	a.debugger.runtimeEdits = nil
	a.debugger.run = r
	a.debugger.lastFolder, a.debugger.lastTarget = t.Folder, t.Name
	a.toggleDebugToolbar()
	a.Sidebar.SetActivePanel("debug")
	a.ShowSidebar()
	a.refreshDebugPanel()
	a.queueDebugPoints(r)
	post := a.tasks.post
	// PostEvent can deliver concurrent posts out of order when the terminal queue fills.
	var queueMu sync.Mutex
	var pending []func()
	deliver := func(f func()) {
		queueMu.Lock()
		schedule := len(pending) == 0
		pending = append(pending, f)
		queueMu.Unlock()
		if schedule {
			_ = post(func() {
				queueMu.Lock()
				batch := pending
				pending = nil
				queueMu.Unlock()
				for _, apply := range batch {
					if a.debugger.run == r {
						apply()
					}
				}
			})
		}
	}

	go func() {
		defer close(r.closed)
		err := a.runDebugPeer(r, r, t, args, func(ctx context.Context, event func(dap.Event), options dap.SessionOptions) (*dap.Session, error) {
			return provider.Open(ctx, t, args, event, options)
		}, deliver, nil)

		canceled := ctx.Err() != nil
		cancel()
		deliver(func() {
			for _, g := range a.editorGroups() {
				a.closeGroupDisassembly(g)
			}
			a.debugger.assemblyFraction = 0
			a.closeDebugTerminals(r)
			a.Root.DebugToolbar = nil
			a.debugger.edited = nil
			a.debugger.runtimeEdits = nil
			a.debugger.run = nil
			a.debugger.selected = nil
			a.debugger.peers = nil
			a.debugger.file = ""
			a.debugger.line = 0
			a.clearDebugInspection()
			if r.relaunch && !a.tasks.closed {
				a.prepareDebugTarget(r.target)
			} else if err != nil && !canceled {
				a.StatusError(err.Error())
			} else {
				a.StatusNotify(i18n.Text("debug.ended"))
			}
		})
	}()
}

func (a *App) saveDirtyDebugSource(folder, file string, retry func()) bool {
	for _, g := range a.editorGroups() {
		for _, path := range g.OpenFilePaths() {
			owner := a.Workspace.FolderForFile(path)
			if (owner != nil && owner.Path == folder || path == file) && g.IsDirtyPath(path) {
				a.activateEditorGroup(g)
				g.SwitchToTabByPath(path)
				a.saveFile(retry)
				return true
			}
		}
	}
	return false
}

func (a *App) clearDebugBreakpoints() {
	clear(a.debugger.points)
	clear(a.debugger.closedSources)
	a.persistBreakpoints()
	if r := a.debugger.run; r != nil {
		a.queueDebugPoints(r)
	}
	a.refreshDebugPanel()
}

func (a *App) pickDebugProcess(t dap.Target, key string) {
	if a.debugger.picker == nil {
		a.debugger.picker = NewTask[[]dap.Process](a, asynctask.TaskOptions{})
	}
	a.debugger.picker.Schedule(func(ctx context.Context) ([]dap.Process, error) {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		return dap.Processes(ctx)
	}, func(processes []dap.Process, err error) {
		if a.debugger.run != nil || a.Root.HasModalOverlay() {
			return
		}
		if err != nil {
			a.StatusError(err.Error())
			return
		}
		items := make([]widgets.SelectItem, 0, len(processes))
		for _, p := range processes {
			id := strconv.Itoa(p.PID)
			items = append(items, widgets.SelectItem{ID: id, Label: id + "  " + p.Name})
		}
		a.ShowSelectDialog(i18n.Text("debug.pickProcess"), items, func(id string) {
			pid, err := strconv.Atoi(id)
			if err != nil {
				return
			}
			t.Arguments = maps.Clone(t.Arguments)
			t.Arguments[key] = pid
			a.prepareDebugTarget(t)
		}, nil)
	})
}
