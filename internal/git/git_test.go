package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// FormatRelativeTime
// ---------------------------------------------------------------------------

func TestFormatRelativeTime(t *testing.T) {
	tests := []struct {
		name   string
		offset time.Duration
		want   string
	}{
		// just now
		{"zero seconds", 0, "just now"},
		{"30 seconds ago", 30 * time.Second, "just now"},
		{"59 seconds ago", 59 * time.Second, "just now"},

		// minutes
		{"1 minute ago", 1 * time.Minute, "1 minute ago"},
		{"2 minutes ago", 2 * time.Minute, "2 minutes ago"},
		{"30 minutes ago", 30 * time.Minute, "30 minutes ago"},
		{"59 minutes ago", 59 * time.Minute, "59 minutes ago"},

		// hours
		{"1 hour ago", 1 * time.Hour, "1 hour ago"},
		{"2 hours ago", 2 * time.Hour, "2 hours ago"},
		{"12 hours ago", 12 * time.Hour, "12 hours ago"},
		{"23 hours ago", 23 * time.Hour, "23 hours ago"},

		// days
		{"1 day ago", 24 * time.Hour, "1 day ago"},
		{"2 days ago", 2 * 24 * time.Hour, "2 days ago"},
		{"7 days ago", 7 * 24 * time.Hour, "7 days ago"},
		{"29 days ago", 29 * 24 * time.Hour, "29 days ago"},

		// months
		{"30 days = 1 month", 30 * 24 * time.Hour, "1 month ago"},
		{"45 days = 1 month", 45 * 24 * time.Hour, "1 month ago"},
		{"60 days = 2 months", 60 * 24 * time.Hour, "2 months ago"},
		{"150 days = 5 months", 150 * 24 * time.Hour, "5 months ago"},
		{"364 days = 12 months", 364 * 24 * time.Hour, "12 months ago"},

		// years
		{"365 days = 1 year", 365 * 24 * time.Hour, "1 year ago"},
		{"730 days = 2 years", 730 * 24 * time.Hour, "2 years ago"},
		{"1825 days = 5 years", 1825 * 24 * time.Hour, "5 years ago"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatRelativeTime(time.Now().Add(-tt.offset))
			if got != tt.want {
				t.Errorf("FormatRelativeTime(now - %v) = %q, want %q", tt.offset, got, tt.want)
			}
		})
	}
}

func TestFormatRelativeTimeBoundary(t *testing.T) {
	// Boundary: exactly at minute threshold should not be "just now"
	got := FormatRelativeTime(time.Now().Add(-time.Minute))
	if got != "1 minute ago" {
		t.Errorf("FormatRelativeTime(now - 1m) = %q, want %q", got, "1 minute ago")
	}

	// Boundary: exactly at hour threshold
	got = FormatRelativeTime(time.Now().Add(-time.Hour))
	if got != "1 hour ago" {
		t.Errorf("FormatRelativeTime(now - 1h) = %q, want %q", got, "1 hour ago")
	}
}

// ---------------------------------------------------------------------------
// Helper: set up a temporary git repo
// ---------------------------------------------------------------------------

func setupTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	cmds := [][]string{
		{"git", "init"},
		{"git", "config", "user.email", "test@test.com"},
		{"git", "config", "user.name", "Test User"},
	}
	for _, args := range cmds {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("setup %v failed: %v\n%s", args, err, out)
		}
	}
	return dir
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

func TestShowIndexFileBytesContextUsesExplicitStageZero(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "2:notes.txt", "stage zero\n")
	gitRun(t, dir, "add", "--", "2:notes.txt")

	got, err := ShowIndexFileBytesContext(context.Background(), dir, "2:notes.txt", 0)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "stage zero\n" {
		t.Fatalf("index content = %q", got)
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupPartiallyStagedRepo(t *testing.T) string {
	t.Helper()
	dir := setupTestRepo(t)
	writeFile(t, dir, "notes.txt", "one\ntwo\nthree\n")
	gitRun(t, dir, "add", "notes.txt")
	gitRun(t, dir, "commit", "-qm", "init")
	writeFile(t, dir, "notes.txt", "ONE\ntwo\nthree\n")
	gitRun(t, dir, "add", "notes.txt")
	writeFile(t, dir, "notes.txt", "ONE\ntwo\nTHREE\n")
	return dir
}

func TestDiffWorktreeFileShowsOnlyUnstagedChanges(t *testing.T) {
	dir := setupPartiallyStagedRepo(t)
	out, err := DiffWorktreeFile(dir, "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "+THREE") || strings.Contains(out, "-one") {
		t.Fatalf("worktree diff = %q", out)
	}
}

func TestDiffWorktreeFileIsEmptyWhenEverythingIsStaged(t *testing.T) {
	dir := setupPartiallyStagedRepo(t)
	gitRun(t, dir, "add", "notes.txt")
	out, err := DiffWorktreeFile(dir, "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if out != "" {
		t.Fatalf("worktree diff of a fully staged file = %q, want empty", out)
	}
}

func TestDiffStagedFileShowsOnlyStagedChanges(t *testing.T) {
	dir := setupPartiallyStagedRepo(t)
	out, err := DiffStagedFile(dir, "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "-one") || !strings.Contains(out, "+ONE") || strings.Contains(out, "THREE") {
		t.Fatalf("staged diff = %q", out)
	}
}

func TestDiffStagedFileFollowsRename(t *testing.T) {
	dir := setupPartiallyStagedRepo(t)
	gitRun(t, dir, "commit", "-qam", "both")
	gitRun(t, dir, "mv", "notes.txt", "renamed.txt")
	out, err := DiffStagedFile(dir, "notes.txt", "renamed.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "rename from notes.txt") || !strings.Contains(out, "rename to renamed.txt") {
		t.Fatalf("staged rename diff = %q", out)
	}
}

func TestShowIndexFileContextReadsStagedContent(t *testing.T) {
	dir := setupPartiallyStagedRepo(t)
	got, err := ShowIndexFileContext(context.Background(), dir, "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got != "ONE\ntwo\nthree\n" {
		t.Fatalf("index content = %q", got)
	}
	if _, err := ShowIndexFileContext(context.Background(), dir, "missing.txt"); err == nil {
		t.Fatal("expected an error for a path not in the index")
	}
}

func TestIsUnmergedContextDetectsConflicts(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "f.txt", "base\n")
	gitRun(t, dir, "add", "f.txt")
	gitRun(t, dir, "commit", "-qm", "base")
	gitRun(t, dir, "checkout", "-q", "-b", "other")
	writeFile(t, dir, "f.txt", "other\n")
	gitRun(t, dir, "commit", "-qam", "other")
	gitRun(t, dir, "checkout", "-q", "-")
	writeFile(t, dir, "f.txt", "mine\n")
	writeFile(t, dir, "clean.txt", "clean\n")
	gitRun(t, dir, "add", "clean.txt")
	gitRun(t, dir, "commit", "-qam", "mine")
	if IsUnmergedContext(context.Background(), dir, "f.txt") {
		t.Fatal("unmerged before the merge")
	}
	if exec.Command("git", "-C", dir, "merge", "-q", "other").Run() == nil {
		t.Fatal("merge did not conflict")
	}
	if !IsUnmergedContext(context.Background(), dir, "f.txt") {
		t.Fatal("conflicted file not reported as unmerged")
	}
	inputs, err := (repository{root: dir}).ReadConflict(context.Background(), "f.txt")
	if err != nil || inputs.Base.Content != "base\n" || inputs.Current.Content != "mine\n" || inputs.Incoming.Content != "other\n" || inputs.Identity == "" {
		t.Fatalf("merge inputs = %+v, %v", inputs, err)
	}
	writeFile(t, dir, ".gitattributes", "f.txt conflict-marker-size=3\n")
	inputs, err = (repository{root: dir}).ReadConflict(context.Background(), "f.txt")
	if err != nil || inputs.MarkerSize != 3 {
		t.Fatal(inputs.MarkerSize, err)
	}
	writeFile(t, dir, ".gitattributes", "f.txt -merge\n")
	if _, err = (repository{root: dir}).ReadConflict(context.Background(), "f.txt"); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatal(err)
	}
	if IsUnmergedContext(context.Background(), dir, "clean.txt") {
		t.Fatal("clean file reported as unmerged")
	}
}

