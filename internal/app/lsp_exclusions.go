package app

import (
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
	for _, d := range a.openEditorDocuments() {
		wasExcluded := prev.excluded("", d.Path)
		excluded := next.excluded("", d.Path)
		switch {
		case !wasExcluded && excluded:
			a.inlayHints.Clear(d.Path)
			a.NotifyLSPClose(d.Path, d.Language)
		case wasExcluded && !excluded:
			server, _, ok := a.lspResolve(d.Path, d.Language)
			if !ok {
				continue
			}
			lines := a.lspLines(d.Path)
			if a.lspDocs.target(d.Path, server).doc != nil {
				a.NotifyLSPChange(d.Path, d.Language, lines)
			} else {
				a.NotifyLSPOpen(d.Path, d.Language, lines)
			}
		}
	}
}
