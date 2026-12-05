//go:build !linux

package clipboard

import "os/exec"

func configureCommand(*exec.Cmd) {}
