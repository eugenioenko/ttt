package app

import (
	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/watcher"

	"github.com/gdamore/tcell/v3"
)

type worktreeWatchHealth struct{ Healthy bool }

// syncWorktreeWatcher starts or stops the working-tree watcher to match
// git.watchWorktree. Without it, edits to files that are not open only reach
// Changes through the poll.
func (a *App) syncWorktreeWatcher(enabled bool) {
	if a == nil || a.Repository == nil {
		return
	}
	if !enabled {
		a.stopWorktreeWatcher()
		return
	}
	if a.TreeWatcher != nil || a.Screen == nil {
		return
	}
	tw, err := watcher.NewTree(
		func(root string) { a.postRepositoryInvalidation(root, RepositoryWorktree) },
		func(healthy bool) {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&worktreeWatchHealth{Healthy: healthy}))
		},
		func(root string, rels []string) map[string]bool { return git.IgnoredFiles(root, rels) },
	)
	if err != nil {
		return
	}
	a.TreeWatcher = tw
	tw.Sync(a.Repository.WorktreeRoots())
}

func (a *App) stopWorktreeWatcher() {
	if a.TreeWatcher == nil {
		return
	}
	_ = a.TreeWatcher.Close()
	a.TreeWatcher = nil
	a.Repository.SetWorktreeWatched(false)
}

func (a *App) handleWorktreeWatchHealth(v *worktreeWatchHealth) {
	if a.TreeWatcher != nil {
		a.Repository.SetWorktreeWatched(v.Healthy)
	}
}
