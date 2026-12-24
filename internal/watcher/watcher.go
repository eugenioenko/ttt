// Package watcher reports when files open in the editor are modified on disk
// by another process. It wraps fsnotify, watching the parent directories of
// tracked files (the portable, rename-safe pattern) and debouncing bursts of
// events into a single notification per file. SyncDirs additionally watches a
// set of directories for the workspace explorer.
package watcher

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// defaultDebounce coalesces the rapid bursts of events that a single logical
// write produces (including the temp-file + rename pattern the editor itself
// uses to save) into one notification.
const defaultDebounce = 150 * time.Millisecond

// defaultMaxWait bounds the debounce under a continuous stream of events: a
// log written every 100 ms never goes quiet for a full debounce window.
const defaultMaxWait = time.Second

// Watcher tracks a set of files and invokes onChange when one of them changes
// on disk. onChange is called from an internal goroutine with the same path
// string that was passed to Sync. SyncDirs tracks a parallel set of directories
// whose entry creation/removal/rename fires onDirChange.
type Watcher struct {
	fsw         *fsnotify.Watcher
	onChange    func(path string)
	onDirChange func(dir string)
	onEvent     func(fsnotify.Event)
	debounce    time.Duration
	maxWait     time.Duration

	mu        sync.Mutex
	files     map[string]string // cleaned-abs path -> path as tracked
	missing   map[string]bool
	watchDirs map[string]string // cleaned-abs dir -> path as tracked
	dirRefs   map[string]int    // fsnotify-watched dir -> refcount (file parents + watchDirs)
	timers    map[string]*time.Timer
	dirTimers map[string]*time.Timer
	// firstEvent and dirFirstEvent hold when the oldest unreported event
	// arrived, for maxWait.
	firstEvent    map[string]time.Time
	dirFirstEvent map[string]time.Time
	closed        bool
}

// New creates a Watcher and starts its event loop. The callbacks run on an
// internal goroutine. onEvent receives changes to all entries in watched
// directories before debouncing, including writes to files not open.
func New(onChange func(path string), onDirChange func(dir string), onEvent func(fsnotify.Event)) (*Watcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &Watcher{
		fsw:         fsw,
		onChange:    onChange,
		onDirChange: onDirChange,
		onEvent:     onEvent,
		debounce:    defaultDebounce,
		maxWait:     defaultMaxWait,
		files:       make(map[string]string),
		missing:     make(map[string]bool),
		watchDirs:   make(map[string]string),
		dirRefs:     make(map[string]int),
		timers:      make(map[string]*time.Timer),
		dirTimers:   make(map[string]*time.Timer),

		firstEvent:    make(map[string]time.Time),
		dirFirstEvent: make(map[string]time.Time),
	}
	go w.run()
	return w, nil
}

// Sync reconciles the tracked set with paths, adding watches for newly opened
// files and dropping them for closed ones. It is a no-op for paths already
// tracked, so it is cheap to call frequently.
func (w *Watcher) Sync(paths []string) {
	want := make(map[string]string, len(paths))
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		want[filepath.Clean(abs)] = p
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	// A sibling can supply the last watch or the first new one in this Sync.
	unwatched := make(map[string]bool)
	for key := range w.missing {
		unwatched[key] = w.dirRefs[filepath.Dir(key)] == 0
	}
	for key := range w.files {
		if _, ok := want[key]; !ok {
			w.untrackLocked(key)
		}
	}
	for key, orig := range want {
		if w.missing[key] {
			if _, tracked := w.files[key]; tracked {
				continue
			}
			if _, err := os.Stat(key); os.IsNotExist(err) {
				continue
			}
			if unwatched[key] {
				delete(w.missing, key)
			}
		}
		if _, ok := w.files[key]; !ok {
			w.trackLocked(key, orig)
		}
	}
	for key := range w.missing {
		if _, ok := want[key]; !ok {
			delete(w.missing, key)
		}
	}
}

