package app

import (
	"path/filepath"
	"time"

	"github.com/eugenioenko/ttt/internal/lsp"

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
	if root, pinned := a.lspDocs.primaryRoot(path); pinned {
		return root
	}
	return a.resolveLSPRoot(path, serverKey, workDir)
}

func (a *App) resolveLSPRoot(path, serverKey, workDir string) string {
	if root := lsp.FindRoot(filepath.Dir(path), a.LspManager.ServerConfig(serverKey).RootMarkers); root != "" {
		return root
	}
	return workDir
}

type lspPin struct {
	server, root string
}

type primaryDocument struct {
	lspPin
	client *lsp.Client // Set after didOpen, read only after the send queue drains.
}

func (s *lspDocumentState) pinPrimary(path, server, root string) *primaryDocument {
	doc := &primaryDocument{lspPin: lspPin{server, root}}
	s.mu.Lock()
	if s.primary == nil {
		s.primary = make(map[string]*primaryDocument)
	}
	s.primary[path] = doc
	s.advanceIdleGeneration(doc.lspPin)
	s.mu.Unlock()
	return doc
}

func (s *lspDocumentState) advanceIdleGeneration(pin lspPin) {
	if s.idleGens == nil {
		s.idleGens = make(map[lspPin]uint64)
	}
	s.idleGens[pin]++
}

func (s *lspDocumentState) primaryRoot(path string) (string, bool) {
	s.mu.Lock()
	pin, ok := s.primary[path]
	s.mu.Unlock()
	if !ok {
		return "", false
	}
	return pin.root, true
}

func (s *lspDocumentState) unpinPrimary(path string) *primaryDocument {
	s.mu.Lock()
	pin := s.primary[path]
	delete(s.primary, path)
	s.mu.Unlock()
	return pin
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
	for key, root := range a.lspDiagRoots {
		if key.server != ev.Server || root != ev.Root {
			continue
		}
		delete(a.lspDiagRoots, key)
		for _, group := range a.editorGroups() {
			group.SetDiagnosticsSource(key.source, key.path, nil)
		}
	}
}

type lspDiagKey struct {
	server, source, path string
}

func (a *App) recordLSPDiagRoot(server, source, path, root string, has bool) {
	key := lspDiagKey{server: server, source: source, path: path}
	if !has {
		delete(a.lspDiagRoots, key)
		return
	}
	if a.lspDiagRoots == nil {
		a.lspDiagRoots = make(map[lspDiagKey]string)
	}
	a.lspDiagRoots[key] = root
}

// lspDiagnosticsStillCurrent reports whether diagnostics published by a client
// rooted at root may be applied to path. A document that moved roots has its
// diagnostics owned by the server now rooted at its pin, so the old root's
// list must not replace that one. Documents without a pin (never opened here,
// or closed) keep whatever their server publishes.
func (a *App) lspDiagnosticsStillCurrent(path, root string) bool {
	pinned, ok := a.lspDocs.primaryRoot(path)
	return !ok || pinned == root
}
