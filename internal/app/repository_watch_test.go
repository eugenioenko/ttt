package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/git"
	"github.com/eugenioenko/ttt/v2/internal/watcher"
)

type testWatchRepository struct {
	testSCMRepository
	paths []string
}

func (r testWatchRepository) WatchPaths() []string { return r.paths }

func TestRepositoryWatchPathsReturnOncePerRepository(t *testing.T) {
	root := t.TempDir()
	repo := testWatchRepository{
		testSCMRepository: testSCMRepository{root: root},
		paths:             []string{root + "/.git/index", root + "/.git/HEAD"},
	}
	s := NewRepositoryState(nil, []string{root})
	s.lastGroups = map[string]changesGroup{root: {Dir: root, Repository: repo}}
	s.repositories[root] = repo

	if got := s.WatchPaths(); !reflect.DeepEqual(got, repo.paths) {
		t.Fatalf("watch paths = %v, want %v", got, repo.paths)
	}
}

func TestRepositoryWatchPathsSkipRepositoriesWithoutMetadata(t *testing.T) {
	root := t.TempDir()
	s := NewRepositoryState(nil, []string{root})
	s.lastGroups = map[string]changesGroup{root: {Dir: root, Repository: testSCMRepository{root: root}}}

	if got := s.WatchPaths(); len(got) != 0 {
		t.Fatalf("watch paths = %v, want none", got)
	}
}

func TestMetadataCommitRefreshesHiddenChanges(t *testing.T) {
	for _, kind := range []string{"normal", "linked", "separate"} {
		t.Run(kind, func(t *testing.T) {
			base := canonicalTestPath(t, t.TempDir())
			root := filepath.Join(base, "repo")
			requireNoError(t, os.Mkdir(root, 0700))
			args := []string{"init", "-q", "-b", "main"}
			if kind == "separate" {
				args = append(args, "--separate-git-dir", filepath.Join(base, "metadata"))
			}
			runTreeGit(t, root, args...)
			runTreeGit(t, root, "config", "user.name", "Test")
			runTreeGit(t, root, "config", "user.email", "test@example.com")
			runTreeGit(t, root, "config", "commit.gpgsign", "false")
			requireNoError(t, os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("initial\n"), 0600))
			runTreeGit(t, root, "add", ".")
			runTreeGit(t, root, "commit", "-qm", "initial")
			if kind == "linked" {
				linked := filepath.Join(base, "linked")
				runTreeGit(t, root, "worktree", "add", "-q", "-b", "linked", linked)
				root = linked
			}
			requireNoError(t, os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("changed\n"), 0600))
			cp := NewChangesPanelWithProvider(git.Provider{}, root)
			state, scheduler, poster := testRepositoryState(cp, root)
			t.Cleanup(state.Close)
			state.RefreshNow(RepositoryWorktree)
			state.HandleStatus(poster.await(t).(*RepositoryStatusResult))
			if cp.TotalChanges() != 1 {
				t.Fatalf("initial changes=%d", cp.TotalChanges())
			}
			a := buildTestApp(t, config.DefaultSettings())
			a.Repository.Close()
			a.Repository = state
			t.Cleanup(a.CloseTasks)
			t.Cleanup(a.EditorGroup.CloseAllTabs)
			events := make(chan string, 32)
			w, err := watcher.New(func(path string) { events <- path }, nil, nil)
			requireNoError(t, err)
			t.Cleanup(func() { _ = w.Close() })
			a.Watcher = w
			a.SyncWatched()
			runTreeGit(t, root, "commit", "-qam", "external commit")
			before := state.requested
			select {
			case path := <-events:
				a.HandleFileChanged(path)
			case <-time.After(5 * time.Second):
				t.Fatal("commit produced no watched metadata event")
			}
			if state.requested != before+1 {
				t.Fatal("metadata event did not invalidate repository")
			}
			scheduler.latest(t).fire()
			state.HandleDebounce(poster.await(t).(*repositoryDebounceTick))
			state.HandleStatus(poster.await(t).(*RepositoryStatusResult))
			if cp.TotalChanges() != 0 {
				t.Fatalf("external commit left %d changes", cp.TotalChanges())
			}
			if state.visible || state.pollTimer != nil {
				t.Fatal("hidden refresh relied on polling")
			}
		})
	}
}

func TestRepositoryMetadataInvalidationRejectsUnregisteredPaths(t *testing.T) {
	root := canonicalTestPath(t, t.TempDir())
	metadata := filepath.Join(canonicalTestPath(t, t.TempDir()), "index")
	s, _, _ := testRepositoryState(nil, root)
	t.Cleanup(s.Close)
	s.repositories[root] = testWatchRepository{testSCMRepository: testSCMRepository{root: root}, paths: []string{metadata}}
	for _, path := range []string{filepath.Dir(metadata), metadata + ".lock", filepath.Join(filepath.Dir(metadata), "other")} {
		s.InvalidatePath(path, RepositoryWorktree)
		if s.requested != 0 {
			t.Fatalf("unregistered path invalidated repository: %s", path)
		}
	}
	s.InvalidatePath(metadata, RepositoryWorktree)
	if s.requested != 1 {
		t.Fatal("registered metadata path did not invalidate repository")
	}
}