// ---------------------------------------------------------------------------
// StatusFiles
// ---------------------------------------------------------------------------

func TestStatusFilesEmpty(t *testing.T) {
	dir := setupTestRepo(t)
	// Empty repo with nothing staged or modified
	writeFile(t, dir, "initial.txt", "hello\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "init")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("expected no files, got %d: %+v", len(files), files)
	}
}

func TestStatusFilesContextHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := StatusFilesContext(ctx, setupTestRepo(t)); err == nil {
		t.Fatal("canceled status context returned success")
	}
}

func TestRevisionIdentityTracksHead(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "hello\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "init")
	initial := RevisionIdentity(dir)
	if initial == "" {
		t.Fatal("committed repository has an empty revision identity")
	}
	writeFile(t, dir, "next.txt", "next\n")
	gitRun(t, dir, "add", "next.txt")
	gitRun(t, dir, "commit", "-m", "next")
	if next := RevisionIdentity(dir); next == initial || next == "" {
		t.Fatalf("revision identity after commit = %q, initial = %q", next, initial)
	}
}

func TestRevisionIdentityAllowsUnbornRepository(t *testing.T) {
	dir := setupTestRepo(t)
	identity, err := RevisionIdentityContext(context.Background(), dir)
	if err != nil || identity != "" {
		t.Fatalf("unborn repository identity = (%q, %v), want empty success", identity, err)
	}
	if branch, err := BranchNameContext(context.Background(), dir); err != nil || branch == "" {
		t.Fatalf("unborn repository branch = (%q, %v), want symbolic branch", branch, err)
	}
}

func TestCheckoutNewBranch(t *testing.T) {
	dir := setupTestRepo(t)
	want := "feature/new-branch"

	if err := CheckoutNewBranch(dir, want); err != nil {
		t.Fatal(err)
	}
	if got := BranchName(dir); got != want {
		t.Fatalf("current branch = %q, want %q", got, want)
	}
}

func TestCheckoutNewBranchRejectsInvalidName(t *testing.T) {
	dir := setupTestRepo(t)
	before := BranchName(dir)

	if err := CheckoutNewBranch(dir, "invalid name"); err == nil {
		t.Fatal("expected invalid branch name to fail")
	}
	if got := BranchName(dir); got != before {
		t.Fatalf("current branch changed to %q after rejected branch name, want %q", got, before)
	}
}

func TestBranchesAndCheckoutBranch(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "initial\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	initial := BranchName(dir)

	gitRun(t, dir, "checkout", "-qb", "feature/topic")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/remoteonly", "HEAD")
	writeFile(t, dir, "topic.txt", "topic\n")
	gitRun(t, dir, "add", "topic.txt")
	gitRun(t, dir, "commit", "-m", "topic")

	branches, err := Branches(dir)
	if err != nil {
		t.Fatal(err)
	}
	FillBranchDetails(dir, branches)
	if len(branches) != 3 {
		t.Fatalf("Branches() = %v, want locals followed by the remote-only branch", branches)
	}
	if branches[2].Name != "origin/remoteonly" {
		t.Fatalf("Branches() = %v, want the remote-only branch last", branches)
	}
	byName := make(map[string]BranchInfo, len(branches))
	subjects := map[string]string{initial: "initial", "feature/topic": "topic", "origin/remoteonly": "initial"}
	for _, branch := range branches {
		byName[branch.Name] = branch
		if branch.Subject != subjects[branch.Name] || branch.LastCommit.IsZero() {
			t.Errorf("branch %q info = %+v, want subject %q and a commit time", branch.Name, branch, subjects[branch.Name])
		}
	}
	if info := byName["feature/topic"]; !info.Local || !info.Current || info.WorktreePath == "" || info.WorktreeDirty || info.SizeBytes == 0 {
		t.Errorf("feature/topic info = %+v, want the current clean branch in the main worktree with on-disk size", info)
	}
	if info := byName[initial]; !info.Local || info.Current || info.WorktreePath != "" || info.SizeBytes != 0 {
		t.Errorf("%s info = %+v, want a non-current local branch outside any worktree with no unique objects", initial, info)
	}
	if info := byName["origin/remoteonly"]; info.Local || info.Current {
		t.Errorf("origin/remoteonly info = %+v, want a non-local branch", info)
	}

	if err := CheckoutBranch(dir, initial); err != nil {
		t.Fatal(err)
	}
	if got := BranchName(dir); got != initial {
		t.Fatalf("current branch = %q, want %q", got, initial)
	}

	if err := CheckoutBranch(dir, "origin/remoteonly"); err != nil {
		t.Fatal(err)
	}
	if got := BranchName(dir); got != "remoteonly" {
		t.Fatalf("current branch = %q, want created local %q", got, "remoteonly")
	}

	if err := CheckoutBranch(dir, "missing-branch"); err == nil {
		t.Fatal("expected checkout of a missing branch to fail")
	}
	if got := BranchName(dir); got != "remoteonly" {
		t.Fatalf("current branch changed to %q after failed checkout", got)
	}
}

func TestBranchesWorktreeDirtyAndSize(t *testing.T) {
	repo := setupTestRepo(t)
	writeFile(t, repo, "initial.txt", "initial\n")
	gitRun(t, repo, "add", "initial.txt")
	gitRun(t, repo, "commit", "-m", "initial")
	initial := BranchName(repo)

	linked := filepath.Join(t.TempDir(), "linked")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "wtbranch", linked)
	writeFile(t, linked, "initial.txt", "dirty\n")

	branches, err := Branches(repo)
	if err != nil {
		t.Fatal(err)
	}
	FillBranchDetails(repo, branches)

	byName := make(map[string]BranchInfo, len(branches))
	for _, branch := range branches {
		byName[branch.Name] = branch
	}
	if info := byName["wtbranch"]; !info.WorktreeDirty || info.SizeBytes == 0 {
		t.Errorf("wtbranch info = %+v, want a dirty worktree with on-disk size", info)
	} else if canonicalTestPath(t, info.WorktreePath) != canonicalTestPath(t, linked) {
		t.Errorf("wtbranch worktree = %q, want %q", info.WorktreePath, linked)
	}
	if info := byName[initial]; info.WorktreeDirty || info.SizeBytes == 0 {
		t.Errorf("%s info = %+v, want the clean main worktree with on-disk size", initial, info)
	}
}

