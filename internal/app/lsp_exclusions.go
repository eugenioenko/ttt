package app

import (
	"maps"
	"slices"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
)

// lspExclusions is a copy of the ignore lists and workspace folders. Language
// server goroutines read it, while Settings and Workspace belong to the main
// loop.
type lspExclusions struct {
	settings  config.LSPSettings
	workspace workspace.Workspace
}

func (a *App) publishLSPExclusions() {
	next := &lspExclusions{settings: config.LSPSettings{
		Ignore:  slices.Clone(a.Settings.LSP.Ignore),
		Servers: maps.Clone(a.Settings.LSP.Servers),
	}}
	if a.Workspace != nil {
		next.workspace.Folders = slices.Clone(a.Workspace.Folders)
	}
	a.lspExclusions.Store(next)
}

func (a *App) lspExcluded(server, path string) bool {
	e := a.lspExclusions.Load()
	if e == nil {
		return false
	}
	base := ""
	if folder := e.workspace.FolderForFile(path); folder != nil {
		base = folder.Path
	}
	return e.settings.LSPExcluded(server, path, base)
}

// lspIgnoredByServer reports whether a file has no server because of an ignore
// list, rather than because none is configured for it.
func (a *App) lspIgnoredByServer(path, ext, lang string) bool {
	if a.lspExcluded("", path) {
		return true
	}
	for key, server := range a.Settings.LSP.Servers {
		_, serves := server.Languages[ext]
		if (serves || key == strings.ToLower(lang)) && a.lspExcluded(key, path) {
			return true
		}
	}
	return false
}