// FileState reports tracking and missing state before the current event.
func (w *Watcher) FileState(abs string) (tracked, missing bool) {
	if w == nil {
		return false, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, tracked = w.files[abs]
	return tracked, w.missing[abs] && w.dirRefs[filepath.Dir(abs)] != 0
}

// UnwatchMissing suppresses re-registration by Sync until the file exists again
// or is removed from the desired set. Other missing paths (such as SCM metadata
// that has not been created yet) remain eligible for watching.
func (w *Watcher) UnwatchMissing(path string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	key := filepath.Clean(abs)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.untrackLocked(key)
	w.missing[key] = true
}

// SyncDirs reconciles the tracked directory set with paths. onDirChange fires
// with the path as passed here when an entry in one of them is added, removed
// or renamed. Like Sync, it is cheap to call frequently.
func (w *Watcher) SyncDirs(paths []string) {
	want := make(map[string]string, len(paths))
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		want[filepath.Clean(abs)] = p
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	for key := range w.watchDirs {
		if _, ok := want[key]; !ok {
			delete(w.watchDirs, key)
			if t := w.dirTimers[key]; t != nil {
				t.Stop()
				delete(w.dirTimers, key)
			}
			delete(w.dirFirstEvent, key)
			w.releaseDirLocked(key)
		}
	}
	for key, orig := range want {
		if _, ok := w.watchDirs[key]; !ok {
			if w.retainDirLocked(key) {
				w.watchDirs[key] = orig
			}
		}
	}
}

// retainDirLocked bumps dir's fsnotify refcount, adding the watch on the first
// reference and reporting whether the directory ended up watched.
func (w *Watcher) retainDirLocked(dir string) bool {
	if w.dirRefs[dir] == 0 {
		if err := w.fsw.Add(dir); err != nil {
			return false
		}
	}
	w.dirRefs[dir]++
	return true
}

func (w *Watcher) releaseDirLocked(dir string) {
	if w.dirRefs[dir] > 0 {
		w.dirRefs[dir]--
		if w.dirRefs[dir] == 0 {
			delete(w.dirRefs, dir)
			_ = w.fsw.Remove(dir)
		}
	}
}

func (w *Watcher) trackLocked(key, orig string) {
	if !w.retainDirLocked(filepath.Dir(key)) {
		return
	}
	w.files[key] = orig
	if _, err := os.Stat(key); os.IsNotExist(err) {
		w.missing[key] = true
	}
}

func (w *Watcher) untrackLocked(key string) {
	if _, ok := w.files[key]; !ok {
		return
	}
	delete(w.files, key)
	if t := w.timers[key]; t != nil {
		t.Stop()
		delete(w.timers, key)
	}
	delete(w.firstEvent, key)
	w.releaseDirLocked(filepath.Dir(key))
}

func (w *Watcher) run() {
	for {
		select {
		case ev, ok := <-w.fsw.Events:
			if !ok {
				return
			}
			if ev.Op == fsnotify.Chmod {
				continue
			}
			key := filepath.Clean(ev.Name)
			op := ev.Op
			if op&(fsnotify.Remove|fsnotify.Rename) != 0 {
				// Windows reports atomic replacement as Remove then Create.
				if tracked, _ := w.FileState(key); tracked {
					if _, err := os.Lstat(key); err == nil {
						ev.Op = fsnotify.Write
					}
				}
			}
			if w.onEvent != nil {
				w.onEvent(ev)
			}
			w.handle(key, ev.Op)
			// A write to an existing file can't change a directory listing.
			if op&(fsnotify.Create|fsnotify.Remove|fsnotify.Rename) != 0 {
				w.handleDir(key)
			}
		case _, ok := <-w.fsw.Errors:
			if !ok {
				return
			}
		}
	}
}

func (w *Watcher) handle(key string, op fsnotify.Op) {
	w.mu.Lock()
	orig, tracked := w.files[key]
	if op&(fsnotify.Remove|fsnotify.Rename) == 0 {
		delete(w.missing, key)
	} else if tracked {
		w.missing[key] = true
	}
	if !tracked || w.closed || w.onChange == nil {
		w.mu.Unlock()
		return
	}
	w.debounceLocked(w.timers, w.firstEvent, key, func() {
		w.mu.Lock()
		_, still := w.files[key]
		closed := w.closed
		w.mu.Unlock()
		if still && !closed {
			w.onChange(orig)
		}
	})
	w.mu.Unlock()
}

// debounceLocked (re)starts key's timer to call fire once events pause for
// the debounce window, or at most maxWait after the first unreported event.
func (w *Watcher) debounceLocked(timers map[string]*time.Timer, first map[string]time.Time, key string, fire func()) {
	now := time.Now()
	start, waiting := first[key]
	if !waiting {
		start = now
		first[key] = now
	}
	if t := timers[key]; t != nil {
		t.Stop()
	}
	delay := min(w.debounce, max(0, w.maxWait-now.Sub(start)))
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		w.mu.Lock()
		// A timer that fired while a newer event replaced it must not clear
		// the newer one's state.
		if timers[key] != timer {
			w.mu.Unlock()
			return
		}
		delete(timers, key)
		delete(first, key)
		w.mu.Unlock()
		fire()
	})
	timers[key] = timer
}

// handleDir debounces changes to a watched directory into one onDirChange call.
func (w *Watcher) handleDir(key string) {
	if w.onDirChange == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	// key is either an entry of a watched dir or a watched dir itself (removed).
	dirKey := filepath.Dir(key)
	orig, ok := w.watchDirs[dirKey]
	if !ok {
		if orig, ok = w.watchDirs[key]; ok {
			dirKey = key
		} else {
			return
		}
	}
	w.debounceLocked(w.dirTimers, w.dirFirstEvent, dirKey, func() {
		w.mu.Lock()
		_, still := w.watchDirs[dirKey]
		closed := w.closed
		w.mu.Unlock()
		if still && !closed {
			w.onDirChange(orig)
		}
	})
}

// Close stops watching and releases resources. The Watcher must not be used
// afterwards.
func (w *Watcher) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	for key, t := range w.timers {
		t.Stop()
		delete(w.timers, key)
	}
	for key, t := range w.dirTimers {
		t.Stop()
		delete(w.dirTimers, key)
	}
	clear(w.firstEvent)
	clear(w.dirFirstEvent)
	w.mu.Unlock()
	return w.fsw.Close()
}
