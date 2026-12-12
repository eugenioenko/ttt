package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/lsp"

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
	serverKey, _, ok := a.lspResolve(path, lang)
	if path == "" || !ok {
		a.StatusWarn(i18n.Text("status.noLanguageServerForTheActiveFile"))
		return
	}
	a.StatusNotify(i18n.Format("status.restarting", i18n.Args{"serverKey": serverKey}))
	for _, p := range a.lspProviders(path, lang) {
		root, _, _ := a.completion.document(a, path, p.Server, p.Server == serverKey)
		a.restartLSPServer(p.Server, root, p.Server != serverKey)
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
	if !a.completion.beginRestart(a, serverKey, quiet) {
		return
	}
	a.CloseAutocomplete()
	// Raised before the old server stops, since a change made while it stops
	// would otherwise start the new server and reach it before the reopen.
	a.DocVersionsMu.Lock()
	a.lspEpochs[serverKey]++
	epoch := a.lspEpochs[serverKey]
	a.DocVersionsMu.Unlock()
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
	if !a.lspEpochIsCurrent(ev.Server, ev.Epoch) {
		return
	}
	if pending := a.completion.finishRestart(ev.Server); pending.again {
		a.restartLSPServer(ev.Server, ev.WorkDir, ev.Quiet && !pending.notify)
		return
	}
	for _, group := range a.editorGroups() {
		group.ClearDiagnosticsSource(lspDiagnosticsSource(ev.Server))
		group.ClearDiagnosticsSource(lspPullDiagnosticsSource(ev.Server))
	}
	// Hints are per file, so only the files this server owns lose theirs.
	for _, d := range a.openEditorDocuments() {
		if key, _, ok := a.lspResolve(d.Path, d.Language); ok && key == ev.Server {
			a.inlayHints.Clear(d.Path)
		}
	}
	for key := range a.lspDiagRoots {
		if key.server == ev.Server {
			delete(a.lspDiagRoots, key)
		}
	}
	type openDoc struct {
		path, uri, langID, text, workDir string
		inFlight                         <-chan struct{}
		doc                              *primaryDocument
	}
	var docs []openDoc
	// Restarting re-resolves every root, so a marker created or removed since
	// the documents were opened takes effect here.
	for _, d := range a.openEditorDocuments() {
		key, langID, ok := a.lspResolve(d.Path, d.Language)
		if !ok {
			a.completion.closeDocuments(a, d.Path)
			continue
		}
		a.completion.syncDocuments(a, d.Path, d.Language, []string{d.Text}, "didOpen")
		if key != ev.Server {
			continue
		}
		a.unpinLSPRoot(d.Path)
		workDir := a.lspWorkDirFor(d.Path, d.Language)
		docs = append(docs, openDoc{
			doc:     a.pinLSPRoot(d.Path, key, workDir),
			path:    d.Path,
			uri:     FileURI(d.Path),
			langID:  langID,
			text:    d.Text,
			workDir: workDir,
		})
	}
	sent := make(chan struct{})
	a.DocVersionsMu.Lock()
	for i := range docs {
		docs[i].inFlight = a.lspSent[docs[i].path]
		a.DocVersions[docs[i].path] = 1
		a.lspSent[docs[i].path] = sent
	}
	a.DocVersionsMu.Unlock()

	go func() {
		// A send already past its restart check must reach the server before
		// the reopen, or it would replace the current text.
		for _, d := range docs {
			if d.inFlight != nil {
				<-d.inFlight
			}
		}
		// Reopen each document on the process rooted at its own project. A root
		// that fails must not keep the other roots' documents from reopening, so
		// its remaining documents are skipped instead of ending the loop.
		// Reopening is an open like any other: a later restart repins and reopens
		// the document itself, so this one must not start a client or send a
		// didOpen for a root it no longer uses.
		current := func(d openDoc) bool {
			return a.lspOpenStillCurrent(ev.Server, d.path, d.workDir, ev.Epoch)
		}
		clients := make(map[string]*lsp.Client)
		failed := make(map[string]bool)
		var firstErr error
		for _, d := range docs {
			if failed[d.workDir] || !current(d) {
				continue
			}
			client := clients[d.workDir]
			if client == nil {
				var err error
				client, err = a.LspManager.ClientForLanguageCurrent(ev.Server, d.workDir, func() bool { return current(d) })
				if err != nil {
					if errors.Is(err, context.Canceled) {
						continue
					}
					failed[d.workDir] = true
					a.LogOutputAsync("error", "lsp:"+ev.Server, err.Error())
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				clients[d.workDir] = client
			}
			if !current(d) {
				continue
			}
			if err := client.DidOpen(d.uri, d.langID, d.text); err != nil {
				err = fmt.Errorf("didOpen %s: %w", d.uri, err)
				failed[d.workDir] = true
				a.LogOutputAsync("error", "lsp:"+ev.Server, err.Error())
				if firstErr == nil {
					firstErr = err
				}
			} else {
				d.doc.client = client
			}
		}
		close(sent)
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&LSPServerRestarted{Server: ev.Server, Err: firstErr, Quiet: ev.Quiet}))
	}()
}

// A failed root does not stop the refresh: other roots may have restarted, and
// a failed one answers at once with its cached startup error.
func (a *App) handleLSPServerRestarted(ev *LSPServerRestarted) {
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
