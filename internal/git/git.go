package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/scm"
)

type FileStatus struct {
	Status  string
	Path    string
	OldPath string
	Staged  bool
}

type RepositoryIdentity struct {
	Root   string
	Branch string
}

func ReadRepositoryIdentityContext(ctx context.Context, dir string) (RepositoryIdentity, error) {
	root, err := RepoRootWithErrorContext(ctx, dir)
	if err != nil {
		return RepositoryIdentity{}, err
	}
	branch, err := BranchNameContext(ctx, root)
	if err != nil {
		return RepositoryIdentity{}, err
	}
	return RepositoryIdentity{Root: root, Branch: branch}, nil
}

func RepoRoot(dir string) string {
	return RepoRootContext(context.Background(), dir)
}

func RepoRootContext(ctx context.Context, dir string) string {
	root, _ := RepoRootWithErrorContext(ctx, dir)
	return root
}

// RepoRootWithErrorContext preserves discovery failures for callers that must
// retain a previously verified repository identity and retry.
func RepoRootWithErrorContext(ctx context.Context, dir string) (string, error) {
	cmd := gitCommandContext(ctx, "-C", dir, "rev-parse", "--show-toplevel")
	// Discovery classifies Git failure text in one locale.
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", fmt.Errorf("git returned an empty repository root")
	}
	return root, nil
}

func IsRepo(dir string) bool {
	return IsRepoContext(context.Background(), dir)
}

