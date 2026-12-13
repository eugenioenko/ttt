package app

import (
	"fmt"
	"log/slog"
	"strings"
)

// EnsureLSPOpen sends didOpen for a file that became active without going
// through OnFileOpen (tabs opened from CLI args before callbacks were wired).
// Servers like clangd reject requests for documents they never saw opened.
func (a *App) EnsureLSPOpen(path string) {
	if path == "" || !a.EditorGroup.IsEditorActive() || a.EditorGroup.IsActiveVirtual() {
		return
	}
	a.DocVersionsMu.Lock()
	_, opened := a.DocVersions[path]
	a.DocVersionsMu.Unlock()
	if opened {
		a.completion.syncDocuments(a, path, a.EditorGroup.ActiveLanguage(), a.EditorGroup.Editor.Buf.Lines, "didOpen")
		return
	}
	lang := a.EditorGroup.ActiveLanguage()
	a.NotifyLSPOpen(path, lang, a.EditorGroup.Editor.Buf.Lines)
}

func (a *App) NotifyLSPOpen(path, lang string, lines []string) {
	a.completion.syncDocuments(a, path, lang, lines, "didOpen")
	serverKey, langID, ok := a.lspResolve(path, lang)
	if !ok {
		a.suggestLanguageTools(path, lang)
		return
	}

	if _, stopping := a.completion.restarting[serverKey]; stopping {
		return // The stopped handler reopens the latest buffer.
	}
	serverCfg := a.LspManager.ServerConfig(serverKey)
	if !a.lspBinaryAvailable(serverKey, serverCfg.Command) {
		return
	}

	text := strings.Join(lines, "\n")
	workDir := a.lspWorkDirFor(path, lang)
	doc := a.pinLSPRoot(path, serverKey, workDir)
	sent := make(chan struct{})
	a.DocVersionsMu.Lock()
	epoch := a.lspEpochs[serverKey]
	previous := a.lspSent[path]
	a.DocVersions[path] = 1
	a.lspSent[path] = sent
	a.DocVersionsMu.Unlock()
	slog.Debug("lsp didOpen", "path", path, "language", langID)
	go func() {
		defer close(sent)
		if previous != nil {
			<-previous
		}
		// A restart repins the document and reopens it on the root it resolves
		// to now, so this open must not create a client for a root the document
		// has since left.
		current := func() bool { return a.lspOpenStillCurrent(serverKey, path, workDir, epoch) }
		client, err := a.LspManager.ClientForLanguageCurrent(serverKey, workDir, current)
		if err != nil {
			return
		}
		// The lookup may hand back a client another root started, so the open
		// still has to be current to reach that server.
		if !current() {
			return
		}
		if err := client.DidOpen(FileURI(path), langID, text); err != nil {
			a.LogOutputAsync("error", "lsp:"+serverKey, fmt.Sprintf("didOpen %s: %v", path, err))
		} else {
			doc.client = client
		}
	}()
}

// lspEpochIsCurrent reports whether epoch is still the server's latest restart
// generation.
func (a *App) lspEpochIsCurrent(server string, epoch int) bool {
	a.DocVersionsMu.Lock()
	current := a.lspEpochs[server] == epoch
	a.DocVersionsMu.Unlock()
	return current
}

// lspOpenStillCurrent reports whether a didOpen resolved for workDir under
// epoch still targets the document's current root. A restart bumps the epoch
// and repins every open document, so an open queued before it is obsolete.
func (a *App) lspOpenStillCurrent(server, path, workDir string, epoch int) bool {
	if !a.lspEpochIsCurrent(server, epoch) {
		return false
	}
	root, pinned := a.pinnedLSPRoot(path)
	return pinned && root == workDir
}

// An additional provider can already be running while the primary executable
// is missing. Its first edit after installation must still follow didOpen.
func (a *App) prepareLSPUpdate(server, path, lang string, lines []string, method string) bool {
	a.completion.syncDocuments(a, path, lang, lines, method)
	if _, stopping := a.completion.restarting[server]; stopping {
		return false // The replacement gets the latest text in didOpen.
	}
	if _, pinned := a.pinnedLSPRoot(path); !pinned && len(a.lspProviders(path, lang)) > 1 {
		a.NotifyLSPOpen(path, lang, lines)
		_, opened := a.pinnedLSPRoot(path)
		return opened
	}
	return true
}