func TestBranchesWorktreeUnknownStatus(t *testing.T) {
	repo := setupTestRepo(t)
	writeFile(t, repo, "initial.txt", "initial\n")
	gitRun(t, repo, "add", "initial.txt")
	gitRun(t, repo, "commit", "-m", "initial")

	linked := filepath.Join(t.TempDir(), "linked")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "wtbranch", linked)
	if err := os.RemoveAll(linked); err != nil {
		t.Fatal(err)
	}

	branches, err := Branches(repo)
	if err != nil {
		t.Fatal(err)
	}
	FillBranchDetails(repo, branches)
	for _, branch := range branches {
		if branch.Name == "wtbranch" {
			if !branch.WorktreeUnknown {
				t.Errorf("wtbranch info = %+v, want unknown status for the removed worktree", branch)
			}
			return
		}
	}
	t.Fatalf("Branches() = %v, missing wtbranch", branches)
}

func TestParseWorktreePorcelainZ(t *testing.T) {
	out := "worktree /tmp/wt\nline\x00HEAD " + strings.Repeat("a", 40) + "\x00branch refs/heads/topic\x00\x00worktree /tmp/main\x00HEAD " + strings.Repeat("b", 40) + "\x00branch refs/heads/main\x00\x00"
	paths := parseWorktreePorcelain(out)
	if paths["topic"] != "/tmp/wt\nline" {
		t.Errorf("topic path = %q, want the newline-containing path intact", paths["topic"])
	}
	if paths["main"] != "/tmp/main" {
		t.Errorf("main path = %q, want /tmp/main", paths["main"])
	}
}

func TestParseWorktreePorcelainPlainFallback(t *testing.T) {
	out := "worktree /tmp/wt\nline\nHEAD " + strings.Repeat("a", 40) + "\nbranch refs/heads/topic\n\nworktree /tmp/main\nHEAD " + strings.Repeat("b", 40) + "\nbranch refs/heads/main\n"
	paths := parseWorktreePorcelain(out)
	if paths["topic"] != "/tmp/wt\nline" {
		t.Errorf("topic path = %q, want the newline-containing path reassembled", paths["topic"])
	}
	if paths["main"] != "/tmp/main" {
		t.Errorf("main path = %q, want /tmp/main", paths["main"])
	}
}

func TestParseWorktreePlainRejectsFakeHeadInPath(t *testing.T) {
	out := "worktree /tmp/wt\nHEAD " + strings.Repeat("a", 40) + "\nrest\nHEAD " + strings.Repeat("b", 40) + "\nbranch refs/heads/topic\n"
	paths := parseWorktreePorcelain(out)
	if _, found := paths["topic"]; found {
		t.Errorf("paths = %v, want the ambiguous record dropped instead of mapping a truncated path", paths)
	}
}

func TestParseWorktreePlainFakeBranchDoesNotOverwrite(t *testing.T) {
	out := "worktree /tmp/main\nHEAD " + strings.Repeat("b", 40) + "\nbranch refs/heads/master\n\nworktree /tmp/wt\nHEAD " + strings.Repeat("0", 40) + "\nbranch refs/heads/master\nHEAD " + strings.Repeat("c", 40) + "\nbranch refs/heads/newline-test\n"
	paths := parseWorktreePorcelain(out)
	if paths["master"] != "/tmp/main" {
		t.Errorf("master path = %q, want /tmp/main untouched by the ambiguous record", paths["master"])
	}
	if _, found := paths["newline-test"]; found {
		t.Errorf("paths = %v, want the ambiguous record dropped", paths)
	}
}

func TestParseWorktreePlainBlankLineInPath(t *testing.T) {
	out := "worktree /tmp/main\nHEAD " + strings.Repeat("b", 40) + "\nbranch refs/heads/master\n\nworktree /tmp/wt\nHEAD " + strings.Repeat("0", 40) + "\nbranch refs/heads/master\n\nrest\nHEAD " + strings.Repeat("c", 40) + "\nbranch refs/heads/newline-test\n"
	paths := parseWorktreePorcelain(out)
	if paths["master"] != "/tmp/main" {
		t.Errorf("master path = %q, want /tmp/main untouched by the ambiguous record", paths["master"])
	}
	if _, found := paths["newline-test"]; found {
		t.Errorf("paths = %v, want the ambiguous record dropped", paths)
	}
}

func TestCheckoutBranchRemoteOnlyRefspecMismatch(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "origin.git")
	gitRun(t, root, "init", "--bare", "-q", bare)
	work := filepath.Join(root, "work")
	gitRun(t, root, "clone", "-q", bare, work)
	gitRun(t, work, "config", "user.email", "test@test.com")
	gitRun(t, work, "config", "user.name", "Test User")
	writeFile(t, work, "initial.txt", "initial\n")
	gitRun(t, work, "add", "initial.txt")
	gitRun(t, work, "commit", "-m", "initial")
	initial := BranchName(work)
	gitRun(t, work, "push", "-q", "origin", "HEAD:"+initial)

	gitRun(t, work, "checkout", "-qb", "topic")
	writeFile(t, work, "topic.txt", "topic\n")
	gitRun(t, work, "add", "topic.txt")
	gitRun(t, work, "commit", "-m", "topic")
	gitRun(t, work, "push", "-q", "-u", "origin", "topic")
	gitRun(t, work, "checkout", "-q", initial)
	gitRun(t, work, "branch", "-D", "topic")
	gitRun(t, work, "config", "remote.origin.fetch", "refs/heads/"+initial+":refs/remotes/origin/"+initial)
	gitRun(t, work, "fetch", "-q", "origin", "topic:refs/remotes/origin/topic")

	err := CheckoutBranch(work, "origin/topic")
	branches, branchesErr := Branches(work)
	if branchesErr != nil {
		t.Fatal(branchesErr)
	}
	for _, branch := range branches {
		if branch.Name == "topic" && branch.Local {
			if err != nil {
				t.Fatalf("local topic created despite tracked checkout error: %v", err)
			}
			if branch.Upstream != "origin/topic" {
				t.Fatalf("local topic upstream = %q, want origin/topic (never created untracked)", branch.Upstream)
			}
			return
		}
	}
	if err == nil {
		t.Fatal("CheckoutBranch succeeded but no local topic exists")
	}
	if got := BranchName(work); got != initial {
		t.Fatalf("current branch = %q, want %q after failed checkout", got, initial)
	}
}

func TestCheckoutBranchRemoteOnlySetsUpstream(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "origin.git")
	gitRun(t, root, "init", "--bare", "-q", bare)
	work := filepath.Join(root, "work")
	gitRun(t, root, "clone", "-q", bare, work)
	gitRun(t, work, "config", "user.email", "test@test.com")
	gitRun(t, work, "config", "user.name", "Test User")
	writeFile(t, work, "initial.txt", "initial\n")
	gitRun(t, work, "add", "initial.txt")
	gitRun(t, work, "commit", "-m", "initial")
	initial := BranchName(work)
	gitRun(t, work, "push", "-q", "origin", "HEAD:"+initial)

	gitRun(t, work, "checkout", "-qb", "topic")
	writeFile(t, work, "topic.txt", "topic\n")
	gitRun(t, work, "add", "topic.txt")
	gitRun(t, work, "commit", "-m", "topic")
	gitRun(t, work, "push", "-q", "-u", "origin", "topic")
	gitRun(t, work, "checkout", "-q", initial)
	gitRun(t, work, "branch", "-D", "topic")
	gitRun(t, work, "config", "branch.autoSetupMerge", "false")

	if err := CheckoutBranch(work, "origin/topic"); err != nil {
		t.Fatal(err)
	}
	if got := BranchName(work); got != "topic" {
		t.Fatalf("current branch = %q, want topic", got)
	}
	branches, err := Branches(work)
	if err != nil {
		t.Fatal(err)
	}
	for _, branch := range branches {
		if branch.Name == "topic" {
			if branch.Upstream != "origin/topic" {
				t.Errorf("topic upstream = %q, want origin/topic", branch.Upstream)
			}
			return
		}
	}
	t.Fatalf("Branches() = %v, missing topic", branches)
}

