//go:build linux

package clipboard

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	cldStopped       = 5
	cancelStopBudget = 100 * time.Millisecond
)

func configureCommand(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		if c.Process == nil {
			return nil
		}
		// Freeze only the launcher first so it cannot finish publishing and
		// spawn a selection daemon between our liveness check and group kill.
		if err := c.Process.Signal(syscall.SIGSTOP); errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		pid := c.Process.Pid
		deadline := time.Now().Add(cancelStopBudget)
		for i := 0; ; i++ {
			var si unix.Siginfo
			err := unix.Waitid(unix.P_PID, pid, &si, unix.WEXITED|unix.WSTOPPED|unix.WNOHANG|unix.WNOWAIT, nil)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.ECHILD) {
				return os.ErrProcessDone
			}
			if err != nil {
				break
			}
			if si.Signo != 0 {
				if si.Code != cldStopped {
					// Launcher already exited; leave any selection-serving child alive.
					return os.ErrProcessDone
				}
				// Launcher is stopped in the kernel and cannot exit or be reaped
				// by c.Process.Wait; safe to terminate the whole process group.
				killErr := unix.Kill(-pid, unix.SIGKILL)
				if errors.Is(killErr, unix.ESRCH) {
					return os.ErrProcessDone
				}
				return killErr
			}
			if time.Now().After(deadline) {
				break
			}
			if i < 4 {
				runtime.Gosched()
			} else {
				time.Sleep(time.Millisecond)
			}
		}
		// Without positive CLD_STOPPED confirmation, only kill the direct
		// launcher so a helper that already exited cannot lose its daemon.
		return c.Process.Kill()
	}
}
