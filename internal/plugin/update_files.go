package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const pluginBackupDir = ".ttt-plugin-backups"

func checkoutBackupSlot(pluginsDir, name string, create bool) (string, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." || strings.EqualFold(name, pluginBackupDir) {
		return "", fmt.Errorf("invalid plugin backup name %q", name)
	}
	dir := pluginsDir
	for _, part := range []string{pluginBackupDir, name} {
		dir = filepath.Join(dir, part)
		if create {
			if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("plugin backup path is not a directory: %s", dir)
		}
	}
	return dir, nil
}

func checkoutLockMarker(name string) []byte {
	return []byte("ttt plugin update\n" + name + "\n")
}

// Keep this file in place: the OS lock is released by Close or process exit.
func lockCheckoutSlot(slot string) (*os.File, error) {
	root, err := os.OpenRoot(slot)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile("transaction.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := tryCheckoutLock(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("another plugin update may be in progress at %s: %w", slot, err)
	}
	return f, nil
}

func markedCheckoutFile(checkout, file, name string) os.FileInfo {
	for _, dir := range []string{checkout, filepath.Join(checkout, ".git")} {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return nil
		}
	}
	lockPath := filepath.Join(checkout, ".git", file)
	want := checkoutLockMarker(name)
	owner, err := os.Lstat(lockPath)
	if err != nil || !owner.Mode().IsRegular() || owner.Size() != int64(len(want)) {
		return nil
	}
	f, err := os.Open(lockPath)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !os.SameFile(owner, info) {
		return nil
	}
	data := make([]byte, len(want))
	if _, err := io.ReadFull(f, data); err != nil || !bytes.Equal(data, want) {
		return nil
	}
	return info
}

// A pending tree can only be the outgoing checkout. Its marked Git lock binds it
// to this installation name. A retained previous tree never triggers a restore.
func recoverPluginCheckout(pluginsDir, name string) error {
	slot, err := checkoutBackupSlot(pluginsDir, name, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	pending := filepath.Join(slot, "pending")
	dst := filepath.Join(pluginsDir, name)
	lockName := filepath.Join(".git", "index.lock")
	if _, err := os.Lstat(pending); errors.Is(err, os.ErrNotExist) && markedCheckoutFile(dst, "index.lock", name) == nil {
		return nil
	}
	guard, err := lockCheckoutSlot(slot)
	if err != nil {
		return err
	}
	defer func() { _ = guard.Close() }()
	if _, err := os.Lstat(pending); errors.Is(err, os.ErrNotExist) {
		// A process can exit just before the first rename, or just after rollback.
		return releaseCheckoutLock(filepath.Join(dst, lockName), markedCheckoutFile(dst, "index.lock", name))
	}
	owner := markedCheckoutFile(pending, "index.lock", name)
	if owner == nil {
		return fmt.Errorf("unrecognized pending plugin checkout at %s", pending)
	}
	_, err = os.Lstat(dst)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(pending, dst); err != nil {
			return fmt.Errorf("restore interrupted plugin update from %s: %w", pending, err)
		}
		slog.Info("restored plugin after interrupted update", "path", dst)
		return releaseCheckoutLock(filepath.Join(dst, lockName), owner)
	}
	if err != nil {
		return err
	}
	return retainPreviousCheckout(slot, owner)
}

func releaseCheckoutLock(path string, owner os.FileInfo) error {
	if owner == nil {
		return nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil && os.SameFile(info, owner) {
		return os.Remove(path)
	}
	return err
}

func retainPreviousCheckout(slot string, owner os.FileInfo) error {
	pending := filepath.Join(slot, "pending")
	previous := filepath.Join(slot, "previous")
	name := filepath.Base(slot)
	const archived = "ttt-previous-checkout"
	if lock := markedCheckoutFile(pending, "index.lock", name); owner == nil || lock == nil || !os.SameFile(lock, owner) {
		return fmt.Errorf("plugin checkout lock changed at %s", pending)
	}
	_, statErr := os.Lstat(previous)
	if statErr == nil && markedCheckoutFile(previous, archived, name) == nil && markedCheckoutFile(previous, "index.lock", name) == nil {
		return fmt.Errorf("unrecognized previous plugin checkout at %s", previous)
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if _, err := os.Lstat(filepath.Join(previous, ".git", "index.lock")); !errors.Is(err, os.ErrNotExist) && markedCheckoutFile(previous, "index.lock", name) == nil {
		return fmt.Errorf("previous plugin checkout has a Git lock at %s", previous)
	}
	if err := os.RemoveAll(previous); err != nil {
		return err
	}
	if err := os.Rename(pending, previous); err != nil {
		return err
	}
	lock := filepath.Join(previous, ".git", "index.lock")
	marker := filepath.Join(previous, ".git", archived)
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		if markedCheckoutFile(previous, archived, name) != nil {
			return releaseCheckoutLock(lock, owner)
		}
		return fmt.Errorf("archive marker already exists at %s", marker)
	}
	return os.Rename(lock, marker)
}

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
	name := filepath.Base(dst)
	slot, err := checkoutBackupSlot(filepath.Dir(dst), name, true)
	if err != nil {
		return err
	}
	guard, err := lockCheckoutSlot(slot)
	if err != nil {
		return err
	}
	defer func() { _ = guard.Close() }()
	if _, err := os.Lstat(filepath.Join(slot, "pending")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("resolve the pending plugin update in %s before publishing", slot)
	}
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
	_, writeErr := lock.Write(checkoutLockMarker(name))
	owner, statErr := lock.Stat()
	closeErr := lock.Close()
	lockPath := filepath.Join(dst, lockName)
	defer func() {
		if err := releaseCheckoutLock(lockPath, owner); err != nil {
			slog.Warn("release plugin checkout lock", "path", lockPath, "error", err)
		}
	}()
	if err := errors.Join(writeErr, statErr, closeErr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	previous := filepath.Join(slot, "pending")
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
	_, err = swapPluginDirectory(stage, dst, previous, verify, os.Rename)
	if err == nil {
		if archiveErr := retainPreviousCheckout(slot, owner); archiveErr != nil {
			slog.Warn("retain previous plugin checkout", "path", slot, "error", archiveErr)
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
