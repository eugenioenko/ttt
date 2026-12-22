package symbolindex

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeSource(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func scanStore(t *testing.T, root string, store *Store) {
	t.Helper()
	if _, err := Scan(context.Background(), []string{root}, store, nil); err != nil {
		t.Fatal(err)
	}
}

func hasRecord(store *Store, name string) bool {
	for _, r := range store.Records() {
		if r.Name == name {
			return true
		}
	}
	return false
}

func TestScanPreservesCachedEntriesUnderUnreadableSubtree(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 0000 does not block reads on this platform or user")
	}
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeSource(t, filepath.Join(sub, "Kept.cs"), "class Kept {}")
	store := NewStore()
	scanStore(t, root, store)
	if !hasRecord(store, "Kept") {
		t.Fatal("initial scan did not index Kept")
	}

	if err := os.Chmod(sub, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o755) })
	scanStore(t, root, store)
	if !hasRecord(store, "Kept") {
		t.Fatal("unreadable subtree was treated as a deletion and pruned Kept")
	}
}

func TestScanDropsDeletedFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Gone.cs")
	writeSource(t, path, "class Gone {}")
	store := NewStore()
	scanStore(t, root, store)
	if !hasRecord(store, "Gone") {
		t.Fatal("initial scan did not index Gone")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	scanStore(t, root, store)
	if hasRecord(store, "Gone") {
		t.Fatal("deleted file still indexed after rescan")
	}
}

func TestScanPrunesCachedEntriesWhenRootDeleted(t *testing.T) {
	root := t.TempDir()
	writeSource(t, filepath.Join(root, "sub", "Gone.cs"), "class Gone {}")
	store := NewStore()
	scanStore(t, root, store)
	if !hasRecord(store, "Gone") {
		t.Fatal("initial scan did not index Gone")
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	scanStore(t, root, store)
	if hasRecord(store, "Gone") {
		t.Fatal("entries under a deleted root were preserved instead of pruned")
	}
}
