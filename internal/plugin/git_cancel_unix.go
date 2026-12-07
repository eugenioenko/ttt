//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package plugin

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func configureRemoteGitCancel(cmd *exec.Cmd) {
	terminate := cmd.Cancel
	cmd.Cancel = func() error {
		pgid := cmd.Process.Pid
		// Keep a member unreaped until escalation so the group ID cannot be
		// reused if Git exits on TERM while a transport helper ignores it.
		member := exec.Command("/bin/sh", "-c", ":")
		member.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: pgid}
		if err := member.Start(); err != nil {
			return cmd.Process.Signal(syscall.SIGTERM)
		}
		defer func() { _ = member.Wait() }()
		if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
			return err
		}
		if err := terminate(); err != nil {
			return err
		}
		time.Sleep(250 * time.Millisecond)
		err := syscall.Kill(-pgid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
