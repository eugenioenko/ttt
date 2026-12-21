package app

import (
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/view"
	"github.com/gdamore/tcell/v3"
)

func registerOutputCommands(app *App) {
	reg := app.Reg
	reg.Register(command.Command{
		ID:       "output.clear",
		Title:    i18n.Text("command.outputClear"),
		Keywords: []string{"output", "clear", "log", "plugin", "lsp"},
		Handler:  func() { app.Output.Clear() },
	})
	reg.Register(command.Command{
		ID:       "output.show",
		Title:    i18n.Text("command.outputShowPanel"),
		Keywords: []string{"output", "log", "panel", "show", "lsp"},
		Handler:  func() { app.ShowOutputPanel() },
	})
	reg.Register(command.Command{
		ID:       "lsp.showServerLog",
		Title:    i18n.Text("command.lSPShowServerLog"),
		Keywords: []string{"lsp", "language server", "log", "output", "status"},
		Handler:  app.ShowLSPServerLog,
	})
	reg.Register(command.Command{
		ID:       "output.copyLine",
		Title:    i18n.Text("command.outputCopySelectedLine"),
		Keywords: []string{"output", "copy", "log", "line"},
		Handler:  func() { app.OutputCopyLine() },
	})
}

// ShowOutputPanel reveals the bottom panel on the Output tab and focuses it.
func (a *App) ShowOutputPanel() {
	a.BottomPanel.SetActivePanel("output")
	a.FocusPanel()
}

// OutputCopyLine copies the selected Output line, mirroring what Ctrl+C does
// while the panel has focus.
func (a *App) OutputCopyLine() {
	if a.Output == nil || !a.Output.CopySelected() {
		return
	}
	a.StatusNotify(i18n.Text("status.outputLineCopiedToClipboard"))
}

// OutputLineResult carries a log line from a background goroutine to the event
// loop. Widget state must only be mutated on the main thread.
type OutputLineResult struct {
	Source  string
	Level   string
	Message string
}

// LogOutput appends a line to the Output panel and mirrors it to slog, so the
// debug log file stays a superset of what the panel shows. Main thread only —
// background goroutines must use LogOutputAsync.
func (a *App) LogOutput(level, source, message string) {
	if a.Output == nil {
		return
	}
	a.Output.AddLine(ui.OutputLine{
		Time:       time.Now().Format("15:04:05"),
		PluginName: source,
		Level:      level,
		Message:    message,
	})
	switch level {
	case "error":
		slog.Error(message, "source", source)
	case "warn":
		slog.Warn(message, "source", source)
	default:
		slog.Info(message, "source", source)
	}
}

// LogOutputAsync routes a log line through the event loop so it lands on the
// main thread.
func (a *App) LogOutputAsync(level, source, message string) {
	if a.Screen == nil {
		return
	}
	_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&OutputLineResult{
		Source:  source,
		Level:   level,
		Message: message,
	}))
}

func (a *App) statusMessage(msg string, level view.NotifyLevel) {
	a.Status.SetNotification(msg, level, 5*time.Second)
	a.LogOutput(outputLevelForNotify(level), "notice", msg)
	time.AfterFunc(5*time.Second, func() {
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(nil))
	})
}

func (a *App) StatusNotify(msg string) { a.statusMessage(msg, view.NotifyInfo) }
func (a *App) StatusWarn(msg string)   { a.statusMessage(msg, view.NotifyWarning) }
func (a *App) StatusError(msg string)  { a.statusMessage(msg, view.NotifyError) }

func (a *App) reportSCMStatusWarning(root, warning string) {
	for line := range strings.SplitSeq(warning, "\n") {
		a.LogOutput("warn", root, line)
	}
	a.StatusWarn(i18n.Format("status.sourceControlWarning", i18n.Args{"repository": filepath.Base(root)}))
}

func outputLevelForNotify(level view.NotifyLevel) string {
	switch level {
	case view.NotifyWarning:
		return "warn"
	case view.NotifyError:
		return "error"
	default:
		return "info"
	}
}
