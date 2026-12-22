package app

import (
	"os"
	"path/filepath"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/watcher"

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
// goroutine, so they only post an event; reconciliation happens on the main
// loop. a.Screen is read at call time so it is safe even if the screen is
// wired up after Init.
func (a *App) StartWatcher() {
	a.startWatcher(watcher.New)
}

func (a *App) startWatcher(newWatcher func(func(string), func(string)) (*watcher.Watcher, error)) {
	w, err := newWatcher(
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
	)
	if err != nil {
		a.LogOutput("warn", "watcher", err.Error())
		return
	}
	a.Watcher = w
	a.syncThemeWatch()
}

// SyncWatched runs on input events, so the active theme path is resolved separately.
func (a *App) SyncWatched() {
	if a.Watcher == nil {
		return
	}
	var paths []string
	if a.themeReload.path != "" {
		// Let an open tab's spelling of the same path take precedence.
		paths = append(paths, a.themeReload.path)
	}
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

type themeReloadState struct {
	name, path   string
	pickerOpen   bool
	deferredPath string
	warning      string
}

func (a *App) syncThemeWatch() {
	if a.Watcher == nil || a.Settings == nil {
		return
	}
	name := ""
	if a.Settings.Appearance.ThemeAutoReload {
		name = a.Settings.Theme
	}
	if name == a.themeReload.name && (name == "" || a.themeReload.path != "") {
		return
	}
	a.themeReload.name = name
	if path, _ := config.ExternalThemePath(name); path != a.themeReload.path {
		a.themeReload.path = path
		a.SyncWatched()
	}
}

func (a *App) isWatchedTheme(path string) bool {
	return a.themeReload.path != "" && samePath(path, a.themeReload.path)
}

func (a *App) finishThemePicker(selected string) {
	a.themeReload.pickerOpen = false
	path := a.themeReload.deferredPath
	a.themeReload.deferredPath = ""
	if path != "" && selected != a.themeReload.name && a.isWatchedTheme(path) {
		a.reloadActiveTheme(false)
	}
}

// HandleFileChanged reconciles an open buffer with a change detected on disk.
// A clean buffer is reloaded silently up to the size limit; a buffer with unsaved edits is left
// untouched (the save path still guards against clobbering) and the user is
// warned. The recorded disk state of a dirty buffer is deliberately not
// updated, so the save-time conflict check keeps working.
func (a *App) HandleFileChanged(path string) {
	if a.isWatchedTheme(path) {
		if a.themeReload.pickerOpen {
			a.themeReload.deferredPath = path
		} else {
			a.reloadActiveTheme(false)
		}
	}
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
			// A generator may recreate the active theme after deleting it.
			if a.Watcher != nil && !a.isWatchedTheme(path) {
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