func TestBranchNameWithSameNamedTag(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "initial\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	gitRun(t, dir, "checkout", "-qb", "topic")
	gitRun(t, dir, "tag", "topic")

	if got := BranchName(dir); got != "topic" {
		t.Fatalf("BranchName() = %q, want topic without heads/ prefix", got)
	}
}

func TestBranchNameHeadsPrefixAndDetached(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "initial\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "initial")

	gitRun(t, dir, "branch", "topic")
	gitRun(t, dir, "checkout", "-qb", "heads/topic")
	if got := BranchName(dir); got != "heads/topic" {
		t.Fatalf("BranchName() = %q, want heads/topic", got)
	}

	gitRun(t, dir, "checkout", "-q", "--detach")
	if got := BranchName(dir); got != "HEAD" {
		t.Fatalf("detached BranchName() = %q, want HEAD", got)
	}
}

func TestSplitRemoteBranch(t *testing.T) {
	tests := []struct {
		name    string
		remotes []string
		remote  string
		local   string
		ok      bool
	}{
		{name: "team/origin/topic", remotes: []string{"origin", "team/origin"}, remote: "team/origin", local: "topic", ok: true},
		{name: "origin/topic", remotes: []string{"origin", "team/origin"}, remote: "origin", local: "topic", ok: true},
		{name: "origin/feature/x", remotes: nil, remote: "origin", local: "feature/x", ok: true},
		{name: "topic", remotes: []string{"origin"}, remote: "topic", local: "", ok: false},
	}
	for _, test := range tests {
		remote, local, ok := splitRemoteBranch(test.name, test.remotes)
		if remote != test.remote || local != test.local || ok != test.ok {
			t.Errorf("splitRemoteBranch(%q, %v) = (%q, %q, %v), want (%q, %q, %v)",
				test.name, test.remotes, remote, local, ok, test.remote, test.local, test.ok)
		}
	}
}

func TestCheckoutBranchLocalOriginPrefixedName(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "initial\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "initial")

	gitRun(t, dir, "branch", "origin/topic")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/topic", "HEAD")

	if err := CheckoutBranch(dir, "origin/topic"); err != nil {
		t.Fatal(err)
	}
	if got := BranchName(dir); got != "origin/topic" {
		t.Fatalf("current branch = %q, want the local origin/topic branch", got)
	}
}

func TestCheckoutBranchContextCancelsHungHook(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "initial\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	initial := BranchName(dir)
	gitRun(t, dir, "checkout", "-qb", "topic")
	writeFile(t, dir, "topic.txt", "topic\n")
	gitRun(t, dir, "add", "topic.txt")
	gitRun(t, dir, "commit", "-m", "topic")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/topic", "HEAD")
	gitRun(t, dir, "checkout", "-q", initial)
	gitRun(t, dir, "branch", "-D", "topic")

	hook := filepath.Join(dir, ".git", "hooks", "post-checkout")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nsleep 10\n"), 0755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := CheckoutBranchContext(ctx, dir, "origin/topic"); err == nil {
		t.Fatal("expected cancellation error from the hung hook")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("CheckoutBranchContext took %v, want cancellation to stop it promptly", elapsed)
	}
}

func TestCheckoutBranchPreservesHookError(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "initial\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	initial := BranchName(dir)
	gitRun(t, dir, "checkout", "-qb", "topic")
	writeFile(t, dir, "topic.txt", "topic\n")
	gitRun(t, dir, "add", "topic.txt")
	gitRun(t, dir, "commit", "-m", "topic")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/topic", "HEAD")
	gitRun(t, dir, "checkout", "-q", initial)
	gitRun(t, dir, "branch", "-D", "topic")

	hook := filepath.Join(dir, ".git", "hooks", "post-checkout")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho hook-fail-marker >&2\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}

	err := CheckoutBranch(dir, "origin/topic")
	if err == nil || !strings.Contains(err.Error(), "hook-fail-marker") {
		t.Fatalf("CheckoutBranch error = %v, want the original hook diagnostic preserved", err)
	}
	if got := BranchName(dir); got != "topic" {
		t.Fatalf("current branch = %q, want topic created despite hook failure", got)
	}
}

func TestParseUpstreamTrack(t *testing.T) {
	tests := []struct {
		track         string
		ahead, behind int
		gone          bool
	}{
		{track: ""},
		{track: "[ahead 1, behind 2]", ahead: 1, behind: 2},
		{track: "[behind 3]", behind: 3},
		{track: "[ahead 2]", ahead: 2},
		{track: "[gone]", gone: true},
	}
	for _, test := range tests {
		ahead, behind, gone := parseUpstreamTrack(test.track)
		if ahead != test.ahead || behind != test.behind || gone != test.gone {
			t.Errorf("parseUpstreamTrack(%q) = (%d, %d, %v), want (%d, %d, %v)",
				test.track, ahead, behind, gone, test.ahead, test.behind, test.gone)
		}
	}
}

func TestBranchesEmptyRepository(t *testing.T) {
	dir := setupTestRepo(t)

	branches, err := Branches(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(branches) != 0 {
		t.Fatalf("Branches() = %v, want none in an unborn repository", branches)
	}
}

func TestReadRepositoryIdentityFindsLinkedWorktreeFromNestedDirectory(t *testing.T) {
	repo := setupTestRepo(t)
	writeFile(t, repo, "initial.txt", "initial\n")
	gitRun(t, repo, "add", "initial.txt")
	gitRun(t, repo, "commit", "-m", "initial")

	linkedBase := canonicalTestPath(t, t.TempDir())
	linked := filepath.Join(linkedBase, "linked")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "linkedbranch", linked)
	info, err := os.Stat(filepath.Join(linked, ".git"))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("linked worktree .git = (%v, %v), want regular file", info, err)
	}
	nested := filepath.Join(linked, "nested", "deeper")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	identity, err := ReadRepositoryIdentityContext(context.Background(), nested)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Root != linked || identity.Branch != "linkedbranch" {
		t.Fatalf("linked identity = %+v, want root %q branch linkedbranch", identity, linked)
	}
}

func canonicalTestPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestRevisionIdentityRequiresVerifiedUnbornHead(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  *"rev-parse --verify HEAD"*) exit 73 ;;
  *"symbolic-ref -q HEAD"*) printf 'refs/heads/main\n'; exit 0 ;;
  *"show-ref --verify --quiet refs/heads/main"*) exit 0 ;;
