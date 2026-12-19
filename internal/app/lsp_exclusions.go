package app

import (
	"slices"
	"sync"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/workspace"
)

// lspExclusionSnapshot is an immutable copy of the LSP ignore patterns and
// workspace folders. LSP worker goroutines read it through App.lspExcluded
// instead of touching Settings or Workspace, which only the main loop mutates.
type lspExclusionSnapshot struct {
	settings config.LSPSettings
	folders  []workspace.Folder
}

type lspExclusionState struct {
	mu   sync.RWMutex
	snap lspExclusionSnapshot
}

func (s lspExclusionSnapshot) excluded(server, path string) bool {
	base := ""
	if folder := workspace.FolderForFileIn(s.folders, path); folder != nil {
		base = folder.Path
	}
	return s.settings.LSPExcluded(server, path, base)
}

func (a *App) publishLSPExclusions(settings config.LSPSettings) {
	snap := config.LSPSettings{
		Ignore:  append([]string(nil), settings.Ignore...),
		Servers: make(map[string]config.LSPServerConfig, len(settings.Servers)),
	}
	for name, server := range settings.Servers {
		snap.Servers[name] = config.LSPServerConfig{Ignore: append([]string(nil), server.Ignore...)}
	}
	var folders []workspace.Folder
	if a.Workspace != nil {
		folders = append(folders, a.Workspace.Folders...)
	}
	next := lspExclusionSnapshot{settings: snap, folders: folders}
	a.lspExclusions.mu.Lock()
	prev := a.lspExclusions.snap
	a.lspExclusions.snap = next
	a.lspExclusions.mu.Unlock()
	a.reconcileLSPExclusions(prev, next)
}

func (a *App) lspExcluded(server, path string) bool {
	a.lspExclusions.mu.RLock()
	snap := a.lspExclusions.snap
	a.lspExclusions.mu.RUnlock()
	return snap.excluded(server, path)
}

// reconcileLSPExclusions keeps open documents in sync with the exclusion
// snapshot: newly excluded documents close so their diagnostics and inlay
// hints clear, and newly included ones reopen with the current editor text.
func (a *App) reconcileLSPExclusions(prev, next lspExclusionSnapshot) {
	foldersChanged := !slices.Equal(prev.folders, next.folders)
	a.clearNewlyExcludedDiagnostics(prev, next)
	refresh := make(map[string]bool)
	for _, d := range a.openEditorDocuments() {
		globalWas := prev.excluded("", d.Path)
		globalNow := next.excluded("", d.Path)
		if globalWas != globalNow {
			if globalNow {
				a.inlayHints.Clear(d.Path)
				a.NotifyLSPClose(d.Path, d.Language)
			} else {
				a.NotifyLSPOpen(d.Path, d.Language, a.lspLines(d.Path))
				a.refreshLSPFeatures(d.Path, d.Language)
			}
			continue
		}
		if globalNow || !foldersChanged {
			continue
		}
		changed := false
		for _, p := range a.lspCandidates(d.Path, d.Language) {
			wasExcluded := prev.excluded(p.Server, d.Path)
			excluded := next.excluded(p.Server, d.Path)
			if wasExcluded == excluded {
				continue
			}
			changed = true
			if excluded {
				a.closeLSPDocumentForServer(d.Path, p.Server)
				continue
			}
			a.NotifyLSPOpen(d.Path, d.Language, a.lspLines(d.Path))
		}
		if !changed {
			continue
		}
		for _, p := range a.lspProviders(d.Path, d.Language) {
			refresh[p.Server] = true
		}
	}
	for server := range refresh {
		a.refreshLSPFeaturesForServer(server)
	}
}

// clearNewlyExcludedDiagnostics also covers paths with no open tab, which the
// document loop never visits and which later publications cannot clear.
func (a *App) clearNewlyExcludedDiagnostics(prev, next lspExclusionSnapshot) {
	for key := range a.lspDiagPublishers {
		if next.excluded(key.server, key.path) && !prev.excluded(key.server, key.path) {
			a.pulls.closeDocumentServer(key.path, key.server)
			a.clearLSPDiagnostics(key)
		}
	}
}

func (a *App) closeLSPDocumentForServer(path, server string) {
	if a.inlayHints != nil {
		if cached, ok := a.inlayHints.byFile[path]; ok && cached.server == server {
			a.inlayHints.Clear(path)
		}
	}
	a.lspDocs.closeDocument(a, path, server)
	a.clearServerDocumentDiagnostics(path, server)
}

func (a *App) refreshLSPFeatures(path, lang string) {
	for _, p := range a.lspProviders(path, lang) {
		a.refreshLSPFeaturesForServer(p.Server)
	}
}

func (a *App) refreshLSPFeaturesForServer(server string) {
	a.pulls.pullOpenDocuments(server, "", true)
	a.inlayHints.Refresh(server)
}
