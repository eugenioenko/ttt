package watcher

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

// waitForChange blocks until a path is reported or the timeout elapses.
func waitForChange(t *testing.T, ch <-chan string, timeout time.Duration) (string, bool) {
	t.Helper()
	select {
	case p := <-ch:
		return p, true
	case <-time.After(timeout):
		return "", false
	}
}

func newTestWatcher(t *testing.T) (*Watcher, <-chan string) {
	t.Helper()
	ch := make(chan string, 8)
	w, err := New(func(path string) { ch <- path }, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w, ch
}

func newTestDirWatcher(t *testing.T) (*Watcher, <-chan string) {
	t.Helper()
	ch := make(chan string, 8)
	w, err := New(nil, func(dir string) { ch <- dir }, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w, ch
}

// setDebounce overrides the coalescing window so burst tests do not depend on
// how fast the OS delivers a burst's individual events.
func (w *Watcher) setDebounce(d time.Duration) {
	w.mu.Lock()
	w.debounce = d
	w.mu.Unlock()
}

func (w *Watcher) setMaxWait(d time.Duration) {
	w.mu.Lock()
	w.maxWait = d
	w.mu.Unlock()
}

// writeContinuously calls write every interval until stop is closed.
func writeContinuously(t *testing.T, interval time.Duration, stop <-chan struct{}, write func(i int) error) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for i := 0; ; i++ {
			if err := write(i); err != nil {
				t.Error(err)
				return
			}
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
		}
	}()
	return done
}

func TestWatcherDetectsChange(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "watched.txt")
	if err := os.WriteFile(file, []byte("one\n"), 0644); err != nil {
		t.Fatal(err)
	}

	w, ch := newTestWatcher(t)
	w.Sync([]string{file})

	if err := os.WriteFile(file, []byte("two\n"), 0644); err != nil {
		t.Fatal(err)
	}

	got, ok := waitForChange(t, ch, 3*time.Second)
	if !ok {
		t.Fatal("expected a change notification, got none")
	}
	if got != file {
		t.Errorf("expected path %q, got %q", file, got)
	}
}

