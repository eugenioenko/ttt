//go:build !(darwin || freebsd || openbsd || netbsd || dragonfly)

package watcher

const kqueueBackend = false
