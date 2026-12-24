package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/view"
	"github.com/eugenioenko/ttt/v2/internal/watcher"
	"github.com/fsnotify/fsnotify"
	"github.com/gdamore/tcell/v3"
)

func TestWatchedFileDelayedEvents(t *testing.T) {
	dir := t.TempDir()
	fresh, existing := filepath.Join(dir, "new.go"), filepath.Join(dir, "old.go")
	requireNoError(t, os.WriteFile(existing, nil, 0600))
	deliver := make(chan struct{})
	w, err := watcher.New(nil, nil, func(fsnotify.Event) { <-deliver })
	requireNoError(t, err)
	defer func() { _ = w.Close() }()
	defer close(deliver)
	a := &App{Watcher: w, LspManager: lsp.NewManager(&config.LSPSettings{})}
	w.Sync([]string{fresh, existing})
	requireNoError(t, os.WriteFile(fresh, nil, 0600))
	w.Sync([]string{fresh, existing})
	for file, want := range map[string]lsp.FileChangeType{fresh: lsp.FileCreated, existing: lsp.FileChanged} {
		a.saveAndNotify(file, func() bool {
			if got := a.creationType(file); got != want {
				t.Fatalf("event for %s during save = %d, want %d", file, got, want)
			}
			return true
		})
		if got := a.creationType(file); got != want {
			t.Fatalf("delayed event for %s = %d, want %d", file, got, want)
		}
	}
	requireNoError(t, os.Remove(existing))
	w.UnwatchMissing(existing)
	if deletionType(existing) != lsp.FileDeleted {
		t.Fatal("missing file was not reported as deleted")
	}
	requireNoError(t, os.WriteFile(existing, nil, 0600))
	w.Sync([]string{existing}) // Close the last watched sibling while Create is pending.
	if a.creationType(existing) != lsp.FileCreated {
		t.Fatal("re-registering a recreated file masked its creation")
	}
	if deletionType(existing) != lsp.FileChanged {
		t.Fatal("trash completion masked a replacement")
	}
	if deletionType("\x00") == lsp.FileDeleted {
		t.Fatal("a failed stat was mistaken for a missing file")
	}
}

func TestFileChangedStatErrorWarnsAndPreservesBuffer(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{
		{"permission", os.ErrPermission},
		{"other", errors.New("stat failed")},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := buildTestApp(t, config.DefaultSettings())
			t.Cleanup(a.CloseTasks)
			t.Cleanup(a.EditorGroup.CloseAllTabs)
			sim := term.NewSimScreen()
			if err := sim.Init(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(sim.Fini)
			a.Screen = term.NewTcellScreenFrom(sim)
			path := filepath.Join(t.TempDir(), "watched.txt")
			if err := os.WriteFile(path, []byte("original\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := a.EditorGroup.OpenFile(path); err != nil {
				t.Fatal(err)
			}
			a.EditorGroup.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "Z", 0))
			buf := a.EditorGroup.ActiveBuffer()
			before := strings.Join(buf.Lines, "\n")
			if !buf.Dirty {
				t.Fatal("expected an unsaved edit before the file check")
			}
			statErr := &os.PathError{Op: "stat", Path: path, Err: test.err}

			a.handleFileChanged(path, func(got string) (os.FileInfo, error) {
				if got != path {
					t.Fatalf("stat path = %q, want %q", got, path)
				}
				return nil, statErr
			})

			if got, want := a.Status.Notification, "Failed to check watched.txt: "+statErr.Error(); got != want {
				t.Fatalf("notification = %q, want %q", got, want)
			}
			if a.Status.NotifyLevel != view.NotifyWarning {
				t.Fatalf("notification level = %v, want warning", a.Status.NotifyLevel)
			}
			if a.EditorGroup.ActiveBuffer() != buf || strings.Join(buf.Lines, "\n") != before || !buf.Dirty {
				t.Fatal("failed file check changed the buffer")
			}
			a.EditorGroup.Undo()
			if strings.Join(buf.Lines, "\n") != "original\n" || buf.Dirty {
				t.Fatal("failed file check changed undo history or the save point")
			}
		})
	}
}
