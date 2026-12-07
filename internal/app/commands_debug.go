package app

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/command"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/view"
	"github.com/eugenioenko/ttt/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

func registerDebugCommands(app *App) {
	reg := app.Reg

	reg.Register(command.Command{
		ID:       "debug.commandFrequency.show",
		Title:    i18n.Text("command.debugShowCommandFrequency"),
		Keywords: []string{"debug", "command", "frequency", "usage"},
		Handler:  app.debugShowCommandFrequency,
	})

	reg.Register(command.Command{
		ID:       "debug.commandFrequency.reset",
		Title:    i18n.Text("command.debugResetCommandFrequency"),
		Keywords: []string{"debug", "command", "frequency", "reset"},
		Handler:  app.debugResetCommandFrequency,
	})

	reg.Register(command.Command{
		ID:       "debug.simulateClick",
		Title:    i18n.Text("command.debugSimulateClick"),
		Keywords: []string{"debug", "click", "mouse", "test"},
		Handler:  func() { app.debugSimulateClick() },
	})

	reg.Register(command.Command{
		ID:       "debug.runPlugin",
		Title:    i18n.Text("command.debugRunCurrentFileAsPlugin"),
		Keywords: []string{"debug", "plugin", "lua", "test", "run"},
		Handler:  func() { app.debugRunPlugin() },
	})

	reg.Register(command.Command{
		ID:       "debug.screenshot",
		Title:    i18n.Text("command.debugScreenshot"),
		Keywords: []string{"debug", "screenshot", "capture"},
		Handler:  func() { app.debugScreenshot() },
	})

	reg.Register(command.Command{
		ID:       "debug.dumpState",
		Title:    i18n.Text("command.debugDumpState"),
		Keywords: []string{"debug", "dump", "state", "json"},
		Handler:  func() { app.debugDumpState() },
	})

	reg.Register(command.Command{
		ID:       "debug.keyboardTester",
		Title:    i18n.Text("command.debugKeyboardTester"),
		Keywords: []string{"debug", "keyboard", "key", "tester", "input"},
		Handler:  func() { app.debugKeyboardTester() },
	})
}

