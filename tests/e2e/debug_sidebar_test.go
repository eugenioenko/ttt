package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/config/debugadapter"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestDebugSidebarGutterRoutesToClickedSplit(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()
	h.app.Settings.Debug.Adapters["fixture"] = debugadapter.Config{Languages: []string{"c"}}
	left := h.app.EditorGroup
	for _, name := range []string{"left.c", "right.c"} {
		path := filepath.Join(h.dir, name)
		if err := os.WriteFile(path, []byte("int main(void) {}\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if name == "right.c" {
			h.app.SplitEditor()
		}
		if err := h.app.EditorGroup.OpenFile(path); err != nil {
			t.Fatal(err)
		}
	}
	right := h.app.EditorGroup
	h.redraw()
	r := left.Editor.GetRect()
	h.click(r.X, r.Y)
	if h.app.EditorGroup != left {
		t.Fatal("gutter click did not activate the left split")
	}
	if b, ok := left.Editor.BookmarkOverlay(0); !ok || b.Style != term.StyleDebugBreakpoint {
		t.Fatal("missing left breakpoint")
	}
	if _, ok := right.Editor.BookmarkOverlay(0); ok {
		t.Fatal("breakpoint appeared in the right split")
	}
	h.exec("sidebar.debug")
	h.assertContains("left.c:1")
	h.exec("debug.clearBreakpoints")
	if _, ok := left.Editor.BookmarkOverlay(0); ok {
		t.Fatal("cleared breakpoint still visible")
	}
}

func TestDebugBreakpointSaveAndDiscardUseDiskPosition(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		save, syntax, refresh bool
	}{
		{"discard", false, true, false},
		{"save", true, true, false},
		{"highlighting disabled", false, false, false},
		{"language changed", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness(t, 100, 28)
			defer h.stop()
			h.app.Init(term.NewTcellScreenFrom(h.screen), h.renderer, lsp.NewManager(&config.LSPSettings{}), nil)
			defer func() { _ = h.app.Watcher.Close() }()
			defer h.app.Repository.Close()
			h.app.Settings.Debug.Adapters["fixture"] = debugadapter.Config{Languages: []string{"python"}}
			h.app.EditorGroup.SyntaxHighlight = tc.syntax
			path := filepath.Join(h.dir, "script")
			if err := os.WriteFile(path, []byte("#!/usr/bin/env python3\ntwo\nthree\nfour\nfive\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := h.app.EditorGroup.OpenFile(path); err != nil {
				t.Fatal(err)
			}
			h.app.FocusEditor()
			h.app.EditorGroup.GoToLine(4)
			h.exec("debug.toggleBreakpoint")
			h.app.EditorGroup.GoToLine(1)
			h.pressKey(tcell.KeyEnter, 0)
			h.pressKey(tcell.KeyEnter, 0)
			if _, ok := h.app.EditorGroup.Editor.BookmarkOverlay(5); !ok {
				t.Fatal("breakpoint did not shift to line 6")
			}
			if tc.refresh {
				h.app.EditorGroup.RefreshHighlighters()
				if h.app.EditorGroup.ActiveLanguage() == "Python" {
					t.Fatal("expected the displaced shebang to change language detection")
				}
				if _, ok := h.app.EditorGroup.Editor.BookmarkOverlay(5); !ok {
					t.Fatal("language change reset the unsaved breakpoint position")
				}
			}
			want := 4
			if tc.save {
				h.exec("file.save")
				want = 6
			}
			h.exec("tab.close")
			if !tc.save {
				h.assertContains("Save changes")
				h.pressKey(tcell.KeyEnter, 0)
			}
			if err := h.app.EditorGroup.OpenFile(path); err != nil {
				t.Fatal(err)
			}
			if _, ok := h.app.EditorGroup.Editor.BookmarkOverlay(want - 1); !ok {
				t.Fatalf("missing breakpoint at line %d after %s", want, tc.name)
			}
			state, err := config.ReadState()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, files := range state.Breakpoints {
				for _, p := range files[path] {
					found = true
					if p.Line != want || p.NeedsConfirmation {
						t.Fatalf("saved breakpoint=%+v, want line %d", p, want)
					}
				}
			}
			if !found {
				t.Fatal("breakpoint was not persisted")
			}
		})
	}
}
