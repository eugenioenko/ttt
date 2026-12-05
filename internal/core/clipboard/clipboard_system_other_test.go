//go:build !linux

package clipboard

func processHasExited(int) bool { return false }

func processGone(int) bool { return true }
