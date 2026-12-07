//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris && !windows

package plugin

import "os/exec"

func configureRemoteGitCancel(_ *exec.Cmd) {}