func TestWatcherReportsWritesToClosedFilesInWatchedDirs(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "closed.go")
	if err := os.WriteFile(file, []byte("before"), 0644); err != nil {
		t.Fatal(err)
	}
	written := make(chan struct{}, 1)
	w, err := New(nil, nil, func(ev fsnotify.Event) {
		if ev.Name == file && ev.Has(fsnotify.Write) {
			select {
			case written <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	w.SyncDirs([]string{dir})
	if err := os.WriteFile(file, []byte("after"), 0644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-written:
	case <-time.After(3 * time.Second):
		t.Fatal("no write reported for closed file")
	}
}

func TestWatcherIgnoresUntrackedFiles(t *testing.T) {
	dir := t.TempDir()
	tracked := filepath.Join(dir, "tracked.txt")
	other := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(tracked, []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("y\n"), 0644); err != nil {
		t.Fatal(err)
	}

	w, ch := newTestWatcher(t)
	w.Sync([]string{tracked})

	// Modifying a sibling that is not tracked must not notify.
	if err := os.WriteFile(other, []byte("changed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got, ok := waitForChange(t, ch, 500*time.Millisecond); ok {
		t.Errorf("expected no notification for untracked file, got %q", got)
	}
}

func TestWatcherStopsAfterUntrack(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "watched.txt")
	if err := os.WriteFile(file, []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}

	w, ch := newTestWatcher(t)
	w.Sync([]string{file})
	w.Sync(nil) // untrack everything

	if err := os.WriteFile(file, []byte("changed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got, ok := waitForChange(t, ch, 500*time.Millisecond); ok {
		t.Errorf("expected no notification after untracking, got %q", got)
	}
}

func TestWatcherDetectsDirEntryCreated(t *testing.T) {
	dir := t.TempDir()

	w, ch := newTestDirWatcher(t)
	w.SyncDirs([]string{dir})

	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}

	got, ok := waitForChange(t, ch, 3*time.Second)
	if !ok {
		t.Fatal("expected a directory change notification, got none")
	}
	if got != dir {
		t.Errorf("expected dir %q, got %q", dir, got)
	}
}

func TestWatcherDetectsDirEntryRemoved(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "gone.txt")
	if err := os.WriteFile(file, []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}

	w, ch := newTestDirWatcher(t)
	w.SyncDirs([]string{dir})

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	if _, ok := waitForChange(t, ch, 3*time.Second); !ok {
		t.Fatal("expected a directory change notification, got none")
	}
}

func TestWatcherIgnoresUnwatchedDirs(t *testing.T) {
	watched := t.TempDir()
	other := t.TempDir()

	w, ch := newTestDirWatcher(t)
	w.SyncDirs([]string{watched})

	if err := os.WriteFile(filepath.Join(other, "x.txt"), []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got, ok := waitForChange(t, ch, 500*time.Millisecond); ok {
		t.Errorf("expected no notification for unwatched dir, got %q", got)
	}
}

func TestWatcherStopsAfterDirUntrack(t *testing.T) {
	dir := t.TempDir()

	w, ch := newTestDirWatcher(t)
	w.SyncDirs([]string{dir})
	w.SyncDirs(nil)

	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got, ok := waitForChange(t, ch, 500*time.Millisecond); ok {
		t.Errorf("expected no notification after untracking dir, got %q", got)
	}
}

func TestWatcherDebouncesBurst(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "watched.txt")
	if err := os.WriteFile(file, []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}

	w, ch := newTestWatcher(t)
	// Far wider than any plausible event-delivery gap, so the whole burst
	// lands in one debounce window even under -race.
	w.setDebounce(2 * time.Second)
	w.Sync([]string{file})

	// Several rapid writes should coalesce into a single notification.
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(file, []byte("burst\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	if _, ok := waitForChange(t, ch, 5*time.Second); !ok {
		t.Fatal("expected at least one notification")
	}
	// The burst produced exactly one notification: nothing more arrives within
	// another full debounce window.
	if got, ok := waitForChange(t, ch, 2*time.Second); ok {
		t.Errorf("expected burst to be debounced, got extra notification %q", got)
	}
}

func TestWatcherNotifiesWhileAFileKeepsChanging(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.log")
	if err := os.WriteFile(file, nil, 0644); err != nil {
		t.Fatal(err)
	}
	w, ch := newTestWatcher(t)
	// Writes arrive every 50 ms, well inside the debounce window, so only
	// maxWait can produce a notification while they continue.
	w.setDebounce(time.Second)
	w.setMaxWait(300 * time.Millisecond)
	w.Sync([]string{file})

	stop := make(chan struct{})
	done := writeContinuously(t, 50*time.Millisecond, stop, func(i int) error {
		f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_, err = f.WriteString("line\n")
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		return err
	})
	defer func() { close(stop); <-done }()

	if _, ok := waitForChange(t, ch, 3*time.Second); !ok {
		t.Fatal("no notification while the file was written continuously")
	}
}

func TestWatcherNotifiesWhileADirectoryKeepsChanging(t *testing.T) {
	dir := t.TempDir()
	w, ch := newTestDirWatcher(t)
	w.setDebounce(time.Second)
	w.setMaxWait(300 * time.Millisecond)
	w.SyncDirs([]string{dir})

	stop := make(chan struct{})
	done := writeContinuously(t, 50*time.Millisecond, stop, func(i int) error {
		return os.WriteFile(filepath.Join(dir, fmt.Sprintf("entry-%d", i)), nil, 0644)
	})
	defer func() { close(stop); <-done }()

	if _, ok := waitForChange(t, ch, 3*time.Second); !ok {
		t.Fatal("no notification while entries were created continuously")
	}
}

func TestUnwatchMissingLifecycle(t *testing.T) {
	w, _ := newTestWatcher(t)
	path := filepath.Join(t.TempDir(), "deleted.txt")
	write := func() {
		t.Helper()
		if err := os.WriteFile(path, []byte("original"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	tracked := func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		_, ok := w.files[path]
		return ok
	}
	write()
	w.Sync([]string{path})
	if !tracked() {
		t.Fatal("file was not tracked")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	w.UnwatchMissing(path)
	w.Sync([]string{path})
	w.mu.Lock()
	_, timer := w.timers[path]
	refs := w.dirRefs[filepath.Dir(path)]
	w.mu.Unlock()
	if tracked() || timer || refs != 0 {
		t.Fatal("deleted file retained a watch or pending notification")
	}
	write()
	w.Sync([]string{path})
	if !tracked() {
		t.Fatal("recreated file was not tracked")
	}
	w.UnwatchMissing(path)
	w.Sync(nil)
	w.mu.Lock()
	missing := len(w.missing)
	w.mu.Unlock()
	if missing != 0 {
		t.Fatal("closed file retained missing-file state")
	}
}

func TestMissingMetadataRemainsWatchable(t *testing.T) {
	w, _ := newTestWatcher(t)
	path := filepath.Join(t.TempDir(), "index")
	w.Sync([]string{path})
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.files[path]; !ok {
		t.Fatal("never-created metadata must remain watchable")
	}
}
