package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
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
