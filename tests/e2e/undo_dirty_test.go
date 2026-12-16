package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/app"
	"github.com/gdamore/tcell/v3"
)

func TestUndoToClearsDirty(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	f := filepath.Join(h.dir, "dirty.txt")
	requireNoError(t, os.WriteFile(f, []byte("hello\n"), 0644))
	h.openFile(f)
	h.redraw()

	h.pressRune('X')
	h.redraw()

	if !h.app.EditorGroup.IsDirty() {
		t.Fatal("expected dirty after typing")
	}

	h.exec("editor.undo")
	h.redraw()

	if h.app.EditorGroup.IsDirty() {
		t.Fatal("expected clean after undo to original state")
	}
}

func TestUndoToSavePoint(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	f := filepath.Join(h.dir, "savepoint.txt")
	requireNoError(t, os.WriteFile(f, []byte("hello\n"), 0644))
	h.openFile(f)
	h.redraw()

	h.pressRune('A')
	h.redraw()

	h.app.EditorGroup.Save()
	h.redraw()

	if h.app.EditorGroup.IsDirty() {
		t.Fatal("expected clean after save")
	}

	h.pressRune('B')
	h.redraw()

	if !h.app.EditorGroup.IsDirty() {
		t.Fatal("expected dirty after typing post-save")
	}

	h.exec("editor.undo")
	h.redraw()

	if h.app.EditorGroup.IsDirty() {
		t.Fatal("expected clean after undo to save point")
	}
}

