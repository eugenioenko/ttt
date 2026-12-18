//go:build linux || darwin || freebsd

package app

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestLSPPathsSkipNonRegularFile(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var got []string
	finished := false
	go func() {
		lines := (&App{}).lspLines(pipe)
		mu.Lock()
		got = lines
		finished = true
		mu.Unlock()
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		done := finished
		result := got
		mu.Unlock()
		if done {
			if result != nil {
				t.Fatalf("lspLines(fifo) = %q, want nil", result)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("lspLines(fifo) did not return")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLSPPathsReadRegularFileAndSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.go")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}

	want := []string{"one", "two", ""}
	a := &App{}
	for _, p := range []string{path, link} {
		if got := a.lspLines(p); !slices.Equal(got, want) {
			t.Fatalf("lspLines(%q) = %q, want %q", p, got, want)
		}
	}
}
