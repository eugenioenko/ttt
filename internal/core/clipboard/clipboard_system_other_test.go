//go:build !linux

package clipboard

func processHasExited(int) bool { return false }
