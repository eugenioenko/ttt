package app

import (
	"os"
	"path/filepath"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/watcher"

	"github.com/fsnotify/fsnotify"
	"github.com/gdamore/tcell/v3"
)

// FileChangedResult is posted to the event loop when a watched file changes on
// disk. It carries the path as tracked by the editor.
type FileChangedResult struct {
	Path string
}

// ExplorerDirChangedResult is posted to the event loop when a directory shown
// in the workspace explorer gains, loses or renames an entry on disk.
type ExplorerDirChangedResult struct {
	Dir string
}

// StartWatcher creates the file watcher. The callbacks run on the watcher's
// goroutine. Only the LSP queue is updated directly. Buffer and explorer
// changes go through the main loop. a.Screen is read at call time so it can be
// wired up after Init.
func (a *App) StartWatcher() {
	w, err := watcher.New(
		func(path string) {
			if a.Screen != nil {
				_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&FileChangedResult{Path: path}))
			}
		},
		func(dir string) {
			if a.Screen != nil {
				_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&ExplorerDirChangedResult{Dir: dir}))
			}
		},
		a.notifyLSPWatchEvent,
	)
	if err != nil {
		return
	}
	a.Watcher = w
}

func (a *App) notifyLSPWatchEvent(ev fsnotify.Event) {
	switch {
	case ev.Op&(fsnotify.Remove|fsnotify.Rename) != 0:
		a.notifyLSPFileChange(ev.Name, lsp.FileDeleted)
	case ev.Has(fsnotify.Create):
		a.notifyLSPFileChange(ev.Name, a.creationType(ev.Name))
	case ev.Has(fsnotify.Write):
		a.notifyLSPFileChange(ev.Name, lsp.FileChanged)
	}
}

func (a *App) creationType(path string) lsp.FileChangeType {
	abs := cleanAbsolutePath(path)
	tracked, missing := a.Watcher.FileState(abs)
	replacing := a.replacingFile.Load()
	if (tracked && !missing) || (replacing != nil && *replacing == abs) {
		return lsp.FileChanged
	}
	return lsp.FileCreated
}

func deletionType(path string) lsp.FileChangeType {
	// A replacement can appear before the UI receives the trash completion.
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return lsp.FileDeleted
	}
	return lsp.FileChanged
}

func (a *App) notifyLSPFileChange(path string, kind lsp.FileChangeType) {
	if a.LspManager != nil {
		a.LspManager.NotifyFileChange(path, kind)
	}
}

func (a *App) saveAndNotify(path string, save func() bool) bool {
	if a.LspManager == nil || path == "" {
		return save()
	}
	kind := lsp.FileChanged
	abs := cleanAbsolutePath(path)
	_, missing := a.Watcher.FileState(abs)
	if _, err := os.Stat(path); os.IsNotExist(err) || missing {
		kind = lsp.FileCreated
	} else {
		// Save As can replace a path before the watcher tracks it.
		a.replacingFile.Store(&abs)
		defer a.replacingFile.Store(nil)
	}
	if !save() {
		return false
	}
	a.notifyLSPFileChange(path, kind)
	return true
}

// SyncWatched points the watcher at the currently open files and the
// directories currently shown in the explorer. Cheap to call frequently.
func (a *App) SyncWatched() {
	if a.Watcher == nil {
		return
	}
	var paths []string
	for _, group := range a.editorGroups() {
		paths = append(paths, group.OpenFilePaths()...)
	}
	if a.Repository != nil {
		paths = append(paths, a.Repository.WatchPaths()...)
	}
	a.Watcher.Sync(paths)
	if a.Explorer != nil {
		a.Watcher.SyncDirs(a.Explorer.WatchedDirs())
	}
}

// HandleFileChanged reconciles an open buffer with a change detected on disk.
// A clean buffer is reloaded silently up to the size limit; a buffer with unsaved edits is left
// untouched (the save path still guards against clobbering) and the user is
// warned. The recorded disk state of a dirty buffer is deliberately not
// updated, so the save-time conflict check keeps working.
// A missing file is unwatched without changing the buffer contents.
func (a *App) HandleFileChanged(path string) {
	a.handleFileChanged(path, os.Stat)
}

func (a *App) handleFileChanged(path string, stat func(string) (os.FileInfo, error)) {
	a.invalidateRepositoryPath(path, RepositoryWorktree)
	var buf *buffer.Buffer
	for _, group := range a.editorGroups() {
		if buf = group.BufferForPath(path); buf != nil {
			break
		}
	}
	if buf == nil {
		return
	}
	name := filepath.Base(path)
	info, err := stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			if a.Watcher != nil {
				a.Watcher.UnwatchMissing(path)
			}
		} else {
			a.StatusWarn(i18n.Format("status.failedToCheck", i18n.Args{"name": name, "error": err}))
		}
		return
	}
	if !buf.DiskChanged(path) {
		// Our own save, or a change that doesn't affect the bytes we hold.
		return
	}
	if buf.Dirty {
		a.StatusWarn(i18n.Format("status.changedOnDiskYouHaveUnsavedChanges", i18n.Args{"name": name}))
		return
	}
	if limit := a.Settings.Editor.AutoReloadMaxBytes(); limit > 0 && info.Size() > limit {
		if a.largeFiles.stale == nil {
			a.largeFiles.stale = make(map[string]bool)
		}
		a.largeFiles.stale[path] = true
		a.SyncReloadSegment()
		return
	}
	a.reloadFile(path)
}

func (a *App) reloadFile(path string) {
	reloaded := false
	for _, group := range a.editorGroups() {
		buf := group.BufferForPath(path)
		external := buf != nil && buf.DiskChanged(path)
		if group.ReloadFile(path) {
			if external {
				a.reloadDebugSource(path, buf)
			} else {
				a.resetDebugSource(path, buf)
			}
			reloaded = true
			break
		}
	}
	if !reloaded {
		return
	}
	delete(a.largeFiles.stale, path)
	a.SyncReloadSegment()
	a.RequestGitGutterForActiveFile()
	a.RefreshSymbols()
}

// HandleExplorerDirChanged re-reads the explorer tree after its backing
// filesystem changed. Reload preserves expansion state and selection.
func (a *App) HandleExplorerDirChanged(dir string) {
	a.invalidateRepositoryPath(dir, RepositoryWorktree)
	if a.Explorer != nil {
		a.Explorer.Reload()
		a.SyncWatched()
	}
}
