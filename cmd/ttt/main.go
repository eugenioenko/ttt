package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"path/filepath"

	"github.com/eugenioenko/ttt/v2/internal/app"
	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/github"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/image"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/netdns"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/render"
	"github.com/eugenioenko/ttt/v2/internal/symbolserver"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/update"

	"github.com/gdamore/tcell/v3"
)

var (
	version         = "dev"
	profilerEnabled bool
)

func initLogger(debug bool) *os.File {
	if !debug {
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError})))
		return nil
	}
	logPath := config.ConfigFilePath("ttt.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})))
		return nil
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelDebug})))
	return f
}

func handlePanic(screen *term.TcellScreen) {
	r := recover()
	if r == nil {
		return
	}
	stack := debug.Stack()
	crashMsg := fmt.Sprintf("ttt crashed: %v\n\n%s", r, stack)
	crashPath := config.ConfigFilePath("crash.log")
	header := fmt.Sprintf("ttt crash report — %s\nVersion: %s\n\n", time.Now().Format(time.RFC3339), version)
	if err := os.WriteFile(crashPath, []byte(header+crashMsg), 0644); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else {
		fmt.Fprintf(os.Stderr, "ttt crashed. Crash log saved to %s\n", crashPath)
	}
	fmt.Fprintln(os.Stderr, crashMsg)
	os.Exit(1)
}

type cliFlags struct {
	configFile   string
	pluginFile   string
	exec         string
	execSplitOn  string
	sizeW, sizeH int
	debug        bool
	listen       bool
	stdin        bool
	noForward    bool
}

type cliExecOutcome struct {
	result app.ExecResult
	err    error
}

func parseFlags() cliFlags {
	var f cliFlags
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--config":
			if i+1 < len(args) {
				f.configFile = args[i+1]
				i++
			}
		case "--plugin":
			f.noForward = true
			if i+1 < len(args) {
				f.pluginFile = args[i+1]
				i++
			}
		case "--exec":
			f.noForward = true
			if i+1 < len(args) {
				f.exec = args[i+1]
				i++
			}
		case "--exec-split-on":
			if i+1 < len(args) {
				f.execSplitOn = args[i+1]
				i++
			}
		case "--size":
			f.noForward = true
			if i+1 < len(args) {
				if _, err := fmt.Sscanf(args[i+1], "%dx%d", &f.sizeW, &f.sizeH); err != nil {
					f.sizeW, f.sizeH = 0, 0
				}
				i++
			}
		case "--debug":
			f.noForward = true
			f.debug = true
		case "--listen":
			f.noForward = true
			f.listen = true
		case "--workspace":
			f.noForward = true
			i++
		case "--new-window":
			f.noForward = true
		case "-":
			f.noForward = true
			f.stdin = true
		}
	}
	return f
}

// stdinIsPiped reports whether stdin is a pipe or a redirected file. A socket
// or device is left alone: a launcher's stdin may never reach EOF.
func stdinIsPiped() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeNamedPipe != 0 || info.Mode().IsRegular()
}

func colorDepth(setting string) term.ColorDepth {
	switch setting {
	case config.ColorDepthTruecolor:
		return term.ColorDepthTruecolor
	case config.ColorDepth256:
		return term.ColorDepth256
	}
	return term.ColorDepthAuto
}

func initTerminalScreen(listen bool, depth term.ColorDepth) (*term.TcellScreen, *app.TerminalPalette, *term.OSCReader) {
	tty, err := tcell.NewDevTty()
	if err != nil {
		if listen {
			panic(fmt.Errorf("--listen needs a real terminal (TTY); for headless use --exec instead: %w", err))
		}
		panic(err)
	}
	screen, osc, err := term.NewTerminfoScreenFromTty(tty, term.ColorOptions(depth, os.Getenv)...)
	if err != nil {
		if listen {
			panic(fmt.Errorf("--listen needs a real terminal (TTY); for headless use --exec instead: %w", err))
		}
		panic(err)
	}
	return screen, app.NewTerminalPalette(osc), osc
}

