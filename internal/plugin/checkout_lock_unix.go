//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package plugin

import (
	"os"

	"golang.org/x/sys/unix"
)

func tryCheckoutLock(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}
