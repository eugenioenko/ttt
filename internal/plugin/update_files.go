package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// rev-parse probe behind a var so tests can simulate a git refusal. Stdout
// and stderr stay separate: diagnostic trace on stderr must not corrupt the
// stdout comparison.
var revParseCheckout = func(dir string) (stdout, stderr []byte, err error) {
	cmd := remoteGitCommand("-C", dir, "rev-parse", "--is-inside-work-tree", "--show-prefix")
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.Bytes(), errBuf.Bytes(), err
}

// Git can ignore an empty .git directory and discover an enclosing repository.
func isGitCheckout(dir string) (bool, error) {
	gitPath := filepath.Join(dir, ".git")
	info, err := os.Stat(gitPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("stat git metadata in %s: %w", dir, err)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return false, nil
	}
	out, stderr, err := revParseCheckout(dir)
	if err == nil {
		// At the root, the working-tree check is true and the prefix line is empty.
		return strings.ReplaceAll(string(out), "\r\n", "\n") == "true\n\n", nil
	}
	// A failed rev-parse on real git metadata (e.g. a dubious-ownership
	// refusal) must not be read as a plain copy: Fetch would clone over the
	// checkout and lose local changes. Empty or invalid metadata is a plain
	// copy and keeps the fallback path.
	head, headErr := hasGitHead(dir, gitPath, info)
	if headErr != nil {
		return false, headErr
	}
	if !head && !isGitAccessError(string(stderr)) {
		return false, nil
	}
	return false, fmt.Errorf("git rev-parse failed in %s: %s: %w", dir, strings.TrimSpace(string(stderr)), err)
}

func isGitAccessError(out string) bool {
	lower := strings.ToLower(out)
	return strings.Contains(lower, "dubious ownership") ||
		strings.Contains(lower, "unsafe repository") ||
		strings.Contains(lower, "owned by someone else") ||
		strings.Contains(lower, "permission denied")
}

func hasGitHead(dir, gitPath string, info os.FileInfo) (bool, error) {
	if info.IsDir() {
		_, err := os.Stat(filepath.Join(gitPath, "HEAD"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("stat git HEAD in %s: %w", dir, err)
		}
		return err == nil, nil
	}
	data, err := os.ReadFile(gitPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read git metadata in %s: %w", dir, err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" || target == line {
		return false, nil
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	_, err = os.Stat(filepath.Join(target, "HEAD"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("stat git HEAD in %s: %w", dir, err)
	}
	return err == nil, nil
}

func replacePluginDirectory(dst string, prepare func(string) error) error {
	return replacePluginDirectoryWithRename(dst, prepare, os.Rename)
}

func replacePluginDirectoryWithRename(dst string, prepare func(string) error, rename func(string, string) error) error {
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".ttt-plugin-update-*")
	if err != nil {
		return fmt.Errorf("stage plugin update: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			if err := os.RemoveAll(stage); err != nil {
				slog.Warn("clean up plugin update", "path", stage, "error", err)
			}
		}
	}()
	next := filepath.Join(stage, "next")
	if err := prepare(next); err != nil {
		return err
	}
	previous := filepath.Join(stage, "previous")
	if err := rename(dst, previous); err != nil {
		return fmt.Errorf("back up installed plugin: %w", err)
	}
	if err := rename(next, dst); err != nil {
		if rollbackErr := rename(previous, dst); rollbackErr != nil {
			// The backup is the only remaining copy of the installed plugin.
			cleanup = false
			return errors.Join(err, fmt.Errorf("restore plugin from %s: %w", previous, rollbackErr))
		}
		return fmt.Errorf("replace plugin: %w", err)
	}
	return nil
}
