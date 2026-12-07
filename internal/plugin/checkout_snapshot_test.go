package plugin

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCheckoutSnapshotPreservesContentsAndChecksOwnedLock(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(src, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(src, "tool")
	if err := os.WriteFile(file, []byte("one"), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(src, "alias")
	linked := os.Symlink("tool", link) == nil
	if !linked && runtime.GOOS != "windows" {
		t.Fatal("could not create test symlink")
	}
	before, err := snapshotPluginCheckout(t.Context(), src, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := snapshotPluginCheckout(t.Context(), dst, "", nil)
	if err != nil || before != after {
		t.Fatalf("snapshot did not preserve contents and modes: %v", err)
	}
	if linked {
		value, err := os.Readlink(filepath.Join(dst, "alias"))
		if err != nil || value != "tool" {
			t.Fatalf("copied link = %q, %v", value, err)
		}
	}
	lock := filepath.Join(src, ".git", "index.lock")
	if err := os.WriteFile(lock, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	other, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snapshotPluginCheckout(t.Context(), src, "", other); err == nil {
		t.Fatal("accepted a foreign index lock")
	}
	ours, err := os.Stat(lock)
	if err != nil {
		t.Fatal(err)
	}
	locked, err := snapshotPluginCheckout(t.Context(), src, "", ours)
	if err != nil || locked != before {
		t.Fatalf("could not verify tree with owned lock: %v", err)
	}
	if err := os.WriteFile(file, []byte("two"), 0755); err != nil {
		t.Fatal(err)
	}
	changed, err := snapshotPluginCheckout(t.Context(), src, "", ours)
	if err != nil || changed == before {
		t.Fatalf("concurrent worktree edit went undetected: %v", err)
	}
}

func TestCheckoutSnapshotRejectsSharedGitStorage(t *testing.T) {
	for _, name := range []string{".git", ".git/objects/info/alternates", ".git/worktrees/linked/gitdir", "submodule/.git"} {
		t.Run(name, func(t *testing.T) {
			src := t.TempDir()
			if name != ".git" {
				if err := os.Mkdir(filepath.Join(src, ".git"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			file := filepath.Join(src, name)
			if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("elsewhere"), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := snapshotPluginCheckout(t.Context(), src, t.TempDir(), nil); err == nil {
				t.Fatalf("staged shared metadata at %s", name)
			}
		})
	}
}
