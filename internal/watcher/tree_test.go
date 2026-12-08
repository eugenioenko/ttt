package watcher

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type treeProbe struct {
	changes chan string
	health  chan bool
	mu      sync.Mutex
	checked []string
}

func newTreeProbe() *treeProbe {
	return &treeProbe{changes: make(chan string, 64), health: make(chan bool, 16)}
}

func (p *treeProbe) start(t *testing.T, ignored map[string]bool) *TreeWatcher {
	t.Helper()
	tw, err := NewTree(
		func(root string) { p.changes <- root },
		func(healthy bool) { p.health <- healthy },
		func(root string, rels []string) map[string]bool {
			p.mu.Lock()
			p.checked = append(p.checked, rels...)
			p.mu.Unlock()
			out := make(map[string]bool)
			for _, rel := range rels {
				if ignored[rel] {
					out[rel] = true
				}
			}
			return out
		},
	)
	if err != nil {
		t.Skipf("fsnotify unavailable: %v", err)
	}
	tw.debounce = 20 * time.Millisecond
	t.Cleanup(func() { _ = tw.Close() })
	return tw
}

func (p *treeProbe) waitHealth(t *testing.T, want bool) {
	t.Helper()
	select {
	case got := <-p.health:
		if got != want {
			t.Fatalf("health = %v, want %v", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("no health report, want %v", want)
	}
}

func (p *treeProbe) waitChange(t *testing.T, root string) {
	t.Helper()
	select {
	case got := <-p.changes:
		if got != root {
			t.Fatalf("changed root = %q, want %q", got, root)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no change reported")
	}
}

func (p *treeProbe) expectQuiet(t *testing.T) {
	t.Helper()
	select {
	case got := <-p.changes:
		t.Fatalf("unexpected change for %q", got)
	case <-time.After(200 * time.Millisecond):
	}
}

func (p *treeProbe) drain() {
	for {
		select {
		case <-p.changes:
		case <-time.After(100 * time.Millisecond):
			return
		}
	}
}

func mkdirs(t *testing.T, root string, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTreeWatcherReportsWritesInNestedDirectories(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "src/deep/er")
	p := newTreeProbe()
	tw := p.start(t, nil)
	tw.Sync([]string{root})
	p.waitHealth(t, true)

	write(t, filepath.Join(root, "src", "deep", "er", "file.go"))
	p.waitChange(t, root)
}

func TestTreeWatcherSkipsIgnoredMetadataAndNestedRepositories(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "node_modules/pkg", ".git/objects", "vendor/repo/.git", "src")
	p := newTreeProbe()
	tw := p.start(t, map[string]bool{"node_modules": true})
	tw.Sync([]string{root})
	p.waitHealth(t, true)

	write(t, filepath.Join(root, "node_modules", "pkg", "index.js"))
	write(t, filepath.Join(root, ".git", "objects", "obj"))
	write(t, filepath.Join(root, "vendor", "repo", "file.go"))
	p.expectQuiet(t)

	p.mu.Lock()
	defer p.mu.Unlock()
	for _, rel := range p.checked {
		if rel == "node_modules/pkg" || rel == ".git" || rel == "vendor/repo" {
			t.Errorf("walk descended into %q", rel)
		}
	}
}

func TestTreeWatcherWatchesNewDirectories(t *testing.T) {
	root := t.TempDir()
	p := newTreeProbe()
	tw := p.start(t, map[string]bool{"build": true})
	tw.Sync([]string{root})
	p.waitHealth(t, true)

	mkdirs(t, root, "pkg/sub")
	p.waitChange(t, root)
	deadline := time.Now().Add(3 * time.Second)
	for {
		tw.mu.Lock()
		_, watched := tw.dirs[filepath.Join(root, "pkg", "sub")]
		tw.mu.Unlock()
		if watched {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("new subdirectory was not watched")
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.drain()
	write(t, filepath.Join(root, "pkg", "sub", "file.go"))
	p.waitChange(t, root)

	mkdirs(t, root, "build/out")
	p.drain()
	tw.mu.Lock()
	_, watched := tw.dirs[filepath.Join(root, "build")]
	tw.mu.Unlock()
	if watched {
		t.Fatal("new ignored directory was watched")
	}
}

func TestTreeWatcherFailsRootOverBudget(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "a", "b", "c")
	p := newTreeProbe()
	tw := p.start(t, nil)
	tw.budget = 2
	tw.Sync([]string{root})
	select {
	case got := <-p.health:
		t.Fatalf("health = %v, want no healthy report", got)
	case <-time.After(300 * time.Millisecond):
	}
	tw.mu.Lock()
	defer tw.mu.Unlock()
	if !tw.roots[root].failed || len(tw.dirs) != 0 || tw.used != 0 {
		t.Fatalf("over-budget root: failed=%v dirs=%d used=%d", tw.roots[root].failed, len(tw.dirs), tw.used)
	}
}

func TestTreeWatcherDropsRemovedRoots(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "src")
	p := newTreeProbe()
	tw := p.start(t, nil)
	tw.Sync([]string{root})
	p.waitHealth(t, true)

	tw.Sync(nil)
	p.waitHealth(t, false)
	tw.mu.Lock()
	dirs, used := len(tw.dirs), tw.used
	tw.mu.Unlock()
	if dirs != 0 || used != 0 {
		t.Fatalf("after drop: dirs=%d used=%d", dirs, used)
	}
	write(t, filepath.Join(root, "src", "file.go"))
	p.expectQuiet(t)
}
