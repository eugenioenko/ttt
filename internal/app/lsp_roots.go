package app

import (
	"maps"
	"path/filepath"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config/langtools"
	"github.com/eugenioenko/ttt/v2/internal/lsp"

	"github.com/gdamore/tcell/v3"
)

func (a *App) lspWorkDir(path string) string {
	workDir := a.Workspace.Primary()
	if folder := a.Workspace.FolderForFile(path); folder != nil {
		workDir = folder.Path
	}
	if workDir == "" && path != "" {
		// Single-file launch: no workspace folder exists. Root the server at
		// the file's directory instead of an empty (invalid) rootURI.
		workDir = filepath.Dir(path)
	}
	return workDir
}

func (a *App) lspWorkDirFor(path, lang string) string {
	serverKey, _, ok := a.lspResolve(path, lang)
	if !ok {
		return a.lspWorkDir(path)
	}
	return a.lspWorkDirForServer(path, serverKey)
}

func (a *App) lspWorkDirForServer(path, serverKey string) string {
	workDir := a.lspWorkDir(path)
	if path == "" || a.LspManager == nil {
		return workDir
	}
	// A client only knows the documents opened on it, so a document stays on
	// the root it was opened on: re-resolving mid-lifecycle would send its
	// changes and requests to a client that never received its didOpen.
	if d := a.lspDocs.target(path, serverKey); d.doc != nil {
		return d.root
	}
	return a.resolveLSPRoot(path, serverKey, workDir)
}

func (a *App) resolveLSPRoot(path, serverKey, workDir string) string {
	cfg := a.LspManager.ServerConfig(serverKey)
	if root := lsp.FindRoot(filepath.Dir(path), cfg.RootMarkers); root != "" {
		return root
	}
	if cfg.RootMarkers == nil && a.Workspace.Primary() == "" {
		if root := lsp.FindRoot(filepath.Dir(path), langtools.RootMarkerHints(cfg)); root != "" {
			workDir = root
		}
	}
	a.LspManager.SetFolders(a.Workspace.Paths())
	if root := a.LspManager.SharedRoot(serverKey, workDir); root != "" {
		return root
	}
	return workDir
}

type lspPin struct {
	server, root string
}

func (s *lspDocumentState) advanceIdleGeneration(pin lspPin) {
	if s.idleGens == nil {
		s.idleGens = make(map[lspPin]uint64)
	}
	s.idleGens[pin]++
}

// lspIdleTimeout is how long a root's server outlives its last open document,
// so closing and reopening a file does not pay for a cold start. Five minutes
// keeps heavy servers (such as Roslyn on a large solution) warm across
// ordinary pauses in reading or editing without keeping every server alive.
const lspIdleTimeout = 5 * time.Minute

// lspIdleTimeoutFor resolves how long server's root servers stay up after
// their last document closes: the server's idleTimeout setting (in
// milliseconds, like initializationTimeout) when valid, otherwise the
// lspIdleTimeout default.
func (a *App) lspIdleTimeoutFor(server string) time.Duration {
	if a.LspManager != nil {
		if ms := int64(a.LspManager.ServerConfig(server).IdleTimeout); ms > 0 && ms <= int64((1<<63-1)/time.Millisecond) {
			return time.Duration(ms) * time.Millisecond
		}
	}
	return lspIdleTimeout
}

// lspAfterFunc schedules idle stops; tests replace it to fire them on demand.
var lspAfterFunc = func(d time.Duration, f func()) { time.AfterFunc(d, f) }

type LSPRootStopped struct {
	Server, Root string
}

// scheduleLSPIdleStop starts the root's idle period. Pinning a document on the
// root bumps its generation, so a timer from an earlier period, even one
// already firing, cannot stop the server.
func (a *App) scheduleLSPIdleStop(server, root string) {
	timeout := a.lspIdleTimeoutFor(server)
	s := &a.lspDocs
	pin := lspPin{server: server, root: root}
	manager := a.LspManager
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usesRootLocked(pin) {
		return
	}
	s.advanceIdleGeneration(pin)
	gen := s.idleGens[pin]
	lspAfterFunc(timeout, func() {
		idle := func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.idleGens[pin] == gen
		}
		if manager.StopIdle(server, root, idle) {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&LSPRootStopped{Server: server, Root: root}))
		}
	})
}

// handleLSPRootStopped clears what the stopped server published, which no
// server would otherwise replace.
func (a *App) handleLSPRootStopped(ev *LSPRootStopped) {
	for key, publisher := range a.lspDiagPublishers {
		if key.server == ev.Server && publisher.root == ev.Root &&
			!a.LspManager.IsCurrentClient(ev.Server, ev.Root, publisher.client) {
			a.clearLSPDiagnostics(key)
		}
	}
	a.semanticTokens.ClearRoot(ev.Server, ev.Root)
	a.codeLenses.ClearRoot(ev.Server, ev.Root)
}

func (a *App) clearDocumentDiagnostics(path string) {
	a.pulls.closeDocument(path)
	maps.DeleteFunc(a.workspaceDiags.pending, func(k lspDiagKey, _ *DiagnosticsResult) bool { return k.path == path })
	for key := range a.lspDiagPublishers {
		if key.path == path {
			a.clearLSPDiagnostics(key)
		}
	}
}

func (a *App) clearLSPDiagnostics(key lspDiagKey) {
	delete(a.lspDiagPublishers, key)
	for _, group := range a.editorGroups() {
		group.SetDiagnosticsSource(key.source, key.path, nil)
	}
}

type lspDiagKey struct {
	server, source, path string
}

type lspDiagPublisher struct {
	root   string
	client *lsp.Client
}

func (a *App) recordLSPDiagPublisher(key lspDiagKey, root string, client *lsp.Client, has bool) {
	if !has {
		delete(a.lspDiagPublishers, key)
		return
	}
	if a.lspDiagPublishers == nil {
		a.lspDiagPublishers = make(map[lspDiagKey]lspDiagPublisher)
	}
	a.lspDiagPublishers[key] = lspDiagPublisher{root, client}
}