func IsRepoContext(ctx context.Context, dir string) bool {
	cmd := gitCommandContext(ctx, "-C", dir, "rev-parse", "--is-inside-work-tree")
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// DiscoverChildRepos returns immediate child directories of dir that are git
// repositories. It is used when dir itself is not a git repo to find nested
// repos whose changes should be shown.
func DiscoverChildRepos(dir string) []string {
	return DiscoverChildReposContext(context.Background(), dir)
}

func DiscoverChildReposContext(ctx context.Context, dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var repos []string
	for _, e := range entries {
		if ctx.Err() != nil {
			return repos
		}
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		child := filepath.Join(dir, e.Name())
		if IsRepoContext(ctx, child) {
			repos = append(repos, child)
		}
	}
	sort.Strings(repos)
	return repos
}

func StatusFiles(dir string) ([]FileStatus, error) {
	return StatusFilesContext(context.Background(), dir)
}

func StatusFilesContext(ctx context.Context, dir string) ([]FileStatus, error) {
	cmd := gitCommandContext(ctx, "-C", dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseStatusPorcelainZ(out), nil
}

func parseStatusPorcelainZ(out []byte) []FileStatus {
	var files []FileStatus
	for len(out) > 0 {
		end := bytes.IndexByte(out, 0)
		if end < 0 {
			break
		}
		record := out[:end]
		out = out[end+1:]
		if len(record) < 3 || record[2] != ' ' {
			continue
		}
		x := record[0]
		y := record[1]
		path := string(record[3:])

		var oldPath string
		renameOrCopy := x == 'R' || x == 'C' || y == 'R' || y == 'C'
		if renameOrCopy {
			oldEnd := bytes.IndexByte(out, 0)
			if oldEnd < 0 {
				break
			}
			oldPath = string(out[:oldEnd])
			out = out[oldEnd+1:]
		}
		if path == "" || renameOrCopy && oldPath == "" {
			continue
		}

		if code := string(record[:2]); changeKinds[code] == scm.Conflicted {
			files = append(files, FileStatus{Status: code, Path: path})
			continue
		}
		if x != ' ' && x != '?' {
			files = append(files, FileStatus{Status: string(x), Path: path, OldPath: oldPath, Staged: true})
		}
		if y != ' ' {
			st := string(y)
			if x == '?' && y == '?' {
				st = "?"
			}
			files = append(files, FileStatus{Status: st, Path: path, OldPath: oldPath, Staged: false})
		}
	}
	return files
}

// Stage, Unstage and Discard take any number of paths so bulk actions spawn one
// git process instead of one per file.
func Stage(dir string, paths ...string) error {
	return runPaths(dir, []string{"add", "--"}, paths)
}

func Unstage(dir string, paths ...string) error {
	return runPaths(dir, []string{"reset", "HEAD", "--"}, paths)
}

func Discard(dir string, paths ...string) error {
	return runPaths(dir, []string{"checkout", "--"}, paths)
}

func DiscardUntracked(dir string, paths ...string) error {
	if len(paths) == 0 {
		return nil
	}
	args := []string{"-f"}
	for _, p := range paths {
		args = append(args, filepath.Join(dir, p))
	}
	cmd := exec.Command("rm", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func runPaths(dir string, gitArgs, paths []string) error {
	return runPathsContext(context.Background(), dir, gitArgs, paths)
}

func runPathsContext(ctx context.Context, dir string, gitArgs, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"-C", dir, "--literal-pathspecs"}, gitArgs...)
	args = append(args, paths...)
	cmd := gitMutationCommandContext(ctx, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func Commit(dir, message string) error {
	if err := exec.Command("git", "-C", dir, "diff", "--cached", "--quiet").Run(); err == nil {
		// Nothing staged -- stage everything, like VS Code does.
		add := exec.Command("git", "-C", dir, "add", "-A")
		if out, e := add.CombinedOutput(); e != nil {
			return fmt.Errorf("%s: %s", e, strings.TrimSpace(string(out)))
		}
	}
	cmd := exec.Command("git", "-C", dir, "commit", "-m", message)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func Pull(dir string) error {
	cmd := exec.Command("git", "-C", dir, "pull")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Clone runs without a terminal prompt: the editor owns the tty, so git asking
// for credentials would hang instead of failing.
func Clone(url, dest string) error {
	cmd := exec.Command("git", "clone", "--", url, dest)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func hasUpstream(dir string) bool {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	return cmd.Run() == nil
}

func Push(dir string) error {
	args := []string{"-C", dir, "push"}
	if !hasUpstream(dir) {
		branch := BranchName(dir)
		if branch != "" {
			args = []string{"-C", dir, "push", "--set-upstream", "origin", branch}
		}
	}
	cmd := exec.Command("git", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func CheckoutNewBranch(dir, name string) error {
	cmd := exec.Command("git", "-C", dir, "checkout", "-b", name)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

type BranchInfo struct {
	Name       string
	Local      bool
	Current    bool
	Upstream   string
	Ahead      int
	Behind     int
	Gone       bool
	LastCommit time.Time
	Subject    string
	// WorktreePath is the linked worktree checking this branch out, if any.
	WorktreePath string
	// WorktreeDirty reports uncommitted changes in WorktreePath. It is set
	// by FillBranchDetails.
	WorktreeDirty bool
	// WorktreeUnknown reports that the worktree status could not be read
	// (for example its directory was removed). Set by FillBranchDetails.
	WorktreeUnknown bool
	// SizeBytes is the on-disk footprint attributed to a local branch: its
	// worktree directory size (excluding .git) when checked out, otherwise
	// the total size of objects reachable only from this branch.
	SizeBytes int64
}

// Branches returns the local branches in ref order, followed by
// remote-tracking branches (for example "origin/topic") that have no local
// counterpart, so checking one out creates its local tracking branch.
func Branches(dir string) ([]BranchInfo, error) {
	current := BranchName(dir)
	locals, err := branchInfos(dir, "refs/heads/")
	if err != nil {
		return nil, err
	}
	remotes, err := branchInfos(dir, "refs/remotes/")
	if err != nil {
		return nil, err
	}
	worktrees := worktreeBranchPaths(dir)
	seen := make(map[string]bool, len(locals))
	for i := range locals {
		locals[i].Local = true
		locals[i].Current = locals[i].Name == current
		locals[i].WorktreePath = worktrees[locals[i].Name]
		seen[locals[i].Name] = true
	}
	branches := append([]BranchInfo{}, locals...)
	remotesConfigured := configuredRemotes(dir)
	for _, remote := range remotes {
		_, local, found := splitRemoteBranch(remote.Name, remotesConfigured)
		if !found || local == "HEAD" || seen[local] {
			continue
		}
		branches = append(branches, remote)
	}
	return branches, nil
}

// splitRemoteBranch splits a remote-tracking name ("team/origin/topic")
// into remote and branch parts. Remote names may contain slashes, so the
// longest configured remote matching a prefix wins; without a match the
// first segment is treated as the remote.
func splitRemoteBranch(name string, remotes []string) (string, string, bool) {
	bestRemote, bestLocal := "", ""
	for _, remote := range remotes {
		if local, found := strings.CutPrefix(name, remote+"/"); found && len(remote) > len(bestRemote) {
			bestRemote, bestLocal = remote, local
		}
	}
	if bestLocal != "" {
		return bestRemote, bestLocal, true
	}
	remote, local, found := strings.Cut(name, "/")
	return remote, local, found && remote != "" && local != ""
}

func configuredRemotes(dir string) []string {
	return configuredRemotesContext(context.Background(), dir)
}

func configuredRemotesContext(ctx context.Context, dir string) []string {
	out, err := gitCommandContext(ctx, "-C", dir, "remote").Output()
	if err != nil {
		return nil
	}
	var remotes []string
	for _, line := range strings.Split(string(out), "\n") {
		if name := strings.TrimSpace(line); name != "" {
			remotes = append(remotes, name)
		}
	}
	return remotes
}

func branchInfos(dir, pattern string) ([]BranchInfo, error) {
	format := "%(refname)%09%(upstream:short)%09%(upstream:track)%09%(committerdate:unix)%09%(subject)"
	cmd := exec.Command("git", "-C", dir, "for-each-ref", "--format="+format, pattern)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	var branches []BranchInfo
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.SplitN(line, "\t", 5)
		if len(fields) != 5 {
			continue
		}
		name := strings.TrimPrefix(strings.TrimSpace(fields[0]), pattern)
		if name == "" {
			continue
		}
		info := BranchInfo{
			Name: name, Upstream: strings.TrimSpace(fields[1]),
			Subject: strings.TrimSpace(fields[4]),
		}
		info.Ahead, info.Behind, info.Gone = parseUpstreamTrack(fields[2])
		if ts, err := strconv.ParseInt(strings.TrimSpace(fields[3]), 10, 64); err == nil {
			info.LastCommit = time.Unix(ts, 0)
		}
		branches = append(branches, info)
	}
	return branches, nil
}

// FillBranchDetails annotates local branches with SizeBytes and, for
// branches checked out in a worktree, its dirty state. It is kept separate
// from Branches so callers can run it off the UI thread.
func FillBranchDetails(dir string, branches []BranchInfo) {
	FillBranchDetailsContext(context.Background(), dir, branches)
}

func FillBranchDetailsContext(ctx context.Context, dir string, branches []BranchInfo) {
	var names []string
	var uniqueIdx []int
	for i, branch := range branches {
		if !branch.Local {
			continue
		}
		names = append(names, branch.Name)
		if branch.WorktreePath != "" {
			dirty, readable := worktreeStatus(ctx, branch.WorktreePath)
			branches[i].WorktreeDirty = dirty
			branches[i].WorktreeUnknown = !readable
			branches[i].SizeBytes = dirSizeContext(ctx, branch.WorktreePath)
		} else {
			uniqueIdx = append(uniqueIdx, i)
		}
	}
	for _, i := range uniqueIdx {
		if ctx.Err() != nil {
			return
		}
		args := []string{"-C", dir, "rev-list", "--objects", "refs/heads/" + branches[i].Name}
		if len(names) > 1 {
			args = append(args, "--not")
			for _, name := range names {
				if name != branches[i].Name {
					args = append(args, "refs/heads/"+name)
				}
			}
		}
		out, err := gitCommandContext(ctx, args...).Output()
		if err != nil {
			continue
		}
		var ids []string
		for _, line := range strings.Split(string(out), "\n") {
			if fields := strings.Fields(line); len(fields) > 0 {
				ids = append(ids, fields[0])
			}
		}
		if len(ids) == 0 {
			continue
		}
		cmd := gitCommandContext(ctx, "-C", dir, "cat-file", "--batch-check=%(objectname) %(objectsize)")
		cmd.Stdin = strings.NewReader(strings.Join(ids, "\n"))
		sizes, err := cmd.Output()
		if err != nil {
			continue
		}
		var total int64
		for _, line := range strings.Split(string(sizes), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			if size, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				total += size
			}
		}
		branches[i].SizeBytes = total
	}
}

func worktreeBranchPaths(dir string) map[string]string {
	out, err := exec.Command("git", "-C", dir, "worktree", "list", "--porcelain", "-z").Output()
	if err != nil {
		out, err = exec.Command("git", "-C", dir, "worktree", "list", "--porcelain").Output()
		if err != nil {
			return nil
		}
	}
	return parseWorktreePorcelain(string(out))
}

func parseWorktreePorcelain(out string) map[string]string {
	if strings.Contains(out, "\x00") {
		return parseWorktreeRecords(strings.Split(out, "\x00"))
	}
	return parseWorktreePlain(out)
}

func parseWorktreeRecords(lines []string) map[string]string {
	paths := make(map[string]string)
	var worktree string
	for _, line := range lines {
		if path, found := strings.CutPrefix(line, "worktree "); found {
			worktree = path
		} else if ref, found := strings.CutPrefix(line, "branch "); found {
			if name, found := strings.CutPrefix(ref, "refs/heads/"); found && worktree != "" {
				paths[name] = worktree
			}
		}
	}
	return paths
}

// parseWorktreePlain handles pre-2.36 porcelain output without -z, where a
// newline inside a worktree path splits it across lines. Lines that do not
// start a known attribute continue the path. A record whose first attribute
// line is not a well-formed HEAD line is ambiguous (the path itself likely
// contained an attribute-like line) and is dropped rather than mapped to a
// truncated path.
func parseWorktreePlain(out string) map[string]string {
	paths := make(map[string]string)
	var pathLines []string
	collecting := false
	valid := true
	sawHead := false
	sawBranch := false
	ended := false
	pendingName, pendingPath := "", ""
	reset := func() {
		pathLines = nil
		collecting = false
		valid = true
		sawHead = false
		sawBranch = false
		ended = false
		pendingName, pendingPath = "", ""
	}
	flush := func() {
		if valid && pendingName != "" {
			paths[pendingName] = pendingPath
		}
		reset()
	}
	for _, line := range strings.Split(out, "\n") {
		if path, found := strings.CutPrefix(line, "worktree "); found {
			flush()
			pathLines = []string{path}
			collecting = true
			continue
		}
		if collecting && !isWorktreeAttrLine(line) {
			pathLines = append(pathLines, line)
			continue
		}
		if collecting {
			collecting = false
			if !isWorktreeHeadLine(line) {
				valid = false
			}
		}
		if ended {
			// Only the next worktree line (handled above) or EOF may
			// follow a complete record. Anything else means the blank
			// line was inside the path, so the record is ambiguous.
			if line != "" {
				valid = false
			}
			continue
		}
		switch {
		case isWorktreeHeadLine(line):
			if sawHead || sawBranch {
				valid = false
			}
			sawHead = true
		case strings.HasPrefix(line, "branch "):
			if sawBranch {
				valid = false
			}
			sawBranch = true
			if pendingName == "" {
				if ref, found := strings.CutPrefix(line, "branch "); found && valid && sawHead {
					if name, found := strings.CutPrefix(ref, "refs/heads/"); found && len(pathLines) > 0 {
						pendingName = name
						pendingPath = strings.Join(pathLines, "\n")
					}
				}
			}
		case line == "":
			ended = true
		}
	}
	flush()
	return paths
}

func isWorktreeHeadLine(line string) bool {
	oid, found := strings.CutPrefix(line, "HEAD ")
	return found && (len(oid) == 40 || len(oid) == 64) && strings.Trim(oid, "0123456789abcdef") == ""
}

func isWorktreeAttrLine(line string) bool {
	switch {
	case line == "bare" || line == "detached" || line == "locked" || line == "prunable":
		return true
	case isWorktreeHeadLine(line):
		return true
	case strings.HasPrefix(line, "branch refs/heads/") && len(strings.Fields(line)) == 2:
		return true
	case strings.HasPrefix(line, "locked ") || strings.HasPrefix(line, "prunable "):
		return true
	}
	return false
}

// worktreeStatus reports (dirty, readable). A failed status read is not a
// clean worktree.
func worktreeStatus(ctx context.Context, path string) (bool, bool) {
	out, err := gitCommandContext(ctx, "-C", path, "status", "--porcelain").Output()
	if err != nil {
		return false, false
	}
	return strings.TrimSpace(string(out)) != "", true
}

func dirSizeContext(ctx context.Context, root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return nil
		}
		if path != root && entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func parseUpstreamTrack(track string) (ahead, behind int, gone bool) {
	track = strings.TrimSpace(track)
	if track == "[gone]" {
		return 0, 0, true
	}
	for _, part := range strings.Split(strings.Trim(track, "[]"), ",") {
		fields := strings.Fields(part)
		if len(fields) != 2 {
			continue
		}
		n, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		switch fields[0] {
		case "ahead":
			ahead = n
		case "behind":
			behind = n
		}
	}
	return ahead, behind, gone
}

func CheckoutBranch(dir, name string) error {
	return CheckoutBranchContext(context.Background(), dir, name)
}

func CheckoutBranchContext(ctx context.Context, dir, name string) error {
	if base, ok := remoteOnlyBranchBaseContext(ctx, dir, name); ok {
		trackedErr := runSwitchContext(ctx, dir, "-c", base, "--track", name)
		if trackedErr == nil {
			return nil
		}
		if ctx.Err() != nil {
			return trackedErr
		}
		// The tracked attempt may already have created the branch before
		// failing (for example a post-checkout hook); preserve its
		// diagnostic instead of masking it with an "already exists"
		// retry error. The plain fallback is only for the supported
		// no-remote case: with a configured remote whose refspec does
		// not cover this ref, creating an untracked local branch would
		// silently diverge from the requested tracking checkout.
		if branchExistsContext(ctx, dir, base) {
			return trackedErr
		}
		remote, _, _ := splitRemoteBranch(name, configuredRemotesContext(ctx, dir))
		if remoteConfiguredContext(ctx, dir, remote) {
			return trackedErr
		}
		return runSwitchContext(ctx, dir, "-c", base, name)
	}
	return runSwitchContext(ctx, dir, name)
}

func remoteConfiguredContext(ctx context.Context, dir, remote string) bool {
	return slices.Contains(configuredRemotesContext(ctx, dir), remote)
}

func branchExistsContext(ctx context.Context, dir, base string) bool {
	return gitCommandContext(ctx, "-C", dir, "show-ref", "--verify", "--quiet", "refs/heads/"+base).Run() == nil
}

func runSwitchContext(ctx context.Context, dir string, args ...string) error {
	cmd := gitMutationCommandContext(ctx, append([]string{"-C", dir, "switch"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// remoteOnlyBranchBaseContext returns the local branch name for a
// remote-tracking branch ("origin/topic") that has no local counterpart yet.
func remoteOnlyBranchBaseContext(ctx context.Context, dir, name string) (string, bool) {
	_, local, found := splitRemoteBranch(name, configuredRemotesContext(ctx, dir))
	if !found || local == "" {
		return "", false
	}
	if gitCommandContext(ctx, "-C", dir, "show-ref", "--verify", "--quiet", "refs/heads/"+name).Run() == nil {
		return "", false
	}
	if gitCommandContext(ctx, "-C", dir, "show-ref", "--verify", "--quiet", "refs/heads/"+local).Run() == nil {
		return "", false
	}
	if gitCommandContext(ctx, "-C", dir, "show-ref", "--verify", "--quiet", "refs/remotes/"+name).Run() != nil {
		return "", false
	}
	return local, true
}

func BranchName(dir string) string {
	name, _ := BranchNameContext(context.Background(), dir)
	return name
}

func BranchNameContext(ctx context.Context, dir string) (string, error) {
	// The full symbolic ref is unambiguous: rev-parse --abbrev-ref answers
	// "heads/<name>" when a tag shares the branch's name, and also for a
	// branch literally named "heads/<name>".
	if out, err := gitCommandContext(ctx, "-C", dir, "symbolic-ref", "-q", "HEAD").Output(); err == nil {
		if name, found := strings.CutPrefix(strings.TrimSpace(string(out)), "refs/heads/"); found && name != "" {
			return name, nil
		}
	} else if ctx.Err() != nil {
		return "", ctx.Err()
	}
	cmd := gitCommandContext(ctx, "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		revision, revisionErr := RevisionIdentityContext(ctx, dir)
		if revisionErr != nil || revision != "" {
			return "", err
		}
		out, err = gitCommandContext(ctx, "-C", dir, "symbolic-ref", "--short", "-q", "HEAD").Output()
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", err
		}
	}
	return strings.TrimSpace(string(out)), nil
}

type LogEntry struct {
	// Hash is presentation-only; Ref is the stable full object identity.
	Hash    string
	Ref     string
	Message string
}

type ObjectID string

type LogPage struct {
	Entries []LogEntry
	HasMore bool
}

func Log(dir string, n int) []LogEntry {
	entries, _ := LogWithError(dir, n)
	return entries
}

func LogWithError(dir string, n int) ([]LogEntry, error) {
	return LogWithErrorContext(context.Background(), dir, n)
}

func LogWithErrorContext(ctx context.Context, dir string, n int) ([]LogEntry, error) {
	revision, err := RevisionObjectIDContext(ctx, dir)
	if err != nil {
		return nil, err
	}
	page, err := LogPageContext(ctx, dir, revision, 0, n)
	return page.Entries, err
}

// LogPageContext reads one bounded page from an immutable commit snapshot.
// anchor must be the full object ID returned by RevisionObjectIDContext.
func LogPageContext(ctx context.Context, dir string, anchor ObjectID, offset, limit int) (LogPage, error) {
	if anchor == "" || limit <= 0 {
		return LogPage{}, nil
	}
	if !isFullObjectID(string(anchor)) {
		return LogPage{}, fmt.Errorf("invalid full object ID %q", anchor)
	}
	if offset < 0 {
		offset = 0
	}
	cmd := gitCommandContext(ctx, "-C", dir, "log",
		fmt.Sprintf("--skip=%d", offset), fmt.Sprintf("-%d", limit+1),
		"-z", "--pretty=format:%H%x00%h%x00%s", string(anchor))
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return LogPage{}, ctx.Err()
		}
		return LogPage{}, err
	}
	fields := bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0})
	entries := make([]LogEntry, 0, len(fields)/3)
	for index := 0; index+2 < len(fields); index += 3 {
		ref, hash := string(fields[index]), string(fields[index+1])
		if ref == "" || hash == "" {
			continue
		}
		entries = append(entries, LogEntry{Hash: hash, Ref: ref, Message: string(fields[index+2])})
	}
	page := LogPage{HasMore: len(entries) > limit}
	if page.HasMore {
		entries = entries[:limit]
	}
	page.Entries = entries
	return page, nil
}

func CommitAuthoredAt(dir, ref string) (time.Time, error) {
	return CommitAuthoredAtContext(context.Background(), dir, ref)
}

func CommitAuthoredAtContext(ctx context.Context, dir, ref string) (time.Time, error) {
	out, err := gitCommandContext(ctx, "-C", dir, "show", "-s", "--format=%aI", ref).Output()
	if err != nil {
		if ctx.Err() != nil {
			return time.Time{}, ctx.Err()
		}
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(string(out)))
}

func CommitFiles(dir, hash string) ([]FileStatus, error) {
	return CommitFilesContext(context.Background(), dir, hash)
}

func CommitFilesContext(ctx context.Context, dir, hash string) ([]FileStatus, error) {
	out, err := gitCommandContext(ctx, "-C", dir, "show", "--name-status",
		"--diff-merges=first-parent", "-M", "-C", "--find-copies-harder", "--format=", "-z", hash).Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return parseNameStatusZ(out), nil
}

func parseNameStatusZ(out []byte) []FileStatus {
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	var files []FileStatus
	for i := 0; i < len(fields); {
		code := fields[i]
		if code == "" {
			i++
			continue
		}
		status := code[:1]
		if status == "R" || status == "C" {
			if i+2 >= len(fields) {
				break
			}
			files = append(files, FileStatus{Status: status, OldPath: fields[i+1], Path: fields[i+2]})
			i += 3
			continue
		}
		if i+1 >= len(fields) {
			break
		}
		files = append(files, FileStatus{Status: status, Path: fields[i+1]})
		i += 2
	}
	return files
}

func commitIdentityAndFirstParent(ctx context.Context, dir, ref string) (string, string, error) {
	out, err := gitCommandContext(ctx, "-C", dir, "rev-list", "--parents", "-n", "1", ref, "--").Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", err
	}
	refs := strings.Fields(string(out))
	if len(refs) == 0 {
		return "", "", fmt.Errorf("revision has no identity")
	}
	parent := ""
	if len(refs) > 1 {
		parent = refs[1]
	}
	return refs[0], parent, nil
}

func CommitFileDiff(dir, hash string, file FileStatus) (string, error) {
	return CommitFileDiffContext(context.Background(), dir, hash, file)
}

func CommitFileDiffContext(ctx context.Context, dir, hash string, file FileStatus) (string, error) {
	commit, parent, err := commitIdentityAndFirstParent(ctx, dir, hash)
	if err != nil {
		return "", err
	}
	// Diff against the resolved first parent so merge commits with a pathspec
	// don't return empty output on older Git versions (e.g. git 2.34).
	var args []string
	if parent != "" {
		args = []string{"-C", dir, "--literal-pathspecs", "diff", "-M", "-C", "--find-copies-harder", parent, commit, "--"}
	} else {
		args = []string{"-C", dir, "--literal-pathspecs", "show", "-M", "-C", "--find-copies-harder", "--format=", commit, "--"}
	}
	if file.OldPath != "" && file.OldPath != file.Path {
		args = append(args, file.OldPath)
	}
	args = append(args, file.Path)
	out, err := gitCommandContext(ctx, args...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	return string(out), nil
}

func CommitMessage(dir, hash string) (string, error) {
	return CommitMessageContext(context.Background(), dir, hash)
}

func CommitMessageContext(ctx context.Context, dir, hash string) (string, error) {
	out, err := gitCommandContext(ctx, "-C", dir, "show", "-s", "--format=%B", hash).Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

type BlameInfo struct {
	Author string
	Time   time.Time
}

func BlameLine(ctx context.Context, dir, file string, line int) *BlameInfo {
	return blameLine(ctx, dir, file, line, nil)
}

// BlameLineContents blames line of contents, the unsaved text of file, so
// line numbers match the editor rather than the file on disk.
func BlameLineContents(ctx context.Context, dir, file string, line int, contents string) *BlameInfo {
	return blameLine(ctx, dir, file, line, &contents)
}

func blameLine(ctx context.Context, dir, file string, line int, contents *string) *BlameInfo {
	args := []string{"-C", dir, "blame", "-L", fmt.Sprintf("%d,%d", line, line), "--porcelain"}
	if contents != nil {
		args = append(args, "--contents", "-")
	}
	cmd := gitCommandContext(ctx, append(args, "--", file)...)
	if contents != nil {
		cmd.Stdin = strings.NewReader(*contents)
	}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	// Lines not committed yet carry the all-zero object ID.
	if hash, _, _ := strings.Cut(string(out), " "); strings.Trim(hash, "0") == "" {
		return nil
	}

	info := &BlameInfo{}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "author ") {
			info.Author = strings.TrimPrefix(l, "author ")
		} else if strings.HasPrefix(l, "author-time ") {
			ts, err := strconv.ParseInt(strings.TrimPrefix(l, "author-time "), 10, 64)
			if err == nil {
				info.Time = time.Unix(ts, 0)
			}
		}
	}

	if info.Author == "" {
		return nil
	}
	return info
}

func FormatRelativeTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		m := int(d.Minutes())
		if m == 1 {
			return "1 minute ago"
		}
		return fmt.Sprintf("%d minutes ago", m)
	case d < 24*time.Hour:
		h := int(d.Hours())
		if h == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", h)
	case d < 30*24*time.Hour:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "1 day ago"
		}
		return fmt.Sprintf("%d days ago", days)
	case d < 365*24*time.Hour:
		months := int(d.Hours() / 24 / 30)
		if months <= 1 {
			return "1 month ago"
		}
		return fmt.Sprintf("%d months ago", months)
	default:
		years := int(d.Hours() / 24 / 365)
		if years == 1 {
			return "1 year ago"
		}
		return fmt.Sprintf("%d years ago", years)
	}
}

func HeadSHA(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func RevisionIdentity(dir string) string {
	identity, _ := RevisionIdentityContext(context.Background(), dir)
	return identity
}

// RevisionIdentityContext returns empty success only when Git verifies that
// HEAD names an unborn branch whose ref does not yet exist.
func RevisionIdentityContext(ctx context.Context, dir string) (string, error) {
	out, err := gitCommandContext(ctx, "-C", dir, "rev-parse", "--verify", "HEAD").Output()
	if err == nil {
		return strings.TrimSpace(string(out)), nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	unborn, verifyErr := verifyUnbornHEADContext(ctx, dir)
	if verifyErr != nil {
		return "", errors.Join(err, fmt.Errorf("verify unborn HEAD: %w", verifyErr))
	}
	if unborn {
		return "", nil
	}
	return "", err
}

func RevisionObjectIDContext(ctx context.Context, dir string) (ObjectID, error) {
	identity, err := RevisionIdentityContext(ctx, dir)
	if err != nil || identity == "" {
		return ObjectID(identity), err
	}
	if !isFullObjectID(identity) {
		return "", fmt.Errorf("git returned an invalid full object ID %q", identity)
	}
	return ObjectID(identity), nil
}

func isFullObjectID(identity string) bool {
	return (len(identity) == 40 || len(identity) == 64) && strings.Trim(identity, "0123456789abcdef") == ""
}

func verifyUnbornHEADContext(ctx context.Context, dir string) (bool, error) {
	out, err := gitCommandContext(ctx, "-C", dir, "symbolic-ref", "-q", "HEAD").Output()
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, err
	}
	ref := strings.TrimSpace(string(out))
	if ref == "" {
		return false, fmt.Errorf("symbolic HEAD has no ref")
	}
	err = gitCommandContext(ctx, "-C", dir, "show-ref", "--verify", "--quiet", ref).Run()
	if err == nil {
		return false, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		return true, nil
	}
	return false, err
}

func RemoteURL(dir string) string {
	cmd := exec.Command("git", "-C", dir, "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func Permalink(dir, filePath string, line int) string {
	remote := RemoteURL(dir)
	if remote == "" {
		return ""
	}
	sha := HeadSHA(dir)
	if sha == "" {
		return ""
	}

	baseURL := remoteToHTTPS(remote)
	if baseURL == "" {
		return ""
	}

	// dir comes from rev-parse with symlinks resolved, so the file must be too.
	if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
		filePath = resolved
	}
	relPath, err := filepath.Rel(dir, filePath)
	if err != nil {
		return ""
	}
	segments := strings.Split(filepath.ToSlash(relPath), "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}

	return fmt.Sprintf("%s/blob/%s/%s#L%d", baseURL, sha, strings.Join(segments, "/"), line+1)
}

func remoteToHTTPS(remote string) string {
	remote = strings.TrimSpace(remote)
	if strings.HasPrefix(remote, "git@") {
		remote = strings.TrimPrefix(remote, "git@")
		remote = strings.Replace(remote, ":", "/", 1)
		remote = "https://" + remote
	}
	if u, err := url.Parse(remote); err == nil && u.Host != "" {
		if u.Scheme == "ssh" || u.Scheme == "git" {
			u.Host = u.Hostname()
		}
		u.Scheme = "https"
		u.User = nil
		remote = u.String()
	}
	remote = strings.TrimSuffix(remote, ".git")
	return remote
}

func IgnoredFiles(dir string, paths []string) map[string]bool {
	return IgnoredFilesContext(context.Background(), dir, paths)
}

func IgnoredFilesContext(ctx context.Context, dir string, paths []string) map[string]bool {
	if len(paths) == 0 {
		return nil
	}
	cmd := gitCommandContext(ctx, "-C", dir, "check-ignore", "--stdin", "-z")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	out, _ := cmd.Output()
	result := make(map[string]bool)
	for _, path := range strings.Split(string(out), "\x00") {
		if path != "" {
			result[path] = true
		}
	}
	return result
}

func ShowFile(dir, path, ref string) (string, error) {
	return ShowFileContext(context.Background(), dir, path, ref)
}

func ShowFileContext(ctx context.Context, dir, path, ref string) (string, error) {
	return showString(ctx, dir, ref+":"+path)
}

// showString reads a blob into a string sized from the blob, so a large file
// is neither regrown while it is read nor copied into the string afterwards.
func showString(ctx context.Context, dir, spec string) (string, error) {
	var sb strings.Builder
	if out, err := gitCommandContext(ctx, "-C", dir, "cat-file", "-s", spec).Output(); err == nil {
		if size, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil {
			sb.Grow(size)
		}
	}
	cmd := gitCommandContext(ctx, "-C", dir, "show", spec)
	cmd.Stdout = &sb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	return sb.String(), nil
}

func ShowFileBytesContext(ctx context.Context, dir, path, ref string) ([]byte, error) {
	spec := ref + ":" + path
	cmd := gitCommandContext(ctx, "-C", dir, "show", spec)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return out, nil
}

func ShowIndexFileBytesContext(ctx context.Context, dir, path string, stage int) ([]byte, error) {
	spec := fmt.Sprintf(":%d:%s", stage, path)
	cmd := gitCommandContext(ctx, "-C", dir, "show", spec)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return out, nil
}

type IndexEntry struct {
	Mode   string
	Object string
	Stage  int
}

func IndexEntriesContext(ctx context.Context, dir, path string) ([]IndexEntry, error) {
	out, err := gitCommandContext(ctx, "-C", dir, "--literal-pathspecs", "ls-files", "--stage", "-z", "--", path).Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	entries := make([]IndexEntry, 0, 3)
	for len(out) > 0 {
		end := bytes.IndexByte(out, 0)
		if end < 0 {
			break
		}
		record := out[:end]
		out = out[end+1:]
		tab := bytes.IndexByte(record, '\t')
		if tab < 0 || string(record[tab+1:]) != path {
			continue
		}
		fields := strings.Fields(string(record[:tab]))
		if len(fields) != 3 {
			continue
		}
		stage, parseErr := strconv.Atoi(fields[2])
		if parseErr != nil {
			continue
		}
		entries = append(entries, IndexEntry{Mode: fields[0], Object: fields[1], Stage: stage})
	}
	return entries, nil
}

type TreeEntry struct {
	Mode   string
	Object string
}

func TreeEntryContext(ctx context.Context, dir, revision, path string) (TreeEntry, bool, error) {
	if revision == "" {
		return TreeEntry{}, false, nil
	}
	out, err := gitCommandContext(ctx, "-C", dir, "--literal-pathspecs", "ls-tree", "-z", revision, "--", path).Output()
	if err != nil {
		if ctx.Err() != nil {
			return TreeEntry{}, false, ctx.Err()
		}
		return TreeEntry{}, false, err
	}
	end := bytes.IndexByte(out, 0)
	if end < 0 {
		end = len(out)
	}
	record := out[:end]
	tab := bytes.IndexByte(record, '\t')
	if tab < 0 || string(record[tab+1:]) != path {
		return TreeEntry{}, false, nil
	}
	fields := strings.Fields(string(record[:tab]))
	if len(fields) != 3 {
		return TreeEntry{}, false, nil
	}
	return TreeEntry{Mode: fields[0], Object: fields[2]}, true, nil
}

// DiffWorktreeFile diffs the index against the working tree.
func DiffWorktreeFile(dir, path string) (string, error) {
	return diffPaths(context.Background(), dir, nil, path)
}

// DiffStagedFile diffs HEAD against the index. Pass the old and new path of a
// staged rename to get a rename diff.
func DiffStagedFile(dir string, paths ...string) (string, error) {
	return diffPaths(context.Background(), dir, []string{"--cached", "-M"}, paths...)
}

func diffPaths(ctx context.Context, dir string, flags []string, paths ...string) (string, error) {
	args := append([]string{"-C", dir, "--literal-pathspecs", "diff"}, flags...)
	args = append(args, "--")
	for _, p := range paths {
		args = append(args, filepath.Join(dir, p))
	}
	out, err := gitCommandContext(ctx, args...).Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ShowIndexFileContext reads a file's stage-0 blob from the index.
func ShowIndexFileContext(ctx context.Context, dir, path string) (string, error) {
	return showString(ctx, dir, ":0:"+path)
}

// IsUnmergedContext reports whether path has unresolved merge conflicts: the
// index then holds its conflict stages instead of a single staged version.
func IsUnmergedContext(ctx context.Context, dir, path string) bool {
	out, err := gitCommandContext(ctx, "-C", dir, "--literal-pathspecs", "ls-files", "--unmerged", "--", path).Output()
	return err == nil && len(bytes.TrimSpace(out)) > 0
}

func DiffWorkingTreeFileContext(ctx context.Context, dir, revision string, status FileStatus) (string, error) {
	path := filepath.Join(dir, status.Path)
	if revision == "" || status.Status == "?" {
		return diffFileFromEmptyContext(ctx, dir, path)
	}
	paths := []string{status.Path}
	if status.OldPath != "" && status.OldPath != status.Path {
		paths = []string{status.OldPath, status.Path}
	}
	args := []string{"-C", dir, "--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", revision, "--"}
	args = append(args, paths...)
	out, err := gitCommandContext(ctx, args...).Output()
	if err != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(out), err
}

func DiffCurrentFileContext(ctx context.Context, dir, revision string, status FileStatus) (string, error) {
	path := filepath.Join(dir, status.Path)
	if !status.Staged && status.Status == "?" {
		return diffFileFromEmptyContext(ctx, dir, path)
	}
	paths := []string{status.Path}
	if status.OldPath != "" && status.OldPath != status.Path {
		paths = []string{status.OldPath, status.Path}
	}
	args := []string{"-C", dir, "--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--submodule=short"}
	if status.Staged {
		args = append(args, "--cached")
		if revision != "" {
			args = append(args, revision)
		}
	}
	args = append(args, "--")
	args = append(args, paths...)
	out, err := gitCommandContext(ctx, args...).Output()
	if err != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(out), err
}

func diffFileFromEmptyContext(ctx context.Context, dir, path string) (string, error) {
	cmd := gitCommandContext(ctx, "-C", dir, "diff", "--no-ext-diff", "--no-textconv", "--no-index", "--", "/dev/null", path)
	out, err := cmd.Output()
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		return string(out), nil
	}
	if err != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(out), err
}