esac
exit 99
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	if identity, err := RevisionIdentityContext(context.Background(), "/repo"); err == nil {
		t.Fatalf("failed HEAD read returned empty success: identity=%q", identity)
	}
	if entries, err := LogWithErrorContext(context.Background(), "/repo", 10); err == nil {
		t.Fatalf("failed HEAD read returned successful empty log: entries=%v", entries)
	}
}

func TestLogPageUsesExactHeadSnapshotWithoutOverlap(t *testing.T) {
	dir := setupTestRepo(t)
	for index := 0; index < 13; index++ {
		gitRun(t, dir, "commit", "--allow-empty", "-m", fmt.Sprintf("history %02d", index))
	}
	anchor, err := RevisionObjectIDContext(context.Background(), dir)
	if err != nil || anchor == "" {
		t.Fatalf("history anchor = %q, err=%v", anchor, err)
	}
	first, err := LogPageContext(context.Background(), dir, anchor, 0, 5)
	if err != nil || len(first.Entries) != 5 || !first.HasMore {
		t.Fatalf("first page = %+v, err=%v", first, err)
	}

	gitRun(t, dir, "commit", "--allow-empty", "-m", "new moving head")
	second, err := LogPageContext(context.Background(), dir, anchor, 5, 5)
	if err != nil || len(second.Entries) != 5 || !second.HasMore {
		t.Fatalf("second anchored page = %+v, err=%v", second, err)
	}
	seen := make(map[string]bool)
	for _, entry := range append(append([]LogEntry(nil), first.Entries...), second.Entries...) {
		if seen[entry.Ref] {
			t.Fatalf("duplicate paged commit %s", entry.Ref)
		}
		seen[entry.Ref] = true
		if entry.Message == "new moving head" {
			t.Fatal("page anchored to the old HEAD included the new HEAD commit")
		}
		if (len(entry.Ref) != 40 && len(entry.Ref) != 64) || strings.Trim(entry.Ref, "0123456789abcdef") != "" {
			t.Fatalf("paged ref is not a full object ID: %q", entry.Ref)
		}
	}

	last, err := LogPageContext(context.Background(), dir, anchor, 10, 5)
	if err != nil || len(last.Entries) != 3 || last.HasMore {
		t.Fatalf("last page = %+v, err=%v", last, err)
	}
	empty, err := LogPageContext(context.Background(), dir, anchor, 13, 5)
	if err != nil || len(empty.Entries) != 0 || empty.HasMore {
		t.Fatalf("empty terminal page = %+v, err=%v", empty, err)
	}
}

func TestLogPageRejectsSymbolicOrAbbreviatedAnchors(t *testing.T) {
	for _, anchor := range []ObjectID{"HEAD", "abc1234", ObjectID(strings.Repeat("g", 40))} {
		if _, err := LogPageContext(context.Background(), t.TempDir(), anchor, 0, 5); err == nil {
			t.Fatalf("LogPageContext accepted non-full anchor %q", anchor)
		}
	}
}

func TestStatusFilesModified(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "original\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Modify the file (unstaged)
	writeFile(t, dir, "file.txt", "modified\n")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "file.txt" && f.Status == "M" && !f.Staged {
			found = true
		}
	}
	if !found {
		t.Errorf("expected unstaged modified file.txt, got %+v", files)
	}
}

func TestStatusFilesStagedModified(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "original\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Modify and stage
	writeFile(t, dir, "file.txt", "modified\n")
	gitRun(t, dir, "add", "file.txt")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "file.txt" && f.Status == "M" && f.Staged {
			found = true
		}
	}
	if !found {
		t.Errorf("expected staged modified file.txt, got %+v", files)
	}
}

func TestStatusFilesAdded(t *testing.T) {
	dir := setupTestRepo(t)
	// Need an initial commit so HEAD exists
	writeFile(t, dir, "initial.txt", "init\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Add a new file and stage it
	writeFile(t, dir, "new.txt", "new content\n")
	gitRun(t, dir, "add", "new.txt")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "new.txt" && f.Status == "A" && f.Staged {
			found = true
		}
	}
	if !found {
		t.Errorf("expected staged added new.txt, got %+v", files)
	}
}

func TestStatusFilesDeleted(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "doomed.txt", "will be deleted\n")
	gitRun(t, dir, "add", "doomed.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Delete the file (unstaged delete)
	requireNoError(t, os.Remove(filepath.Join(dir, "doomed.txt")))

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "doomed.txt" && f.Status == "D" && !f.Staged {
			found = true
		}
	}
	if !found {
		t.Errorf("expected unstaged deleted doomed.txt, got %+v", files)
	}
}

func TestStatusFilesStagedDelete(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "doomed.txt", "will be deleted\n")
	gitRun(t, dir, "add", "doomed.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Stage the deletion
	gitRun(t, dir, "rm", "doomed.txt")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "doomed.txt" && f.Status == "D" && f.Staged {
			found = true
		}
	}
	if !found {
		t.Errorf("expected staged deleted doomed.txt, got %+v", files)
	}
}

func TestStatusFilesUntracked(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "init\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Create an untracked file
	writeFile(t, dir, "untracked.txt", "untracked\n")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "untracked.txt" && f.Status == "?" && !f.Staged {
			found = true
		}
	}
	if !found {
		t.Errorf("expected untracked untracked.txt, got %+v", files)
	}
}

func TestStatusFilesRenamed(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "old_name.txt", "some content that is long enough to be detected as a rename rather than add+delete\n")
	gitRun(t, dir, "add", "old_name.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Rename the file via git mv (staged rename)
	gitRun(t, dir, "mv", "old_name.txt", "new_name.txt")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "new_name.txt" && f.OldPath == "old_name.txt" && f.Status == "R" && f.Staged {
			found = true
		}
	}
	if !found {
		t.Errorf("expected staged renamed old_name.txt -> new_name.txt, got %+v", files)
	}
}

func TestStatusFilesWithSpaces(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "init\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Create a file with spaces in the name.
	writeFile(t, dir, "file with spaces.txt", "content\n")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "file with spaces.txt" && f.Status == "?" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected raw untracked file with spaces, got %+v", files)
	}
}

