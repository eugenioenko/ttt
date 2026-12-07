//go:build !windows

package plugin

import "os/exec"

func configureRemoteGitCancel(_ *exec.Cmd) {}