func (a *App) debugSimulateClick() {
	submit := func(text string) {
		a.DismissDialog()
		parts := strings.Fields(text)
		if len(parts) < 2 {
			a.Status.SetNotification(i18n.Text("status.usageXY"), view.NotifyWarning, 3*time.Second)
			return
		}
		x, err1 := strconv.Atoi(parts[0])
		y, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil {
			a.Status.SetNotification(i18n.Text("status.invalidCoordinates"), view.NotifyWarning, 3*time.Second)
			return
		}
		go func() {
			_ = a.Screen.PostEvent(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
			time.Sleep(50 * time.Millisecond)
			_ = a.Screen.PostEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
		}()
	}

	input := widgets.NewInputWidget(widgets.InputConfig{
		Placeholder: "x y",
		OnSubmit:    submit,
	})

	dialog := widgets.NewDialogWidget(40)
	dialog.Title = i18n.Text("debug.simulateClick")
	dialog.Borders = *a.Borders
	dialog.Buttons = []widgets.DialogButton{
		{Label: i18n.Text("debug.click"), Handler: func() { submit(input.Text()) }},
	}
	dialog.OnDismiss = func() { a.DismissDialog() }
	dialog.SetContent(input)
	dialog.Build()

	adapter := ui.NewWidgetAdapter(dialog)
	a.ShowDialog(adapter)
}

func (a *App) registerDebugPlugin(p *plugin.Plugin) {
	if old := a.PluginManager.FindPlugin(p.Name); old != nil {
		a.ClearPluginSources(old.Name)
		a.RemovePluginPanels(old.Name)
	}
	a.PluginManager.RegisterDebugPlugin(p)
}

func (a *App) debugRunPlugin() {
	if a.PluginManager == nil || a.EditorGroup.Editor == nil {
		a.Status.SetNotification(i18n.Text("status.noActiveEditor"), view.NotifyWarning, 3*time.Second)
		return
	}

	source := strings.Join(a.EditorGroup.Editor.Buf.Lines, "\n")
	if strings.TrimSpace(source) == "" {
		a.Status.SetNotification(i18n.Text("status.bufferIsEmpty"), view.NotifyWarning, 3*time.Second)
		return
	}

	path := a.EditorGroup.ActiveFilePath()
	name := "debug-plugin"
	dir := "."
	if path != "" {
		parts := strings.Split(path, "/")
		name = strings.TrimSuffix(parts[len(parts)-1], ".lua")
		dir = filepath.Dir(path)
	}

	p := &plugin.Plugin{
		Name:    name,
		Dir:     dir,
		Enabled: true,
		Manifest: plugin.Manifest{
			Name:  name,
			Entry: "inline",
		},
		Granted: plugin.PermissionSet{
			PanelSidebar:      true,
			PanelBottom:       true,
			PanelDrawer:       true,
			PanelEditor:       true,
			Commands:          true,
			Keybindings:       true,
			EditorRead:        true,
			EditorWrite:       true,
			EditorDiagnostics: true,
			EditorBookmarks:   true,
			EditorDecorations: true,
			FileHandlers:      true,
			FsRead:            plugin.FsAccess{Paths: []string{plugin.FsAnyPath}},
			FsWrite:           plugin.FsAccess{Paths: []string{plugin.FsAnyPath}},
			SystemEnv:         true,
			NetworkHTTP:       plugin.NetworkHTTP{All: true},
			NetworkRPC:        plugin.NetworkRPC{All: true},
			EventsFile:        true,
			EventsEditor:      true,
			Storage:           true,
			ClipboardRead:     true,
			Input:             true,
			ScreenRead:        true,
			TerminalControl:   true,
			TerminalRead:      true,
		},
	}

	p.StorageDir = a.PluginManager.StorageDir()
	if err := p.InitFromSource(source); err != nil {
		a.Status.SetNotification(i18n.Format("status.pluginError", i18n.Args{"error": err.Error()}), view.NotifyError, 5*time.Second)
		return
	}

	a.registerDebugPlugin(p)
	a.WirePlugin(p)

	hasSidebar := p.SidebarTitle != ""
	hasBottom := p.BottomTitle != ""

	if hasSidebar {
		a.Sidebar.SetActivePanel("plugin." + p.Name)
	}
	if hasBottom {
		a.BottomPanel.SetActivePanel("plugin." + p.Name)
	}

	a.Status.SetNotification(i18n.Format("status.pluginLoaded", i18n.Args{"name": name}), view.NotifyInfo, 3*time.Second)
}

func (a *App) debugScreenshot() {
	a.DismissDialog()
	time.AfterFunc(50*time.Millisecond, func() {
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&DebugWriteRequest{Kind: "screenshot", Path: "screenshot.txt"}))
	})
}

func (a *App) debugDumpState() {
	a.DismissDialog()
	time.AfterFunc(50*time.Millisecond, func() {
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&DebugWriteRequest{Kind: "state", Path: "debug-state.json"}))
	})
}

type DebugWriteRequest struct {
	Kind string
	Path string
}

func (a *App) HandleDebugWriteRequest(request *DebugWriteRequest) {
	if request == nil {
		return
	}
	switch request.Kind {
	case "screenshot":
		if err := a.DumpScreenshot(request.Path); err != nil {
			a.Status.SetNotification(i18n.Format("status.screenshotError", i18n.Args{"error": err.Error()}), view.NotifyError, 3*time.Second)
		} else {
			a.Status.SetNotification(i18n.Format("status.screenshotSaved", i18n.Args{"path": request.Path}), view.NotifyInfo, 3*time.Second)
		}
	case "state":
		if err := a.DumpDebugState(request.Path); err != nil {
			a.Status.SetNotification(i18n.Format("status.dumpError", i18n.Args{"error": err.Error()}), view.NotifyError, 3*time.Second)
		} else {
			a.Status.SetNotification(i18n.Format("status.stateSaved", i18n.Args{"path": request.Path}), view.NotifyInfo, 3*time.Second)
		}
	}
}