func TestStatusFilesReturnsRawPathIdentity(t *testing.T) {
	dir := setupTestRepo(t)
	tracked := map[string]string{
		"ordinary.txt":        "ordinary\n",
		"界-wide.txt":          "wide\n",
		"delete-staged.txt":   "delete staged\n",
		"delete-unstaged.txt": "delete unstaged\n",
		"rename-old.txt":      "rename\n",
	}
	for path, content := range tracked {
		writeFile(t, dir, path, content)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-m", "raw paths")

	writeFile(t, dir, "ordinary.txt", "staged\n")
	gitRun(t, dir, "add", "--", "ordinary.txt")
	writeFile(t, dir, "ordinary.txt", "staged and unstaged\n")
	writeFile(t, dir, "界-wide.txt", "changed\n")
	if err := os.Remove(filepath.Join(dir, "delete-staged.txt")); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "--", "delete-staged.txt")
	if err := os.Remove(filepath.Join(dir, "delete-unstaged.txt")); err != nil {
		t.Fatal(err)
	}
	renamePath := "rename -> new\n界.txt"
	gitRun(t, dir, "mv", "rename-old.txt", renamePath)

	untracked := []string{
		"quote\"name.txt",
		"line\nbreak.txt",
		`back\slash.txt`,
		"colon:name.txt",
		"-leading.txt",
		"新規/深い/同名.go",
	}
	for _, path := range untracked {
		fullPath := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fullPath, []byte(path), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	assertStatus := func(path, oldPath, status string, staged bool) {
		t.Helper()
		for _, file := range files {
			if file.Path == path && file.OldPath == oldPath && file.Status == status && file.Staged == staged {
				return
			}
		}
		t.Errorf("missing raw status path=%q old=%q status=%q staged=%v in %+v", path, oldPath, status, staged, files)
	}
	assertStatus("ordinary.txt", "", "M", true)
	assertStatus("ordinary.txt", "", "M", false)
	assertStatus("界-wide.txt", "", "M", false)
	assertStatus("delete-staged.txt", "", "D", true)
	assertStatus("delete-unstaged.txt", "", "D", false)
	assertStatus(renamePath, "rename-old.txt", "R", true)
	for _, path := range untracked {
		assertStatus(path, "", "?", false)
	}
}

func TestParseStatusPorcelainZUsesDestinationThenSourceForRenameAndCopy(t *testing.T) {
	files := parseStatusPorcelainZ([]byte("R  renamed\n界.txt\x00old:name.txt\x00 C copied\\name.txt\x00source\"name.txt\x00"))
	if len(files) != 2 {
		t.Fatalf("rename/copy statuses = %+v", files)
	}
	if got := files[0]; got.Status != "R" || !got.Staged || got.Path != "renamed\n界.txt" || got.OldPath != "old:name.txt" {
		t.Fatalf("rename order = %+v", got)
	}
	if got := files[1]; got.Status != "C" || got.Staged || got.Path != `copied\name.txt` || got.OldPath != `source"name.txt` {
		t.Fatalf("copy order = %+v", got)
	}
}

func TestParseStatusPorcelainZRejectsEmptyPaths(t *testing.T) {
	valid := "?? valid\n界.txt\x00"
	tests := []struct {
		name string
		tail string
	}{
		{name: "ordinary destination", tail: " M \x00"},
		{name: "rename destination", tail: "R  \x00old.txt\x00"},
		{name: "rename source", tail: "R  new.txt\x00\x00"},
		{name: "staged copy destination", tail: "C  \x00old.txt\x00"},
		{name: "staged copy source", tail: "C  new.txt\x00\x00"},
		{name: "unstaged copy destination", tail: " C \x00old.txt\x00"},
		{name: "unstaged copy source", tail: " C new.txt\x00\x00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := parseStatusPorcelainZ([]byte(valid + tt.tail))
			if len(files) != 1 || files[0].Path != "valid\n界.txt" || files[0].Status != "?" || files[0].Staged {
				t.Fatalf("statuses = %+v, want only valid prefix", files)
			}
		})
	}
}

func TestStatusFilesMultiple(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "tracked.txt", "tracked\n")
	writeFile(t, dir, "will_modify.txt", "original\n")
	writeFile(t, dir, "will_delete.txt", "doomed\n")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-m", "init")

	// Modify one
	writeFile(t, dir, "will_modify.txt", "changed\n")
	// Delete one
	requireNoError(t, os.Remove(filepath.Join(dir, "will_delete.txt")))
	// Add untracked
	writeFile(t, dir, "brand_new.txt", "new\n")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	statuses := make(map[string]string)
	for _, f := range files {
		statuses[f.Path] = f.Status
	}

	if statuses["will_modify.txt"] != "M" {
		t.Errorf("expected will_modify.txt to be M, got %q", statuses["will_modify.txt"])
	}
	if statuses["will_delete.txt"] != "D" {
		t.Errorf("expected will_delete.txt to be D, got %q", statuses["will_delete.txt"])
	}
	if statuses["brand_new.txt"] != "?" {
		t.Errorf("expected brand_new.txt to be ?, got %q", statuses["brand_new.txt"])
	}
}

func TestStatusFilesStagedAndUnstagedSameFile(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "v1\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Modify and stage
	writeFile(t, dir, "file.txt", "v2\n")
	gitRun(t, dir, "add", "file.txt")
	// Modify again without staging
	writeFile(t, dir, "file.txt", "v3\n")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	var staged, unstaged bool
	for _, f := range files {
		if f.Path == "file.txt" && f.Status == "M" && f.Staged {
			staged = true
		}
		if f.Path == "file.txt" && f.Status == "M" && !f.Staged {
			unstaged = true
		}
	}
	if !staged {
		t.Error("expected staged modified entry for file.txt")
	}
	if !unstaged {
		t.Error("expected unstaged modified entry for file.txt")
	}
}

func TestStatusFilesInSubdirectory(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "initial.txt", "init\n")
	gitRun(t, dir, "add", "initial.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Create a file in a subdirectory
	writeFile(t, dir, "sub/dir/file.txt", "nested\n")

	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, f := range files {
		if f.Path == "sub/dir/file.txt" && f.Status == "?" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected untracked sub/dir/file.txt, got %+v", files)
	}
}

// ---------------------------------------------------------------------------
// BlameLine
// ---------------------------------------------------------------------------

func TestBlameLineBasic(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "line one\nline two\nline three\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "add file")

	info := BlameLine(context.Background(), dir, "file.txt", 1)
	if info == nil {
		t.Fatal("BlameLine returned nil, expected info")
	}
	if info.Author != "Test User" {
		t.Errorf("Author = %q, want %q", info.Author, "Test User")
	}
	if info.Time.IsZero() {
		t.Error("Time is zero, expected a valid timestamp")
	}
}

func TestBlameLineCanceled(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "line one\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "add file")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if info := BlameLineContents(ctx, dir, "file.txt", 1, "line one\n"); info != nil {
		t.Errorf("canceled blame returned %+v, want nil", info)
	}
}

func TestBlameLineDifferentLines(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "first line\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "first commit")

	// Append a second line in a new commit
	writeFile(t, dir, "file.txt", "first line\nsecond line\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "second commit")

	// Line 1 should reference "first commit"
	info1 := BlameLine(context.Background(), dir, "file.txt", 1)
	if info1 == nil {
		t.Fatal("BlameLine(line 1) returned nil")
	}
	// Line 2 should reference "second commit"
	info2 := BlameLine(context.Background(), dir, "file.txt", 2)
	if info2 == nil {
		t.Fatal("BlameLine(line 2) returned nil")
	}
}

func TestBlameLineUncommittedReturnsNil(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "committed\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Add an uncommitted line
	writeFile(t, dir, "file.txt", "committed\nuncommitted\n")

	info := BlameLine(context.Background(), dir, "file.txt", 2)
	if info != nil {
		t.Errorf("expected nil for uncommitted line, got %+v", info)
	}
}

func TestBlameLineContentsUsesUnsavedLineNumbers(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "first\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "-c", "user.name=First Author", "commit", "-m", "first")
	writeFile(t, dir, "file.txt", "first\nsecond\n")
	gitRun(t, dir, "-c", "user.name=Second Author", "commit", "-am", "second")

	contents := "unsaved\nfirst\nsecond\n"
	if info := BlameLineContents(context.Background(), dir, "file.txt", 1, contents); info != nil {
		t.Errorf("unsaved line: got %+v, want nil", info)
	}
	if info := BlameLineContents(context.Background(), dir, "file.txt", 2, contents); info == nil || info.Author != "First Author" {
		t.Errorf("line 2: got %+v, want First Author", info)
	}
	if info := BlameLineContents(context.Background(), dir, "file.txt", 3, contents); info == nil || info.Author != "Second Author" {
		t.Errorf("line 3: got %+v, want Second Author", info)
	}
}

func TestBlameLineNonexistentFile(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "x\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "init")

	info := BlameLine(context.Background(), dir, "nonexistent.txt", 1)
	if info != nil {
		t.Errorf("expected nil for nonexistent file, got %+v", info)
	}
}

func TestBlameLineInvalidLineNumber(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "only one line\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "init")

	// Line 999 doesn't exist
	info := BlameLine(context.Background(), dir, "file.txt", 999)
	if info != nil {
		t.Errorf("expected nil for out-of-range line, got %+v", info)
	}
}

func TestBlameLineTimeIsRecent(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "file.txt", "hello\n")
	gitRun(t, dir, "add", "file.txt")
	gitRun(t, dir, "commit", "-m", "now")

	info := BlameLine(context.Background(), dir, "file.txt", 1)
	if info == nil {
		t.Fatal("BlameLine returned nil")
	}
	// The commit was just created, so the time should be within the last minute
	if time.Since(info.Time) > time.Minute {
		t.Errorf("blame time %v is too old, expected recent", info.Time)
	}
}