// The returned channel closes once the didChange send attempt finishes,
// so callers that must not race ahead of it (e.g. a signature-help request
// for the same keystroke) can wait on it.
func (a *App) NotifyLSPChange(path, lang string, lines []string) <-chan struct{} {
	done := make(chan struct{})
	serverKey, _, ok := a.lspResolve(path, lang)
	if !ok || !a.prepareLSPUpdate(serverKey, path, lang, lines, "didChange") {
		close(done)
		return done
	}
	text := strings.Join(lines, "\n")
	workDir := a.lspWorkDirFor(path, lang)
	a.DocVersionsMu.Lock()
	a.DocVersions[path]++
	version := a.DocVersions[path]
	epoch := a.lspEpochs[serverKey]
	previous := a.lspSent[path]
	a.lspSent[path] = done
	a.DocVersionsMu.Unlock()
	go func() {
		defer close(done)
		// Each change carries the full text, so one sent out of order would
		// leave the server on an older version.
		if previous != nil {
			<-previous
		}
		current := func() bool { return a.lspEpochIsCurrent(serverKey, epoch) }
		client, err := a.LspManager.ClientForLanguageCurrent(serverKey, workDir, current)
		if err != nil {
			return
		}
		if err := client.DidChange(FileURI(path), text, version); err != nil {
			a.LogOutputAsync("error", "lsp:"+serverKey, fmt.Sprintf("didChange %s: %v", path, err))
		}
	}()
	return done
}

func (a *App) NotifyLSPSave(path, lang string, lines []string) {
	serverKey, _, ok := a.lspResolve(path, lang)
	if !ok || !a.prepareLSPUpdate(serverKey, path, lang, lines, "didSave") {
		return
	}
	text := strings.Join(lines, "\n")
	workDir := a.lspWorkDirFor(path, lang)
	sent := make(chan struct{})
	a.DocVersionsMu.Lock()
	epoch := a.lspEpochs[serverKey]
	previous := a.lspSent[path]
	a.lspSent[path] = sent
	a.DocVersionsMu.Unlock()
	go func() {
		defer close(sent)
		if previous != nil {
			<-previous
		}
		current := func() bool { return a.lspEpochIsCurrent(serverKey, epoch) }
		client, err := a.LspManager.ClientForLanguageCurrent(serverKey, workDir, current)
		if err != nil {
			return
		}
		if err := client.DidSave(FileURI(path), text); err != nil {
			a.LogOutputAsync("error", "lsp:"+serverKey, fmt.Sprintf("didSave %s: %v", path, err))
		}
	}()
}

func (a *App) NotifyLSPClose(path, _ string) {
	a.completion.closeDocuments(a, path)
	// The owning server can still be running after LSP has been disabled.
	doc := a.unpinLSPRoot(path)
	if doc == nil {
		return
	}
	serverKey, workDir := doc.server, doc.root
	a.scheduleLSPIdleStop(serverKey, workDir)
	sent := make(chan struct{})
	a.DocVersionsMu.Lock()
	delete(a.DocVersions, path)
	previous := a.lspSent[path]
	if a.lspSent != nil {
		a.lspSent[path] = sent
	}
	a.DocVersionsMu.Unlock()
	// Reopening starts the version over at 1, which would match this entry.
	delete(a.lastPulled, path)
	go func() {
		if previous != nil {
			<-previous
		}
		if client := doc.client; client != nil && client == a.LspManager.ReadyClient(serverKey, workDir) {
			if err := client.DidClose(FileURI(path)); err != nil {
				a.LogOutputAsync("error", "lsp:"+serverKey, fmt.Sprintf("didClose %s: %v", path, err))
			}
		}
		a.DocVersionsMu.Lock()
		if a.lspSent[path] == sent {
			delete(a.lspSent, path)
		}
		close(sent)
		a.DocVersionsMu.Unlock()
	}()
}
