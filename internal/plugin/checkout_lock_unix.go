//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package plugin

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func tryCheckoutLock(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

func isCheckoutSlotBusy(err error) bool {
	return errors.Is(err, unix.EWOULDBLOCK)
}

func allocateCheckoutArchive(pluginsDir string) (string, error) {
	// Serialize the initial mkdir and marker write. Mkdir never replaces a
	// directory created by a concurrent install, even if it is still empty.
	parent, err := os.Open(pluginsDir)
	if err != nil {
		return "", err
	}
	defer func() { _ = parent.Close() }()
	deadline := time.Now().Add(time.Second)
	for {
		err := tryCheckoutLock(parent)
		if err == nil {
			break
		}
		if !isCheckoutSlotBusy(err) || !waitForCheckout(deadline) {
			return "", err
		}
	}
	return selectCheckoutArchive(pluginsDir, func(dir string) error {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
		return writeArchiveMarker(dir)
	})
}
