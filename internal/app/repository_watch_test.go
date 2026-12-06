package app

import (
	"reflect"
	"testing"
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
