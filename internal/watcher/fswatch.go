package watcher

import (
	"bufio"
	"os/exec"
	"sync"
)

// FSWatch runs the fswatch CLI over a set of roots. fswatch prints one line
// per batch of changes (-o), so the paths themselves are never parsed.
type FSWatch struct {
	cmd    *exec.Cmd
	mu     sync.Mutex
	closed bool
	done   chan struct{}
}

// FSWatchArgs keeps only mutation events and excludes VCS metadata. On Linux
// fswatch reports reads too, so git status reading the tree, or writing its
// index, would otherwise report a change and refresh in a loop. Overflow is
// left fatal: fswatch does not re-watch directories created during one, so
// the caller restarts it instead.
func FSWatchArgs(roots []string) []string {
	args := []string{"-r", "-o", "-l", "0.2",
		"--event", "Created", "--event", "Updated", "--event", "Removed",
		"--event", "Renamed", "--event", "MovedFrom", "--event", "MovedTo",
		"--event", "AttributeModified",
		"-e", `/\.git/`, "-e", `/\.jj/`, "-e", `/node_modules/`, "--"}
	return append(args, roots...)
}

// StartFSWatch starts bin over roots. onChange runs on an internal goroutine
// for each batch; onExit runs once if the process ends before Close.
func StartFSWatch(bin string, roots []string, onChange func(), onExit func(error)) (*FSWatch, error) {
	cmd := exec.Command(bin, FSWatchArgs(roots)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	f := &FSWatch{cmd: cmd, done: make(chan struct{})}
	go func() {
		defer close(f.done)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			if onChange != nil {
				onChange()
			}
		}
		err := cmd.Wait()
		f.mu.Lock()
		closed := f.closed
		f.mu.Unlock()
		if !closed && onExit != nil {
			onExit(err)
		}
	}()
	return f, nil
}

// Close stops fswatch and waits for it to exit. onExit is not called.
func (f *FSWatch) Close() {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	f.closed = true
	f.mu.Unlock()
	_ = f.cmd.Process.Kill()
	<-f.done
}
