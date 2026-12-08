package watcher

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	defaultTreeBudget       = 20000
	defaultKqueueTreeBudget = 2000
)

// IgnoredFunc reports which of rels, slash-separated paths relative to root,
// are ignored. Ignored directories are neither watched nor descended into.
type IgnoredFunc func(root string, rels []string) map[string]bool

// TreeWatcher watches every directory beneath a set of roots, skipping VCS
// metadata, nested repositories and ignored directories, and reports when
// anything beneath a root changes. It keeps the directory set current as
// directories are created and removed.
//
// Watches cost one inotify watch or Windows handle per directory, but kqueue
// needs a file descriptor for every entry, so the budget counts entries there.
// A root whose walk exceeds the remaining budget, or whose watch cannot be
// added, is marked failed and stays unwatched until Sync drops and re-adds it.
type TreeWatcher struct {
	fsw      *fsnotify.Watcher
	onChange func(root string)
	onHealth func(healthy bool)
	ignored  IgnoredFunc
	budget   int
	debounce time.Duration
	maxWait  time.Duration

	mu      sync.Mutex
	roots   map[string]*treeRoot
	dirs    map[string]string
	costs   map[string]int
	used    int
	gen     uint64
	healthy bool
	closed  bool
}

type treeRoot struct {
	orig   string
	gen    uint64
	ready  bool
	failed bool
	dirs   map[string]bool
	timer  *time.Timer
	first  time.Time
}

// NewTree starts a TreeWatcher. Callbacks run on internal goroutines. onHealth
// reports whether every root is fully watched; it starts false and is called
// on each transition.
func NewTree(onChange func(root string), onHealth func(healthy bool), ignored IgnoredFunc) (*TreeWatcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	budget := defaultTreeBudget
	if kqueueBackend {
		budget = defaultKqueueTreeBudget
	}
	t := &TreeWatcher{
		fsw:      fsw,
		onChange: onChange,
		onHealth: onHealth,
		ignored:  ignored,
		budget:   budget,
		debounce: defaultDebounce,
		maxWait:  defaultMaxWait,
		roots:    make(map[string]*treeRoot),
		dirs:     make(map[string]string),
		costs:    make(map[string]int),
	}
	go t.run()
	return t, nil
}

// Sync reconciles the watched roots with roots. It is cheap when the set is
// unchanged; walks for new roots run in the background.
func (t *TreeWatcher) Sync(roots []string) {
	want := make(map[string]string, len(roots))
	for _, r := range roots {
		abs, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		want[filepath.Clean(abs)] = r
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	for key := range t.roots {
		if _, ok := want[key]; !ok {
			t.dropRootLocked(key)
		}
	}
	var added []string
	for key, orig := range want {
		if _, ok := t.roots[key]; !ok {
			t.gen++
			t.roots[key] = &treeRoot{orig: orig, gen: t.gen, dirs: make(map[string]bool)}
			added = append(added, key)
		}
	}
	t.reportHealthLocked()
	t.mu.Unlock()
	for _, key := range added {
		go t.walk(key, key, false)
	}
}

// Close stops watching. The TreeWatcher must not be used afterwards.
func (t *TreeWatcher) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	for _, root := range t.roots {
		if root.timer != nil {
			root.timer.Stop()
		}
	}
	t.mu.Unlock()
	return t.fsw.Close()
}

func (t *TreeWatcher) walk(rootKey, start string, checkStart bool) {
	t.mu.Lock()
	root := t.roots[rootKey]
	if root == nil || t.closed {
		t.mu.Unlock()
		return
	}
	gen := root.gen
	remaining := t.budget - t.used
	t.mu.Unlock()

	dirs, costs, ok := t.collect(rootKey, start, checkStart, remaining)

	t.mu.Lock()
	root = t.roots[rootKey]
	if root == nil || root.gen != gen || root.failed || t.closed {
		t.mu.Unlock()
		return
	}
	if ok {
		for i, dir := range dirs {
			if _, watched := t.dirs[dir]; watched {
				continue
			}
			if t.used+costs[i] > t.budget || t.fsw.Add(dir) != nil {
				ok = false
				break
			}
			t.dirs[dir] = rootKey
			t.costs[dir] = costs[i]
			t.used += costs[i]
			root.dirs[dir] = true
		}
	}
	if !ok {
		t.unwatchRootLocked(root)
		root.failed = true
	}
	root.ready = true
	t.reportHealthLocked()
	t.mu.Unlock()
	if ok && checkStart {
		t.changed(rootKey)
	}
}