func initSimulationScreen(w, h int) *term.TcellScreen {
	if w <= 0 || h <= 0 {
		w, h = 80, 25
	}
	sim := term.NewSimScreen()
	_ = sim.Init()
	sim.SetSize(w, h)
	return term.NewTcellScreenFrom(sim)
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == fastNavServerMode {
		if err := symbolserver.Serve(os.Stdin, os.Stdout, os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	buildInfo, _ := debug.ReadBuildInfo()
	version = update.ResolveVersion(version, buildInfo)
	exitCode := 0
	defer func() {
		if exitCode != 0 {
			os.Exit(exitCode)
		}
	}()
	restartRequested := false
	var restartMethod update.Kind
	restartLaunch, restartErr := captureRestartTarget(os.Args[0])
	defer func() {
		if restartRequested {
			code, err := 1, restartErr
			if err == nil {
				code, err = restartLaunch.restart(restartMethod)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				code = 1
			}
			exitCode = code
		}
	}()
	update.CleanupOldExecutable()

	for _, arg := range os.Args[1:] {
		switch arg {
		case "--help", "-h":
			fmt.Printf(`ttt %s - TTT Editor, Terminal Text Tool, an IDE for your terminal

Usage: ttt [options] [files/folders/URLs...]
Set reuseWindow in settings.json to open files and add folders in a running editor.
The integrated terminal prefers its parent editor; otherwise the newest wins.

Arguments:
  files               Open one or more files
  file:line[:col]     Open a file with the cursor on that line (and column)
  folders             Open directories as workspace roots
  .                   Open the current directory
  PR URL              Open a GitHub pull request for review
  -                   Read stdin into an untitled tab (automatic when stdin
                      is a pipe or a redirected file, except with --exec)

Options:
  --help, -h          Show this help message
  --version, -v       Show version
  --workspace <file>  Open a saved workspace (.ttt file)
  --welcome           Start on the welcome page instead of opening the
                      current directory (for desktop launchers)
  --config <file>     Use a custom config file
  --exec "commands"   Execute semicolon-separated commands after startup
                      (wait-for TEXT [timeout=MS] waits for visible text;
                      invalid or failed actions exit nonzero)
  --exec-split-on <s> Split --exec on <s> instead of ";" (for scripts that
                      need to send a literal semicolon)
  --plugin <file>     Load a Lua plugin file on startup without approval, with
                      the name and permissions of a plugin.ttt.json next to it;
                      without one, every permission except system.exec
  --new-window        Start a separate editor even when reuseWindow is enabled
  --debug             Enable debug mode regardless of config setting
  --listen            Start an HTTP command server on 127.0.0.1:4242
                      (POST /exec accepts the same script format as --exec)

Examples:
  ttt                                           Open current directory
  ttt main.go utils.go                          Open specific files
  ttt internal/app/widgets.go:42:8              Open at line 42, column 8
  ttt ~/projectA ~/projectB                     Multi-root workspace
  ttt . https://github.com/o/r/pull/123         Review a PR with repo tree
  git diff | ttt                                Open piped output in a tab

Docs: https://tttedit.dev
`, version)
			os.Exit(0)
		case "--version", "-v":
			fmt.Println("ttt " + version)
			os.Exit(0)
		}
	}

	if profilerEnabled {
		defer startProfiler()()
	}

	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if dir := os.Getenv("TTT_CONFIG_DIR"); dir != "" {
		config.OverrideConfigDir = dir
	}

	netdns.Configure()

	flags := parseFlags()
	cfg := config.Load(flags.configFile)
	stdinPiped := stdinIsPiped()
	if cfg.Settings.ReuseWindow && !flags.noForward && !stdinPiped {
		if files, folders := app.ForwardableTargets(); len(files) > 0 || len(folders) > 0 {
			pid, err := app.ForwardTargets(files, folders)
			if err == nil {
				if pid > 0 {
					fmt.Fprintf(os.Stderr, "opened in running editor (pid %d)\n", pid)
				} else {
					fmt.Fprintln(os.Stderr, "opened in running editor")
				}
				return
			}
			if !errors.Is(err, app.ErrForwardUnavailable) {
				fmt.Fprintf(os.Stderr, "ttt: %v\n", err)
				os.Exit(1)
			}
		}
	}
	if err := config.ParseKeyBindings(cfg.Keybindings); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}

	if flags.debug {
		cfg.Settings.DebugMode = true
	}

	logFile := initLogger(cfg.Settings.DebugMode)
	if logFile != nil {
		defer func() { _ = logFile.Close() }()
	}
	slog.Info("starting", "debugMode", cfg.Settings.DebugMode)

	// --exec inherits scripted stdin; only "-" explicitly consumes it.
	var stdinText *string
	if flags.stdin || (flags.exec == "" && stdinPiped) {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ttt: reading stdin: %v\n", err)
			os.Exit(1)
		}
		if flags.stdin || len(data) > 0 {
			text := string(data)
			stdinText = &text
		}
	}

	var screen *term.TcellScreen
	var capturedPalette *app.TerminalPalette
	var oscReader *term.OSCReader
	if flags.exec != "" {
		clipboard.DisableSystem()
		screen = initSimulationScreen(flags.sizeW, flags.sizeH)
	} else {
		screen, capturedPalette, oscReader = initTerminalScreen(flags.listen, colorDepth(cfg.Settings.Appearance.ColorDepth))
	}
	defer handlePanic(screen)
	if capturedPalette != nil {
		defer func() {
			capturedPalette.Close()
			screen.Fini()
			oscReader.Close()
		}()
	} else {
		defer screen.Fini()
	}

	app.ApplyThemeStyles(screen, cfg.Theme, app.WithTransparentBackground(cfg.Settings.Editor.TransparentBackground), app.WithEditorSelectionStyle(cfg.Settings.Editor.SelectionStyle), app.WithPluginSelectionStyle(cfg.Settings.Plugins.SelectionStyle))
	screen.SetCursorStyle(term.ParseCursorStyle(cfg.Settings.Editor.CursorStyle))
	screen.SetPointerShapesEnabled(cfg.Settings.Appearance.PointerShapesEnabled())

	// Route OSC 52 clipboard writes through the tty, not raw stderr
	if tty, ok := screen.Tty(); ok {
		clipboard.SetOSCWriter(tty)
	}

	// The combined fastnav entry lives only in the manager's copy: injecting
	// it into cfg.Settings would persist a synthetic server (with this
	// executable's absolute path) into settings.json on the next save.
	lspSettings := cfg.Settings.LSP
	lspSettings.Servers = maps.Clone(cfg.Settings.LSP.Servers)
	configureCSharpSymbolServers(&lspSettings, executable)
	lspManager := lsp.NewManager(&lspSettings)
	defer lspManager.Shutdown()

	renderer := &render.Renderer{}
	imageLayer := image.NewLayer()
	cmdRegistry := command.NewRegistry()
	borders := app.BuildBorderSet(cfg.Theme.Borders)

	editor, prURLs, fileTargets := app.BuildApp(&cfg, &borders)
	editor.ApplyBorderStyle()
	editor.Init(screen, renderer, lspManager, imageLayer)
	stopForward := func() {}
	defer func() { stopForward() }()
	// Registered after handlePanic so it runs before it and before Fini: placements are deleted while the tty is still alive, on exit and crash.
	defer func() { editor.CloseImageLayer() }()

	editor.Version = version
	if capturedPalette != nil {
		editor.TerminalPalette = capturedPalette
	}
	editor.Keybindings = cfg.Keybindings
	editor.Reg = cmdRegistry
	running := true
	editor.Running = &running
	app.RegisterCommands(editor)
	app.BindKeys(editor.Root, cmdRegistry, cfg.Keybindings)

	registryPath := config.ConfigFilePath("plugins.ttt.json")
	pluginsDir := filepath.Join(filepath.Dir(registryPath), "plugins")
	localPluginsDir := filepath.Join(editor.Workspace.Primary(), "plugins")
	pluginManager := plugin.NewManager(pluginsDir, registryPath, localPluginsDir)
	pluginManager.SetSystemDir(cfg.Settings.Plugins.SystemDir)
	pluginManager.OnDiscoveryError = func(path string, err error) {
		editor.StatusError(i18n.Format("plugins.discoveryFailed", i18n.Args{"path": path, "error": err.Error()}))
	}
	editor.PluginManager = pluginManager
	defer pluginManager.Shutdown()

	if cfg.Settings.Plugins.IsEnabled() {
		// Before LoadAll, so a plugin that fails to load can say why.
		pluginManager.SetLogFactory(func(pluginName string) func(string, string) {
			return func(level, message string) {
				editor.LogOutput(level, pluginName, message)
				_ = screen.PostEvent(tcell.NewEventInterrupt(nil))
			}
		})
		// Before LoadAll, so ttt.version() is available during plugin init.
		pluginManager.SetAppVersion(editor.Version)

		// Before LoadAll, so host APIs are available during plugin init.
		pluginManager.SetEditorAPI(app.NewPluginEditorAPI(editor))
		pluginManager.SetFilesystemAPI(func(p *plugin.Plugin) plugin.FilesystemAPI {
			return app.NewPluginFilesystemAPIFor(p, editor.Workspace.Paths())
		})
		pluginManager.SetSystemAPI(app.NewPluginSystemAPI())
		pluginManager.SetNetworkAPI(app.NewPluginNetworkAPI())
		pluginManager.SetSettingsAPI(app.NewPluginSettingsAPI(editor))

		pendingApprovals := pluginManager.LoadAll()

		for _, reg := range pluginManager.SidebarPanels {
			editor.Sidebar.AddPanel(reg.ID, reg.Title, ui.NewWidgetAdapter(reg.Widget))
		}
		for _, reg := range pluginManager.BottomPanels {
			editor.BottomPanel.AddPanel(reg.ID, reg.Title, ui.NewWidgetAdapter(reg.Widget))
		}

		for _, p := range pluginManager.Plugins() {
			p.RequestRedraw = func() {
				_ = screen.PostEvent(tcell.NewEventInterrupt(nil))
			}
			p.SetPostAsync(func(result *plugin.PluginAsyncResult) {
				_ = screen.PostEvent(tcell.NewEventInterrupt(result))
			})
		}
		editor.RegisterStartupPluginCommands()

		pluginsPanel := app.NewPluginsPanel(pluginManager)
		editor.Sidebar.AddPanel("plugins", i18n.Text("plugins.plugins"), pluginsPanel.Adapter)
		editor.WirePluginsPanel(pluginsPanel)

		if len(pendingApprovals) > 0 {
			editor.PendingPluginApprovals = pendingApprovals
		}
	}

	if len(prURLs) > 0 {
		if !github.IsGHInstalled() {
			editor.StatusError("GitHub CLI (gh) is required. Install from https://cli.github.com/")
		} else {
			editor.ShowSidebar()
			editor.Sidebar.SetActivePanel("changes")
			for _, url := range prURLs {
				editor.FetchAndOpenPR(url)
			}
		}
	}

	w, h := screen.Size()
	if flags.sizeW > 0 && flags.sizeH > 0 {
		w, h = flags.sizeW, flags.sizeH
	}
	editor.Root.SetSize(w, h)

	editor.PendingFileTargets = fileTargets
	editor.RememberRecentFolders()
	if len(editor.Workspace.Paths()) == 0 && len(fileTargets) == 0 && len(prURLs) == 0 && stdinText == nil {
		editor.ShowEmptyState()
	}
	if stdinText != nil {
		editor.NewFileFromText(*stdinText)
	}

	if flags.pluginFile != "" {
		app.LoadPluginFromFile(editor, flags.pluginFile)
	}

	if cfg.Settings.DebugMode {
		editor.LogOutput("info", "ttt", "Debug mode enabled")
	}

	var execOutcome chan cliExecOutcome
	if flags.exec != "" {
		execOutcome = make(chan cliExecOutcome, 1)
		go func() {
			result, err := app.RunExecScriptSep(editor, flags.exec, flags.execSplitOn)
			execOutcome <- cliExecOutcome{result: result, err: err}
			if err != nil || result.ShutdownRequested {
				_ = app.StopExecLoop(editor)
			}
		}()
	}

	if flags.listen {
		editor.LogOutput("info", "ttt", "Listening on "+app.ListenAddress()+" (POST /exec)")
		stopListen := app.StartListenServer(editor)
		defer stopListen()
	}

	editor.CheckLanguagePackUpdates()
	if flags.exec == "" {
		editor.CheckForUpdatesOnStartup(time.Now())
	}
	shutdown, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGTERM)
	defer stopSignals()
	stopShutdown := context.AfterFunc(shutdown, func() {
		stopSignals()
		_ = app.StopExecLoop(editor)
	})
	defer stopShutdown()
	app.RunEventLoop(screen, renderer, editor, &running, editor.CloseTerminal, func() {
		if cfg.Settings.ReuseWindow && flags.exec == "" {
			stopForward = app.StartForward(editor)
		}
	})
	stopForward()
	restartRequested = editor.RestartRequested
	restartMethod = editor.RestartMethod
	if execOutcome != nil {
		select {
		case outcome := <-execOutcome:
			if outcome.err != nil {
				fmt.Fprintf(os.Stderr, "ttt: --exec failed after %d action(s): %v\n", outcome.result.Completed, outcome.err)
				exitCode = 1
			}
		default:
		}
	}
}
