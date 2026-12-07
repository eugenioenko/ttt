package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRepositoryWatchPathsCoverHeadIndexAndReflogs(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "tracked.txt", "initial\n")
	gitRun(t, dir, "add", "tracked.txt")
	gitRun(t, dir, "commit", "-m", "initial")

	paths := (repository{root: dir}).WatchPaths()
	gitDir := filepath.Join(dir, ".git")
	for _, want := range []string{
		filepath.Join(gitDir, "index"),
		filepath.Join(gitDir, "HEAD"),
		filepath.Join(gitDir, "logs", "HEAD"),
		filepath.Join(gitDir, "packed-refs"),
		filepath.Join(gitDir, "refs", "heads", headBranch(t, gitDir)),
	} {
		if !slices.Contains(paths, want) {
			t.Fatalf("watch paths %v missing %s", paths, want)
		}
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			t.Fatalf("watch path %q is not absolute", path)
		}
	}
}

func TestRepositoryWatchPathsFollowLinkedWorktreeGitDir(t *testing.T) {
	repo := setupTestRepo(t)
	writeFile(t, repo, "tracked.txt", "initial\n")
	gitRun(t, repo, "add", "tracked.txt")
	gitRun(t, repo, "commit", "-m", "initial")

	linkedBase := canonicalTestPath(t, t.TempDir())
	linked := filepath.Join(linkedBase, "linked")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "linkedbranch", linked)

	paths := canonicalWatchPaths(t, (repository{root: linked}).WatchPaths())
	gitDir := linkedGitDir(t, linked)
	if !slices.Contains(paths, filepath.Join(gitDir, "index")) {
		t.Fatalf("watch paths %v missing linked worktree index under %s", paths, gitDir)
	}
	commonDir := canonicalTestPath(t, filepath.Join(repo, ".git"))
	if !slices.Contains(paths, filepath.Join(commonDir, "packed-refs")) {
		t.Fatalf("watch paths %v missing shared packed-refs under %s", paths, commonDir)
	}
	if !slices.Contains(paths, filepath.Join(commonDir, "refs", "heads", "linkedbranch")) {
		t.Fatalf("watch paths %v missing linked branch ref under %s", paths, commonDir)
	}
}

func TestRepositoryWatchPathsSkipDetachedHeadRef(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "tracked.txt", "initial\n")
	gitRun(t, dir, "add", "tracked.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	gitRun(t, dir, "checkout", "-q", "--detach")

	paths := (repository{root: dir}).WatchPaths()
	gitDir := filepath.Join(dir, ".git")
	if !slices.Contains(paths, filepath.Join(gitDir, "HEAD")) {
		t.Fatalf("watch paths %v missing detached HEAD", paths)
	}
	for _, path := range paths {
		if filepath.Dir(path) == filepath.Join(gitDir, "refs", "heads") {
			t.Fatalf("watch paths %v contain a branch ref for a detached HEAD", paths)
		}
	}
}

func canonicalWatchPaths(t *testing.T, paths []string) []string {
	t.Helper()
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		out = append(out, filepath.Join(canonicalTestPath(t, filepath.Dir(path)), filepath.Base(path)))
	}
	return out
}

func headBranch(t *testing.T, gitDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "ref: refs/heads/")
	if !ok {
		t.Fatalf("HEAD = %q, want a branch ref", data)
	}
	return ref
}

// linkedGitDir reads the gitdir pointer a linked worktree keeps in its .git file.
func linkedGitDir(t *testing.T, worktree string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(worktree, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok {
		t.Fatalf("linked worktree .git = %q, want gitdir pointer", data)
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(worktree, dir)
	}
	return canonicalTestPath(t, filepath.Clean(dir))
}
