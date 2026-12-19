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
	a.lspExclusions.mu.Lock()
	a.lspExclusions.snap = lspExclusionSnapshot{settings: snap, folders: folders}
	a.lspExclusions.mu.Unlock()
}

func (a *App) lspExcluded(server, path string) bool {
	a.lspExclusions.mu.RLock()
	snap := a.lspExclusions.snap
	a.lspExclusions.mu.RUnlock()
	base := ""
	if folder := workspace.FolderForFileIn(snap.folders, path); folder != nil {
		base = folder.Path
	}
	return snap.settings.LSPExcluded(server, path, base)
}

func (a *App) lspExclusionBase(path string) string {
	if a.Workspace == nil {
		return ""
	}
	if folder := a.Workspace.FolderForFile(path); folder != nil {
		return folder.Path
	}
	return ""
}
