package plugin

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Git can ignore an empty .git directory and discover an enclosing repository.
func isGitCheckout(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		return false
	}
	out, err := remoteGitCommand("-C", dir, "rev-parse", "--is-inside-work-tree", "--show-prefix").Output()
	// At the root, the working-tree check is true and the prefix line is empty.
	return err == nil && strings.ReplaceAll(string(out), "\r\n", "\n") == "true\n\n"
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
