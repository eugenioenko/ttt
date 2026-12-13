package app

import (
	"github.com/eugenioenko/ttt/internal/i18n"

	"github.com/gdamore/tcell/v3"
)

type LSPServerStopped struct {
	Server  string
	WorkDir string
	// Epoch is the restart generation that stopped the server. A later restart
	// bumps the epoch and reopens the documents itself, so this event must not.
	Epoch int
	Quiet bool
}

type LSPServerRestarted struct {
	Epoch  int
	Server string
	Err    error
	Quiet  bool
}

func lspDiagnosticsSource(server string) string {
	return "lsp:" + server
}

// Pulled diagnostics have their own source: each source holds one list per
// file, so a server that both pushes and pulls would otherwise have each
// replace the other.
func lspPullDiagnosticsSource(server string) string {
	return "lsp:" + server + ":pull"
}

func (a *App) RestartLSPServer() {
	path, lang := a.editorPathLang()
	targets := a.lspDocumentTargets(path, lang)
	if path == "" || len(targets) == 0 {
		a.StatusWarn(i18n.Text("status.noLanguageServerForTheActiveFile"))
		return
	}
	a.StatusNotify(i18n.Format("status.restarting", i18n.Args{"serverKey": targets[0].Server}))
	for i, p := range targets {
		a.restartLSPServer(p.Server, p.root, i != 0)
	}
}

// reloadLSPServer applies a changed lsp.servers entry: the old process stops
// and every open document it serves reopens on the new configuration.
func (a *App) reloadLSPServer(serverKey string) {
	if a.LspManager == nil || a.Screen == nil {
		return
	}
	a.restartLSPServer(serverKey, "", true)
}

func (a *App) restartLSPServer(serverKey, workDir string, quiet bool) {
	if !a.lspDocs.beginRestart(serverKey, quiet) {
		return
	}
	a.CloseAutocomplete()
	epoch := a.lspDocs.epoch(serverKey)
	go func() {
		a.LspManager.Stop(serverKey)
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&LSPServerStopped{Server: serverKey, WorkDir: workDir, Epoch: epoch, Quiet: quiet}))
	}()
}

// Runs only after the old client's read loop has exited, so every diagnostic it
// posted is already queued ahead of this event and is cleared here rather than
// landing after the restart.
func (a *App) handleLSPServerStopped(ev *LSPServerStopped) {
	// A restart that began while this one was stopping has already repinned and
	// reopened every document under the newer epoch.
	if a.lspDocs.epoch(ev.Server) != ev.Epoch {
		return
	}
	if pending := a.lspDocs.finishRestart(ev.Server); pending.again {
		a.restartLSPServer(ev.Server, ev.WorkDir, ev.Quiet && !pending.notify)
		return
	}
	a.forgetServerPulls(ev.Server)
	if task := a.diagPull[ev.Server]; task != nil {
		a.releaseTask(task)
		delete(a.diagPull, ev.Server)
	}
	if task := a.diagBackground[ev.Server]; task != nil {
		a.releaseTask(task)
		delete(a.diagBackground, ev.Server)
	}
	for _, group := range a.editorGroups() {
		group.ClearDiagnosticsSource(lspDiagnosticsSource(ev.Server))
		group.ClearDiagnosticsSource(lspPullDiagnosticsSource(ev.Server))
	}
	for key := range a.lspDiagRoots {
		if key.server == ev.Server {
			delete(a.lspDiagRoots, key)
		}
	}
	var docs []lspDocumentTarget
	for _, d := range a.openEditorDocuments() {
		for i, p := range a.lspProviders(d.Path, d.Language) {
			if p.Server != ev.Server {
				continue
			}
			if i == 0 {
				a.inlayHints.Clear(d.Path)
			}
			key := lspDocumentKey{d.Path, p.Server}
			docs = append(docs, a.lspDocs.open(a, key, p.LanguageID, d.Text))
			break
		}
	}
	a.lspDocs.discardStale(ev.Server)
	go func() {
		var firstErr error
		for _, d := range docs {
			<-d.sent
			if firstErr == nil {
				firstErr = d.doc.openErr
			}
		}
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&LSPServerRestarted{Server: ev.Server, Epoch: ev.Epoch, Err: firstErr, Quiet: ev.Quiet}))
	}()
}

// A failed root does not stop the refresh: other roots may have restarted, and
// a failed one answers at once with its cached startup error.
func (a *App) handleLSPServerRestarted(ev *LSPServerRestarted) {
	if a.lspDocs.epoch(ev.Server) != ev.Epoch {
		return
	}
	switch {
	case ev.Quiet:
	case ev.Err != nil:
		a.StatusWarn(i18n.Format("status.failedToRestart", i18n.Args{"server": ev.Server, "err": ev.Err}))
	default:
		a.StatusNotify(i18n.Format("status.restarted", i18n.Args{"server": ev.Server}))
	}
	a.SyncLanguageSegment()
	a.RefreshSymbols()
	a.ScheduleDiagnosticPull(true)
	a.inlayHints.Schedule(true)
}