// ---------------------------------------------------------------------------
// FileStatus struct
// ---------------------------------------------------------------------------

func TestFileStatusFields(t *testing.T) {
	fs := FileStatus{
		Status:  "M",
		Path:    "src/main.go",
		OldPath: "",
		Staged:  true,
	}
	if fs.Status != "M" {
		t.Errorf("Status = %q, want %q", fs.Status, "M")
	}
	if fs.Path != "src/main.go" {
		t.Errorf("Path = %q, want %q", fs.Path, "src/main.go")
	}
	if fs.Staged != true {
		t.Error("Staged = false, want true")
	}
}

func TestFileStatusRename(t *testing.T) {
	fs := FileStatus{
		Status:  "R",
		Path:    "new.go",
		OldPath: "old.go",
		Staged:  true,
	}
	if fs.OldPath != "old.go" {
		t.Errorf("OldPath = %q, want %q", fs.OldPath, "old.go")
	}
}

// ---------------------------------------------------------------------------
// BlameInfo struct
// ---------------------------------------------------------------------------

func TestBlameInfoFields(t *testing.T) {
	now := time.Now()
	bi := BlameInfo{
		Author: "Jane Doe",
		Time:   now,
	}
	if bi.Author != "Jane Doe" {
		t.Errorf("Author = %q, want %q", bi.Author, "Jane Doe")
	}
	if !bi.Time.Equal(now) {
		t.Error("Time mismatch")
	}
}

// ---------------------------------------------------------------------------
// IsRepo / RepoRoot (need real git repos)
// ---------------------------------------------------------------------------

func TestIsRepo(t *testing.T) {
	dir := setupTestRepo(t)
	if !IsRepo(dir) {
		t.Error("IsRepo returned false for a git repo")
	}
}

func TestIsRepoFalse(t *testing.T) {
	dir := t.TempDir()
	if IsRepo(dir) {
		t.Error("IsRepo returned true for a non-git directory")
	}
}

func TestRepoRoot(t *testing.T) {
	dir := setupTestRepo(t)
	root := RepoRoot(dir)
	// RepoRoot should return the repo directory (might be a symlink-resolved path)
	if root == "" {
		t.Fatal("RepoRoot returned empty string for a git repo")
	}
	// Resolve symlinks for comparison
	expectedDir, _ := filepath.EvalSymlinks(dir)
	gotDir, _ := filepath.EvalSymlinks(root)
	if gotDir != expectedDir {
		t.Errorf("RepoRoot = %q, want %q", gotDir, expectedDir)
	}
}

func TestRepoRootNotARepo(t *testing.T) {
	dir := t.TempDir()
	root := RepoRoot(dir)
	if root != "" {
		t.Errorf("RepoRoot returned %q for a non-git directory, want empty", root)
	}
}

// ---------------------------------------------------------------------------
// RepoRoot from subdirectory
// ---------------------------------------------------------------------------

func TestRepoRootFromSubdir(t *testing.T) {
	dir := setupTestRepo(t)
	subdir := filepath.Join(dir, "sub", "dir")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	root := RepoRoot(subdir)
	expectedDir, _ := filepath.EvalSymlinks(dir)
	gotDir, _ := filepath.EvalSymlinks(root)
	if gotDir != expectedDir {
		t.Errorf("RepoRoot(%q) = %q, want %q", subdir, gotDir, expectedDir)
	}
}

func TestRemoteToHTTPS(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"git@github.com:user/repo.git", "https://github.com/user/repo"},
		{"git@github.com:user/repo", "https://github.com/user/repo"},
		{"https://github.com/user/repo.git", "https://github.com/user/repo"},
		{"https://github.com/user/repo", "https://github.com/user/repo"},
		{"ssh://git@github.com/user/repo.git", "https://github.com/user/repo"},
		{"ssh://git@github.com:22/user/repo.git", "https://github.com/user/repo"},
		{"https://user:secret@github.com/user/repo.git", "https://github.com/user/repo"},
		{"https://git.example.com:8443/user/repo.git", "https://git.example.com:8443/user/repo"},
	}
	for _, tt := range tests {
		got := remoteToHTTPS(tt.input)
		if got != tt.want {
			t.Errorf("remoteToHTTPS(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestPermalink(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "docs/my notes#1.md", "one\ntwo\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-m", "init")
	gitRun(t, dir, "remote", "add", "origin", "git@github.com:user/repo.git")
	sha := HeadSHA(dir)

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	file := filepath.Join(link, "docs", "my notes#1.md")
	got := Permalink(RepoRoot(filepath.Dir(file)), file, 1)
	want := "https://github.com/user/repo/blob/" + sha + "/docs/my%20notes%231.md#L2"
	if got != want {
		t.Errorf("Permalink = %q, want %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// Batched stage / unstage / discard
// ---------------------------------------------------------------------------

func stagedPaths(t *testing.T, dir string) map[string]bool {
	t.Helper()
	files, err := StatusFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, f := range files {
		if f.Staged {
			out[f.Path] = true
		}
	}
	return out
}

func TestStageMultiplePaths(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "a.txt", "a")
	writeFile(t, dir, "b.txt", "b")
	writeFile(t, dir, "c.txt", "c")

	if err := Stage(dir, "a.txt", "b.txt", "c.txt"); err != nil {
		t.Fatalf("Stage: %v", err)
	}

	staged := stagedPaths(t, dir)
	for _, p := range []string{"a.txt", "b.txt", "c.txt"} {
		if !staged[p] {
			t.Errorf("%s was not staged", p)
		}
	}
}

func TestUnstageMultiplePaths(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "a.txt", "a")
	writeFile(t, dir, "b.txt", "b")
	gitRun(t, dir, "-C", dir, "add", ".")

	if err := Unstage(dir, "a.txt", "b.txt"); err != nil {
		t.Fatalf("Unstage: %v", err)
	}
	if staged := stagedPaths(t, dir); len(staged) != 0 {
		t.Errorf("expected nothing staged, got %v", staged)
	}
}

func TestDiscardMultiplePaths(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "a.txt", "original")
	writeFile(t, dir, "b.txt", "original")
	gitRun(t, dir, "-C", dir, "add", ".")
	gitRun(t, dir, "-C", dir, "commit", "-m", "init")

	writeFile(t, dir, "a.txt", "changed")
	writeFile(t, dir, "b.txt", "changed")

	if err := Discard(dir, "a.txt", "b.txt"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "original" {
			t.Errorf("%s = %q, want the committed content back", name, data)
		}
	}
}

// "[id]" is a glob pathspec that also matches the sibling "i" directory.
func setupGlobNamedRepo(t *testing.T) string {
	t.Helper()
	dir := setupTestRepo(t)
	writeFile(t, dir, "app/[id]/page.tsx", "original")
	writeFile(t, dir, "app/i/page.tsx", "original")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-qm", "init")
	writeFile(t, dir, "app/[id]/page.tsx", "changed")
	writeFile(t, dir, "app/i/page.tsx", "keep me")
	return dir
}

func TestDiscardTreatsPathLiterally(t *testing.T) {
	dir := setupGlobNamedRepo(t)

	if err := Discard(dir, "app/[id]/page.tsx"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "app/i/page.tsx"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep me" {
		t.Errorf("app/i/page.tsx = %q, discarding app/[id]/page.tsx must leave it alone", data)
	}
}

func TestStageTreatsPathLiterally(t *testing.T) {
	dir := setupGlobNamedRepo(t)

	if err := Stage(dir, "app/[id]/page.tsx"); err != nil {
		t.Fatalf("Stage: %v", err)
	}
	staged := stagedPaths(t, dir)
	if !staged["app/[id]/page.tsx"] || staged["app/i/page.tsx"] {
		t.Errorf("staged = %v, want only app/[id]/page.tsx", staged)
	}
}

func TestDiffWorktreeFileTreatsPathLiterally(t *testing.T) {
	dir := setupGlobNamedRepo(t)

	out, err := DiffWorktreeFile(dir, "app/[id]/page.tsx")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "keep me") {
		t.Errorf("diff of app/[id]/page.tsx includes app/i/page.tsx: %q", out)
	}
}

func TestDiscardUntrackedMultiplePaths(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "a.txt", "a")
	writeFile(t, dir, "b.txt", "b")

	if err := DiscardUntracked(dir, "a.txt", "b.txt"); err != nil {
		t.Fatalf("DiscardUntracked: %v", err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s still exists", name)
		}
	}
}

