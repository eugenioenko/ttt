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
			if wantBackoff := !tc.restart; (a.fswatch.backoff > 0) != wantBackoff {
				t.Fatalf("backoff = %s, want retry later = %v", a.fswatch.backoff, wantBackoff)
			}
			if s.dirty&RepositoryWorktree == 0 {
				t.Fatal("exit did not refresh status")
			}
		})
	}
}

func TestFSWatchEarlyExitRetriesWithGrowingDelay(t *testing.T) {
	s, _, _ := testRepositoryState(nil, "/repo")
	a := &App{Repository: s}
	var delays []time.Duration
	for range 7 {
		a.fswatch.watch = &watcher.FSWatch{}
		a.fswatch.roots = "/repo"
		a.fswatch.started = time.Now()
		a.handleFSWatchExited(&fswatchExited{Gen: a.fswatch.gen})
		delays = append(delays, a.fswatch.backoff)
	}
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	for i := range want {
		if delays[i] != want[i] {
			t.Fatalf("retry delays = %v, want %v", delays, want)
		}
	}

	a.handleFSWatchRetry(&fswatchRetry{Gen: a.fswatch.gen - 1})
	if a.fswatch.roots == "" {
		t.Fatal("stale retry restarted the watch")
	}
	a.handleFSWatchRetry(&fswatchRetry{Gen: a.fswatch.gen})
	if a.fswatch.roots != "" {
		t.Fatal("retry did not restart the watch")
	}
}