func TestUndoAfterBranchingKeepsUnsavedChanges(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	f := filepath.Join(h.dir, "branch.txt")
	if err := os.WriteFile(f, []byte("hello\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := h.app.EditorGroup.OpenFile(f); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	h.pressRune('A')
	h.exec("file.save")
	h.exec("editor.undo")
	h.pressRune('B')
	h.pressKey(tcell.KeyRight, tcell.ModNone)
	h.pressRune('C')
	h.exec("editor.undo")

	if got := h.app.EditorGroup.ActiveBuffer().Lines[0]; got != "Bhello" {
		t.Fatalf("buffer = %q, want Bhello", got)
	}
	if got := readFile(t, f); got != "Ahello\n" {
		t.Fatalf("disk = %q, want Ahello\\n", got)
	}
	if !h.app.EditorGroup.IsDirty() {
		t.Error("unsaved branch lost its dirty flag")
	}
	h.exec("editor.quit")
	h.assertContains("Unsaved changes")
	if !*h.app.Running {
		t.Fatal("quit discarded unsaved changes")
	}
}

func TestPluginUndoGroupSavePoint(t *testing.T) {
	for _, saveAtEnd := range []bool{false, true} {
		t.Run(map[bool]string{false: "save inside group", true: "save at group end"}[saveAtEnd], func(t *testing.T) {
			h := newTestHarness(t, 80, 24)
			defer h.stop()
			f := filepath.Join(h.dir, "transaction.txt")
			if err := os.WriteFile(f, []byte("hello\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := h.app.EditorGroup.OpenFile(f); err != nil {
				t.Fatal(err)
			}
			api := app.NewPluginEditorAPI(h.app)
			api.BeginUndoGroup()
			api.Insert(0, 0, "A")
			if !saveAtEnd {
				h.exec("file.save")
			}
			api.Insert(0, 1, "B")
			if saveAtEnd {
				h.exec("file.save")
			}
			api.EndUndoGroup()
			h.exec("editor.undo")
			h.exec("editor.redo")
			if got := h.app.EditorGroup.ActiveBuffer().Lines[0]; got != "ABhello" {
				t.Fatalf("buffer = %q, want ABhello", got)
			}
			wantDisk := "Ahello\n"
			if saveAtEnd {
				wantDisk = "ABhello\n"
			}
			if got := readFile(t, f); got != wantDisk {
				t.Fatalf("disk = %q, want %q", got, wantDisk)
			}
			if got := h.app.EditorGroup.IsDirty(); got != !saveAtEnd {
				t.Fatalf("dirty = %v, want %v", got, !saveAtEnd)
			}
			if !saveAtEnd {
				h.exec("editor.quit")
				h.assertContains("Unsaved changes")
				if !*h.app.Running {
					t.Fatal("quit discarded unsaved transaction edits")
				}
			}
		})
	}
}

func TestPluginSetLineIdenticalTextIsUndoNoop(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	f := filepath.Join(h.dir, "noop.txt")
	requireNoError(t, os.WriteFile(f, []byte("hello\n"), 0644))
	h.openFile(f)
	h.redraw()

	h.pressRune('X')
	h.redraw()

	api := app.NewPluginEditorAPI(h.app)
	api.SetLine(0, "Xhello")
	h.redraw()

	h.exec("editor.undo")
	h.redraw()

	buf := h.app.EditorGroup.ActiveBuffer()
	if got := buf.Lines[0]; got != "hello" {
		t.Fatalf("undo after no-op set_line should undo the typed edit, got %q", got)
	}
}

func TestPluginSetLineDifferentTextPushesUndo(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	f := filepath.Join(h.dir, "change.txt")
	requireNoError(t, os.WriteFile(f, []byte("hello\n"), 0644))
	h.openFile(f)
	h.redraw()

	api := app.NewPluginEditorAPI(h.app)
	api.SetLine(0, "world")
	h.redraw()

	h.exec("editor.undo")
	h.redraw()

	buf := h.app.EditorGroup.ActiveBuffer()
	if got := buf.Lines[0]; got != "hello" {
		t.Fatalf("undo after set_line change should restore the original line, got %q", got)
	}
}

func TestPluginReplaceInvalidRangeIsNoop(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	f := filepath.Join(h.dir, "invalid.txt")
	requireNoError(t, os.WriteFile(f, []byte("alpha\nbeta\ngamma\n"), 0644))
	h.openFile(f)
	h.redraw()

	api := app.NewPluginEditorAPI(h.app)
	api.Replace(0, 0, -1, 0, "x")
	api.Replace(0, -1, 0, 2, "x")
	api.Replace(0, 0, 0, -1, "x")
	api.Replace(2, 0, 0, 3, "x")
	api.Replace(0, 4, 0, 1, "x")
	api.Insert(0, -1, "x")
	h.redraw()

	buf := h.app.EditorGroup.ActiveBuffer()
	if got := strings.Join(buf.Lines, "\n"); got != "alpha\nbeta\ngamma\n" {
		t.Fatalf("invalid ranges should leave the buffer unchanged, got %q", got)
	}
	if buf.Dirty {
		t.Fatal("invalid ranges should not mark the buffer dirty")
	}
}

func TestPluginEditPastLineEndUndoes(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	f := filepath.Join(h.dir, "pastend.txt")
	requireNoError(t, os.WriteFile(f, []byte("hello\n"), 0644))
	h.openFile(f)
	h.redraw()

	api := app.NewPluginEditorAPI(h.app)
	buf := h.app.EditorGroup.ActiveBuffer()

	api.Insert(0, 99, "!")
	if got := buf.Lines[0]; got != "hello!" {
		t.Fatalf("insert past line end should append, got %q", got)
	}
	h.exec("editor.undo")
	if got := buf.Lines[0]; got != "hello" {
		t.Fatalf("undo of insert past line end got %q", got)
	}

	api.Replace(0, 99, 0, 99, "?")
	if got := buf.Lines[0]; got != "hello?" {
		t.Fatalf("replace past line end should append, got %q", got)
	}
	h.exec("editor.undo")
	if got := buf.Lines[0]; got != "hello" {
		t.Fatalf("undo of replace past line end got %q", got)
	}
}

func TestDeleteLineOnEmptyBufferStaysClean(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	f := filepath.Join(h.dir, "empty.txt")
	requireNoError(t, os.WriteFile(f, []byte(""), 0644))
	h.openFile(f)
	h.redraw()

	h.exec("editor.deleteLine")
	h.redraw()

	if h.app.EditorGroup.IsDirty() {
		t.Fatal("deleting the only, empty line changes nothing and should not mark the buffer dirty")
	}
}
