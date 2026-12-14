package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadOnlyFileEventKeysPreservePaths(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, true, "compact")
	t.Cleanup(g.CloseAllTabs)
	for range 2 {
		path := filepath.Join(t.TempDir(), "same.go")
		if err := os.WriteFile(path, []byte("package main\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := g.OpenFileReadOnly(path, ""); err != nil {
			t.Fatal(err)
		}
		if got := g.ActiveTabEventKey().Value; got != path {
			t.Fatalf("event key=%q want full path %q", got, path)
		}
	}
}

func TestReadOnlyBufferEventIdentityAndTitleFallback(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, true, "compact")
	t.Cleanup(g.CloseAllTabs)
	path := filepath.Join(t.TempDir(), "same.go")
	if err := os.WriteFile(path, []byte("disk"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := g.OpenFileReadOnly(path, "Caption"); err != nil {
		t.Fatal(err)
	}
	disk := g.ActiveTabEventKey()
	count := g.TabCount()
	g.OpenBufferReadOnly("Caption", path, []string{"snapshot"})
	snapshot := g.ActiveTabEventKey()
	if g.TabCount() != count+1 || snapshot.Value != "Caption" || snapshot == disk {
		t.Fatalf("snapshot aliased disk tab: %+v %+v", snapshot, disk)
	}
	if err := g.OpenFileReadOnly(path, ""); err != nil {
		t.Fatal(err)
	}
	if g.ActiveTabEventKey() != disk || g.ActiveBuffer().Lines[0] != "disk" {
		t.Fatal("snapshot replaced disk-backed tab")
	}
	g.OpenBufferReadOnly("", "fallback.go", []string{"fallback"})
	fallback := g.ActiveTabEventKey()
	if fallback.Value != "fallback.go" {
		t.Fatalf("empty title fallback=%q", fallback.Value)
	}
	g.OpenBufferReadOnly("fallback.go", "other.go", []string{"other"})
	if key := g.ActiveTabEventKey(); key.Value != fallback.Value || key == fallback {
		t.Fatal("distinct snapshots share event identity")
	}
}
