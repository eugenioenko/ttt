package plugin

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func tryCheckoutLock(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}

func isCheckoutSlotBusy(err error) bool {
	return errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func allocateCheckoutArchive(pluginsDir string) (string, error) {
	// MoveFile publishes an initialized directory and cannot replace a path
	// claimed by another process. Windows cannot flock the plugins directory.
	stage, err := os.MkdirTemp(pluginsDir, ".ttt-archive-init-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if stage != "" {
			_ = os.Remove(filepath.Join(stage, archiveMarker))
			_ = os.Remove(stage)
		}
	}()
	if err := writeArchiveMarker(stage); err != nil {
		return "", err
	}
	from, err := windows.UTF16PtrFromString(stage)
	if err != nil {
		return "", err
	}
	return selectCheckoutArchive(pluginsDir, func(dir string) error {
		to, err := windows.UTF16PtrFromString(dir)
		if err != nil {
			return err
		}
		if err := windows.MoveFile(from, to); err != nil {
			if _, statErr := os.Lstat(dir); statErr == nil {
				return os.ErrExist
			}
			return err
		}
		stage = ""
		return nil
	})
}