// collect walks start breadth first and returns the directories to watch with
// their costs, or false when they exceed budget.
func (t *TreeWatcher) collect(root, start string, checkStart bool, budget int) ([]string, []int, bool) {
	level := []string{start}
	if checkStart {
		level = t.filterIgnored(root, level)
	}
	var dirs []string
	var costs []int
	total := 0
	for len(level) > 0 {
		var next []string
		for _, dir := range level {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			cost := 1
			if kqueueBackend {
				cost += len(entries)
			}
			total += cost
			if total > budget {
				return nil, nil, false
			}
			dirs = append(dirs, dir)
			costs = append(costs, cost)
			for _, entry := range entries {
				if !entry.IsDir() || skipTreeDir(entry.Name()) {
					continue
				}
				child := filepath.Join(dir, entry.Name())
				if isNestedRepository(child) {
					continue
				}
				next = append(next, child)
			}
		}
		level = t.filterIgnored(root, next)
	}
	return dirs, costs, true
}

func (t *TreeWatcher) filterIgnored(root string, dirs []string) []string {
	if t.ignored == nil || len(dirs) == 0 {
		return dirs
	}
	rels := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			rel = dir
		}
		rels = append(rels, filepath.ToSlash(rel))
	}
	ignored := t.ignored(root, rels)
	if len(ignored) == 0 {
		return dirs
	}
	kept := dirs[:0]
	for i, dir := range dirs {
		if !ignored[rels[i]] {
			kept = append(kept, dir)
		}
	}
	return kept
}

func skipTreeDir(name string) bool {
	return name == ".git" || name == ".jj"
}

func isNestedRepository(dir string) bool {
	for _, name := range []string{".git", ".jj"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func (t *TreeWatcher) run() {
	for {
		select {
		case ev, ok := <-t.fsw.Events:
			if !ok {
				return
			}
			if ev.Op == fsnotify.Chmod {
				continue
			}
			t.handle(filepath.Clean(ev.Name), ev.Op)
		case _, ok := <-t.fsw.Errors:
			if !ok {
				return
			}
			t.mu.Lock()
			keys := make([]string, 0, len(t.roots))
			for key := range t.roots {
				keys = append(keys, key)
			}
			t.mu.Unlock()
			for _, key := range keys {
				t.changed(key)
			}
		}
	}
}

func (t *TreeWatcher) handle(name string, op fsnotify.Op) {
	t.mu.Lock()
	rootKey, ok := t.dirs[filepath.Dir(name)]
	if !ok {
		rootKey, ok = t.dirs[name]
	}
	if !ok || t.closed || skipTreeDir(filepath.Base(name)) {
		t.mu.Unlock()
		return
	}
	if _, isDir := t.dirs[name]; isDir && op&(fsnotify.Remove|fsnotify.Rename) != 0 {
		t.unwatchBelowLocked(name)
	}
	t.mu.Unlock()
	if op&fsnotify.Create != 0 {
		if info, err := os.Lstat(name); err == nil && info.IsDir() && !isNestedRepository(name) {
			go t.walk(rootKey, name, true)
		}
	}
	t.changed(rootKey)
}

func (t *TreeWatcher) changed(rootKey string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	root := t.roots[rootKey]
	if root == nil || t.closed {
		return
	}
	now := time.Now()
	if root.timer == nil {
		root.first = now
	} else {
		root.timer.Stop()
	}
	delay := min(t.debounce, max(0, t.maxWait-now.Sub(root.first)))
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		t.mu.Lock()
		if t.closed || t.roots[rootKey] != root || root.timer != timer {
			t.mu.Unlock()
			return
		}
		root.timer = nil
		orig := root.orig
		t.mu.Unlock()
		if t.onChange != nil {
			t.onChange(orig)
		}
	})
	root.timer = timer
}

func (t *TreeWatcher) unwatchBelowLocked(path string) {
	prefix := path + string(filepath.Separator)
	for dir, rootKey := range t.dirs {
		if dir == path || len(dir) > len(prefix) && dir[:len(prefix)] == prefix {
			t.unwatchDirLocked(dir, t.roots[rootKey])
		}
	}
}

func (t *TreeWatcher) unwatchDirLocked(dir string, root *treeRoot) {
	_ = t.fsw.Remove(dir)
	t.used -= t.costs[dir]
	delete(t.costs, dir)
	delete(t.dirs, dir)
	if root != nil {
		delete(root.dirs, dir)
	}
}

func (t *TreeWatcher) unwatchRootLocked(root *treeRoot) {
	for dir := range root.dirs {
		t.unwatchDirLocked(dir, root)
	}
}

func (t *TreeWatcher) dropRootLocked(key string) {
	root := t.roots[key]
	if root == nil {
		return
	}
	if root.timer != nil {
		root.timer.Stop()
	}
	t.unwatchRootLocked(root)
	delete(t.roots, key)
}

// reportHealthLocked recomputes health and reports a transition. It runs
// under the lock so transitions reach onHealth in order.
func (t *TreeWatcher) reportHealthLocked() {
	healthy := len(t.roots) > 0
	for _, root := range t.roots {
		if !root.ready || root.failed {
			healthy = false
			break
		}
	}
	if healthy == t.healthy {
		return
	}
	t.healthy = healthy
	if t.onHealth != nil {
		t.onHealth(healthy)
	}
}