// No paths must be a no-op, not a bare "git add --" that stages the whole tree.
func TestBatchOpsWithNoPathsDoNothing(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, "a.txt", "a")

	if err := Stage(dir); err != nil {
		t.Fatalf("Stage with no paths: %v", err)
	}
	if staged := stagedPaths(t, dir); len(staged) != 0 {
		t.Errorf("Stage with no paths staged %v", staged)
	}
	if err := Unstage(dir); err != nil {
		t.Errorf("Unstage with no paths: %v", err)
	}
	if err := Discard(dir); err != nil {
		t.Errorf("Discard with no paths: %v", err)
	}
	if err := DiscardUntracked(dir); err != nil {
		t.Errorf("DiscardUntracked with no paths: %v", err)
	}
}

func TestStageReportsError(t *testing.T) {
	dir := setupTestRepo(t)
	if err := Stage(dir, "does-not-exist.txt"); err == nil {
		t.Error("expected an error staging a missing path")
	}
}

func TestIgnoredFilesMatchesNonASCIIPaths(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, dir, ".gitignore", "*.log\n")
	paths := []string{
		filepath.Join(dir, "café.log"),
		filepath.Join(dir, `say "hi".log`),
		filepath.Join(dir, "main.go"),
	}

	ignored := IgnoredFiles(dir, paths)
	if !ignored[paths[0]] || !ignored[paths[1]] || ignored[paths[2]] {
		t.Errorf("IgnoredFiles = %v, want the two .log paths", ignored)
	}
}

// ---------------------------------------------------------------------------
// DiscoverChildRepos
// ---------------------------------------------------------------------------

func TestDiscoverChildReposFindsNestedGitRepos(t *testing.T) {
	root := t.TempDir()
	repoA := filepath.Join(root, "alpha")
	repoB := filepath.Join(root, "beta")
	notRepo := filepath.Join(root, "plain")
	for _, d := range []string{repoA, repoB, notRepo} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{repoA, repoB} {
		cmd := exec.Command("git", "init")
		cmd.Dir = d
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init in %s: %v\n%s", d, err, out)
		}
	}

	repos := DiscoverChildRepos(root)
	if len(repos) != 2 {
		t.Fatalf("got %d repos, want 2: %v", len(repos), repos)
	}
	resolved := func(p string) string {
		r, _ := filepath.EvalSymlinks(p)
		return r
	}
	got0, _ := filepath.EvalSymlinks(repos[0])
	got1, _ := filepath.EvalSymlinks(repos[1])
	if got0 != resolved(repoA) || got1 != resolved(repoB) {
		t.Errorf("repos = %v, want [%s %s]", repos, repoA, repoB)
	}
}

func TestDiscoverChildReposSkipsDotDirs(t *testing.T) {
	root := t.TempDir()
	hidden := filepath.Join(root, ".hidden")
	if err := os.MkdirAll(hidden, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init")
	cmd.Dir = hidden
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}

	repos := DiscoverChildRepos(root)
	if len(repos) != 0 {
		t.Errorf("expected no repos (hidden dir), got %v", repos)
	}
}

func TestDiscoverChildReposEmptyDir(t *testing.T) {
	root := t.TempDir()
	repos := DiscoverChildRepos(root)
	if len(repos) != 0 {
		t.Errorf("expected no repos, got %v", repos)
	}
}

func TestDiscoverChildReposNonexistentDir(t *testing.T) {
	repos := DiscoverChildRepos(filepath.Join(t.TempDir(), "missing"))
	if repos != nil {
		t.Errorf("expected nil, got %v", repos)
	}
}

func TestDiffWorkingTreeFileContextUsesExplicitRevisionAndRawPath(t *testing.T) {
	dir := setupTestRepo(t)
	rawPath := "raw\n\t界.txt"
	writeFile(t, dir, rawPath, "original\n")
	gitRun(t, dir, "add", rawPath)
	gitRun(t, dir, "commit", "-m", "initial")
	revision := RevisionIdentity(dir)
	writeFile(t, dir, rawPath, "staged\n")
	gitRun(t, dir, "add", rawPath)
	writeFile(t, dir, rawPath, "final working tree\n")

	patch, err := DiffWorkingTreeFileContext(context.Background(), dir, revision, FileStatus{Status: "M", Path: rawPath})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patch, "+final working tree") || strings.Contains(patch, "+staged") {
		t.Fatalf("explicit-revision diff did not use final raw-path content:\n%s", patch)
	}

	unborn := setupTestRepo(t)
	writeFile(t, unborn, rawPath, "untracked\n")
	patch, err = DiffWorkingTreeFileContext(context.Background(), unborn, "", FileStatus{Status: "?", Path: rawPath})
	if err != nil || !strings.Contains(patch, "+untracked") {
		t.Fatalf("unborn raw-path diff err=%v:\n%s", err, patch)
	}
}
