package app

import (
	"os/exec"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/watcher"

	"github.com/gdamore/tcell/v3"
)

type fswatchState struct {
	detected bool
	mode     string
	bin      string
	watch    *watcher.FSWatch
	roots    string
	gen      uint64
	started  time.Time
	backoff  time.Duration
}

// fswatchRestartAfter separates an fswatch that ended after running, such as
// on an event queue overflow, from one that fails early and would otherwise
// restart in a loop; an early exit is retried with a growing delay instead.
const (
	fswatchRestartAfter = 30 * time.Second
	fswatchMaxBackoff   = 10 * time.Minute
)

type fswatchExited struct{ Gen uint64 }

type fswatchRetry struct{ Gen uint64 }

func resolveFSWatch(mode string, lookPath func(string) (string, error)) (bin string, missing bool) {
	if mode == config.GitFSWatchOff {
		return "", false
	}
	path, err := lookPath("fswatch")
	if err != nil {
		return "", mode == config.GitFSWatchOn
	}
	return path, false
}

// applyFSWatchMode detects fswatch for git.fswatch. Without it, edits to files
// that are not open only reach Changes through the poll.
func (a *App) applyFSWatchMode(mode string) {
	if a.fswatch.detected && a.fswatch.mode == mode {
		return
	}
	a.stopFSWatch()
	bin, missing := resolveFSWatch(mode, exec.LookPath)
	a.fswatch = fswatchState{detected: true, mode: mode, bin: bin, gen: a.fswatch.gen}
	if missing {
		a.StatusWarn(i18n.Text("status.fswatchNotFound"))
	}
	a.syncFSWatch()
}

// syncFSWatch restarts fswatch when the repository roots change.
func (a *App) syncFSWatch() {
	if a.fswatch.bin == "" || a.Screen == nil || a.Repository == nil {
		return
	}
	roots := a.Repository.WorktreeRoots()
	key := strings.Join(roots, "\x00")
	if key == a.fswatch.roots {
		return
	}
	a.stopFSWatch()
	a.fswatch.roots = key
	if len(roots) == 0 {
		return
	}
	gen := a.fswatch.gen
	screen := a.Screen
	watch, err := watcher.StartFSWatch(a.fswatch.bin, roots,
		func() { a.postRepositoryInvalidation("", RepositoryWorktree) },
		func(error) { _ = screen.PostEvent(tcell.NewEventInterrupt(&fswatchExited{Gen: gen})) },
	)
	if err != nil {
		return
	}
	a.fswatch.watch = watch
	a.fswatch.started = time.Now()
	a.Repository.SetWorktreeWatched(true)
}

func (a *App) stopFSWatch() {
	a.fswatch.gen++
	if a.fswatch.watch == nil {
		return
	}
	a.fswatch.watch.Close()
	a.fswatch.watch = nil
	a.Repository.SetWorktreeWatched(false)
}

func (a *App) handleFSWatchExited(v *fswatchExited) {
	if v.Gen != a.fswatch.gen || a.fswatch.watch == nil {
		return
	}
	a.fswatch.watch = nil
	a.Repository.SetWorktreeWatched(false)
	a.Repository.InvalidateAll(RepositoryWorktree)
	if time.Since(a.fswatch.started) >= fswatchRestartAfter {
		a.fswatch.backoff = 0
		a.fswatch.roots = ""
		return
	}
	a.fswatch.backoff = min(max(2*a.fswatch.backoff, fswatchRestartAfter), fswatchMaxBackoff)
	if screen := a.Screen; screen != nil {
		gen := a.fswatch.gen
		time.AfterFunc(a.fswatch.backoff, func() {
			_ = screen.PostEvent(tcell.NewEventInterrupt(&fswatchRetry{Gen: gen}))
		})
	}
}

func (a *App) handleFSWatchRetry(v *fswatchRetry) {
	if v.Gen != a.fswatch.gen || a.fswatch.watch != nil {
		return
	}
	a.fswatch.roots = ""
	a.syncFSWatch()
}
