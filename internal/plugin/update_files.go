package plugin

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

func verifyStagedGitPaths(ctx context.Context, stage string) error {
	data, err := remoteGitOutput(ctx, "-C", stage, "rev-parse", "--path-format=absolute", "--show-toplevel", "--absolute-git-dir", "--git-common-dir", "--git-path", "index", "--git-path", "objects")
	if err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(stage)
	if err != nil {
		return err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	paths := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	want := []string{".", ".git", ".git", ".git/index", ".git/objects"}
	if len(paths) == len(want) {
		for i, name := range want {
			rel, err := filepath.Rel(filepath.Join(root, name), filepath.FromSlash(strings.TrimSuffix(paths[i], "\r")))
			if err != nil || rel != "." {
				return fmt.Errorf("update this plugin with redirected Git storage directly: %s", paths[i])
			}
		}
		return nil
	}
	return fmt.Errorf("cannot verify the staged plugin's Git storage")
}

func publishPluginCheckout(ctx context.Context, stage, dst string, initial [sha256.Size]byte) error {
	root, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	lockName := filepath.Join(".git", "index.lock")
	lock, err := root.OpenFile(lockName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	_ = root.Close()
	if err != nil {
		return fmt.Errorf("lock plugin checkout for update: %w", err)
	}
	owner, statErr := lock.Stat()
	closeErr := lock.Close()
	lockPath := filepath.Join(dst, lockName)
	defer func() {
		if info, err := os.Lstat(lockPath); err == nil && owner != nil && os.SameFile(info, owner) {
			if err := os.Remove(lockPath); err != nil {
				slog.Warn("release plugin checkout lock", "path", lockPath, "error", err)
			}
		}
	}()
	if err := errors.Join(statErr, closeErr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	backup, err := os.MkdirTemp(filepath.Dir(dst), ".ttt-plugin-backup-*")
	if err != nil {
		return err
	}
	previous := filepath.Join(backup, "previous")
	// Verify after moving the live tree aside: editors do not honor Git's index lock.
	verify := func() error {
		info, err := os.Lstat(filepath.Join(previous, lockName))
		if err != nil || !os.SameFile(info, owner) {
			return fmt.Errorf("plugin checkout lock changed during update")
		}
		current, err := snapshotPluginCheckout(ctx, previous, "", owner)
		if err != nil {
			return err
		}
		if current != initial {
			return fmt.Errorf("plugin checkout changed during update. Retry to include local edits")
		}
		return ctx.Err()
	}
	keep, err := swapPluginDirectory(stage, dst, previous, verify, os.Rename)
	if err == nil || keep {
		lockPath = filepath.Join(previous, lockName)
	}
	if !keep {
		if cleanupErr := os.RemoveAll(backup); cleanupErr != nil {
			slog.Warn("clean up plugin update", "path", backup, "error", cleanupErr)
		}
	}
	return err
}

func replacePluginDirectory(ctx context.Context, src, dst string) error {
	return replacePluginDirectoryWithRename(ctx, src, dst, os.Rename)
}

func replacePluginDirectoryWithRename(ctx context.Context, src, dst string, rename func(string, string) error) error {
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
	if err := copyDir(ctx, src, next); err != nil {
		return fmt.Errorf("stage plugin files: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	keep, err := swapPluginDirectory(next, dst, filepath.Join(stage, "previous"), nil, rename)
	cleanup = !keep
	return err
}

func swapPluginDirectory(next, dst, previous string, verify func() error, rename func(string, string) error) (keepBackup bool, err error) {
	if err := rename(dst, previous); err != nil {
		return false, fmt.Errorf("back up installed plugin: %w", err)
	}
	if verify != nil {
		err = verify()
	}
	if err == nil {
		if replaceErr := rename(next, dst); replaceErr != nil {
			err = fmt.Errorf("replace plugin: %w", replaceErr)
		}
	}
	if err != nil {
		if rollbackErr := rename(previous, dst); rollbackErr != nil {
			// The backup is the only remaining copy of the installed plugin.
			return true, errors.Join(err, fmt.Errorf("restore plugin from %s: %w", previous, rollbackErr))
		}
		return false, err
	}
	return false, nil
}
