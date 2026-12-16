package git

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/scm"
)

var _ scm.MetadataWatch = repository{}

// WatchPaths returns the git metadata files rewritten by a commit, stage,
// checkout, or fetch. The index and reflogs catch operations that do not move
// HEAD, while the current branch ref and packed refs catch commits and fetches.
func (r repository) WatchPaths() []string {
	gitDir := r.gitDir()
	if gitDir == "" {
		return nil
	}
	commonDir := gitCommonDir(gitDir)
	paths := []string{
		filepath.Join(gitDir, "index"),
		filepath.Join(gitDir, "HEAD"),
		filepath.Join(gitDir, "COMMIT_EDITMSG"),
		filepath.Join(gitDir, "MERGE_HEAD"),
		filepath.Join(gitDir, "CHERRY_PICK_HEAD"),
		filepath.Join(gitDir, "REVERT_HEAD"),
		filepath.Join(gitDir, "FETCH_HEAD"),
		filepath.Join(gitDir, "ORIG_HEAD"),
		filepath.Join(gitDir, "logs", "HEAD"),
		filepath.Join(commonDir, "packed-refs"),
	}
	if ref := headRef(gitDir); ref != "" {
		paths = append(paths, filepath.Join(commonDir, filepath.FromSlash(ref)))
	}
	return paths
}

// gitDir resolves the repository's metadata directory. A linked worktree has a
// .git file holding the gitdir path instead of a directory.
func (r repository) gitDir() string {
	path := filepath.Join(r.root, ".git")
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		return path
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(data), "\n")
	dir, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
	if !ok {
		return ""
	}
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(r.root, dir)
	}
	return filepath.Clean(dir)
}

// gitCommonDir follows a linked worktree's commondir file so shared refs are
// watched in the main repository.
func gitCommonDir(gitDir string) string {
	data, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return gitDir
	}
	dir := strings.TrimSpace(string(data))
	if dir == "" {
		return gitDir
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(gitDir, dir)
	}
	return filepath.Clean(dir)
}

func headRef(gitDir string) string {
	data, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(data))
	ref, ok := strings.CutPrefix(line, "ref: ")
	if !ok {
		return ""
	}
	return filepath.ToSlash(strings.TrimSpace(ref))
}