func (a *App) debugKeyboardTester() {
	if a.Root.HasModalOverlay() {
		return
	}
	kt := ui.NewKeyTesterWidget()
	kt.Borders = a.Borders
	kt.LookupBinding = func(combo string) string {
		for _, kb := range a.Keybindings {
			if kb.Key == combo {
				return kb.Command
			}
		}
		return ""
	}
	kt.OnDismiss = func() {
		a.DismissDialog()
	}
	a.ShowDialog(kt)
}

func LoadPluginFromFile(a *App, path string) {
	source, err := os.ReadFile(path)
	if err != nil {
		slog.Error("load plugin file", "path", path, "error", err)
		return
	}

	manifest, granted, err := debugPluginManifest(path)
	if err != nil {
		a.LogOutput("error", "ttt", "--plugin "+path+": "+err.Error())
		return
	}
	p := &plugin.Plugin{
		Name:     manifest.Name,
		Dir:      filepath.Dir(path),
		Enabled:  true,
		Manifest: manifest,
		Granted:  granted,
	}

	// Wire the settings API before init so plugins loaded via --plugin can read
	// settings at startup, matching the production ApproveAndLoad path where
	// wireAPIs runs before Init.
	p.Settings = NewPluginSettingsAPI(a)

	p.StorageDir = a.PluginManager.StorageDir()
	if err := p.InitFromSource(string(source)); err != nil {
		slog.Error("init plugin from file", "path", path, "error", err)
		return
	}

	a.registerDebugPlugin(p)
	a.WirePlugin(p)
	a.ensureKeyInterceptor()

	slog.Info("plugin loaded from file", "path", path, "name", p.Name)
}

// debugPluginManifest uses the plugin.ttt.json next to path when there is one,
// granting exactly what it declares; otherwise the plugin is named after the
// file and gets every permission except system.exec, which needs a binary list.
func debugPluginManifest(path string) (plugin.Manifest, plugin.PermissionSet, error) {
	dir := filepath.Dir(path)
	if _, err := os.Stat(filepath.Join(dir, "plugin.ttt.json")); err == nil {
		m, err := plugin.LoadManifest(dir)
		if err != nil {
			return plugin.Manifest{}, plugin.PermissionSet{}, err
		}
		return m, m.Permissions, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		// A manifest we cannot read must not fall back to the broad defaults.
		return plugin.Manifest{}, plugin.PermissionSet{}, err
	}
	name := strings.TrimSuffix(filepath.Base(path), ".lua")
	return plugin.Manifest{Name: name, Entry: "inline"}, plugin.PermissionSet{
		PanelSidebar:      true,
		PanelBottom:       true,
		PanelDrawer:       true,
		PanelEditor:       true,
		Commands:          true,
		Keybindings:       true,
		EditorRead:        true,
		EditorWrite:       true,
		EditorDiagnostics: true,
		EditorBookmarks:   true,
		EditorDecorations: true,
		FileHandlers:      true,
		FsRead:            plugin.FsAccess{Paths: []string{plugin.FsAnyPath}},
		FsWrite:           plugin.FsAccess{Paths: []string{plugin.FsAnyPath}},
		SystemEnv:         true,
		NetworkHTTP:       plugin.NetworkHTTP{All: true},
		NetworkRPC:        plugin.NetworkRPC{All: true},
		EventsFile:        true,
		EventsEditor:      true,
		Storage:           true,
		Settings:          true,
		SettingsKeys:      []string{"*"},
		ClipboardRead:     true,
		Input:             true,
		ScreenRead:        true,
		TerminalControl:   true,
		TerminalRead:      true,
	}, nil
}
