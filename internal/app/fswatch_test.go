package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/watcher"
)

func TestResolveFSWatch(t *testing.T) {
	found := func(string) (string, error) { return "/bin/fswatch", nil }
	missing := func(string) (string, error) { return "", errors.New("not found") }
	for _, tc := range []struct {
		mode        string
		lookPath    func(string) (string, error)
		bin         string
		warnMissing bool
	}{
		{config.GitFSWatchAuto, found, "/bin/fswatch", false},
		{config.GitFSWatchAuto, missing, "", false},
		{config.GitFSWatchOn, found, "/bin/fswatch", false},
		{config.GitFSWatchOn, missing, "", true},
		{config.GitFSWatchOff, found, "", false},
	} {
		bin, warn := resolveFSWatch(tc.mode, tc.lookPath)
		if bin != tc.bin || warn != tc.warnMissing {
			t.Errorf("%s: got (%q, %v), want (%q, %v)", tc.mode, bin, warn, tc.bin, tc.warnMissing)
		}
	}
}

func TestRepositoryWorktreeWatchSlowsPollUntilWatchingStops(t *testing.T) {
	s, scheduler, poster := testRepositoryState(nil, "/repo")
	s.dirty = RepositoryWorktree
	s.readStatus = func(_ context.Context, _ []string, seq uint64) *RepositoryStatusResult {
		return repositoryResult(seq, "/repo", "head")
	}
	s.SetVisible(true)
	s.HandleStatus(poster.await(t).(*RepositoryStatusResult))
	normal := scheduler.latest(t)

	s.SetWorktreeWatched(true)
	if watched := scheduler.latest(t); !normal.stopped || watched.wait != repositoryWatchedPollWait {
		t.Fatalf("watched poll wait = %s, want %s", watched.wait, repositoryWatchedPollWait)
	}
	s.SetPollInterval(2 * time.Minute)
	if got := scheduler.latest(t).wait; got != 2*time.Minute {
		t.Fatalf("watched poll ignored a longer interval: %s", got)
	}
	s.SetPollInterval(5 * time.Second)
	s.SetWorktreeWatched(false)
	if got := scheduler.latest(t).wait; got != 5*time.Second {
		t.Fatalf("unwatched poll wait = %s, want 5s", got)
	}
}

func TestFSWatchExitRestartsOnlyAfterRunning(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ran     time.Duration
		restart bool
	}{
		{"overflow after running", time.Minute, true},
		{"failure at startup", time.Second, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := testRepositoryState(nil, "/repo")
			s.SetWorktreeWatched(true)
			a := &App{Repository: s}
			a.fswatch = fswatchState{watch: &watcher.FSWatch{}, roots: "/repo", gen: 3, started: time.Now().Add(-tc.ran)}

			a.handleFSWatchExited(&fswatchExited{Gen: 2})
			if a.fswatch.watch == nil {
				t.Fatal("stale exit cleared the current watch")
			}
			a.handleFSWatchExited(&fswatchExited{Gen: 3})
			if a.fswatch.watch != nil || s.worktreeWatched {
				t.Fatal("exit kept the watch or the slow poll")
			}
			if restart := a.fswatch.roots == ""; restart != tc.restart {
				t.Fatalf("restart = %v, want %v", restart, tc.restart)
			}
			if s.dirty&RepositoryWorktree == 0 {
				t.Fatal("exit did not refresh status")
			}
		})
	}
}
