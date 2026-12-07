//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package plugin

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func tryCheckoutLock(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

func isCheckoutSlotBusy(err error) bool {
	return errors.Is(err, unix.EWOULDBLOCK)
}
