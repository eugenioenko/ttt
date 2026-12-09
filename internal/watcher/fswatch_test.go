//go:build !windows

package watcher

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fakeFSWatch(t *testing.T, body string) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "it's a dir")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "fswatch")
	quoted := "'" + strings.ReplaceAll(argsFile, "'", `'\''`) + "'"
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + quoted + "\n" + body + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, argsFile
}

func TestFSWatchReportsEachBatchAndExit(t *testing.T) {
	bin, argsFile := fakeFSWatch(t, "echo 3; echo 1; exit 2")
	var changes atomic.Int32
	exited := make(chan error, 1)
	f, err := StartFSWatch(bin, []string{"/repo one", "/repo2"}, func() { changes.Add(1) }, func(err error) { exited <- err })
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	select {
	case err := <-exited:
		if err == nil {
			t.Fatal("exit status 2 reported as nil")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("exit was not reported")
	}
	if got := changes.Load(); got != 2 {
		t.Fatalf("changes = %d, want 2", got)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(args), strings.Join(FSWatchArgs([]string{"/repo one", "/repo2"}), "\n")+"\n"; got != want {
		t.Fatalf("args = %q, want %q", got, want)
	}
}

func TestFSWatchCloseStopsWithoutReportingExit(t *testing.T) {
	bin, _ := fakeFSWatch(t, "echo 1; exec sleep 30")
	changed := make(chan struct{}, 1)
	exited := make(chan error, 1)
	f, err := StartFSWatch(bin, []string{"/repo"}, func() { changed <- struct{}{} }, func(err error) { exited <- err })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("change was not reported")
	}
	done := make(chan struct{})
	go func() { f.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not stop fswatch")
	}
	select {
	case err := <-exited:
		t.Fatalf("exit reported after Close: %v", err)
	default:
	}
}
