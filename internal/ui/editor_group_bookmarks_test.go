package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/fold"
	"github.com/eugenioenko/ttt/internal/core/undo"
	"github.com/eugenioenko/ttt/internal/term"
)

func openBookmarkFiles(t *testing.T) (g *EditorGroupWidget, a, b string) {
	t.Helper()
	tmp := t.TempDir()
	a = filepath.Join(tmp, "a.txt")
	b = filepath.Join(tmp, "b.txt")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("one\ntwo\nthree"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	g = NewEditorGroupWidget(nil, 4, true, "relative")
	requireNoError(t, g.OpenFile(a))
	requireNoError(t, g.OpenFile(a))
	requireNoError(t, g.OpenFile(b))
	e := g.Editor
	e.SetBookmark(1, '*', term.StyleDefault)
	requireNoError(t, g.OpenFile(a))
	return g, a, b
}

func TestToggleBookmarkCommand(t *testing.T) {
	g, _, _ := openBookmarkFiles(t)
	e := g.Editor
	e.Cursor.Line = 2

	g.ToggleBookmark()
	if _, ok := g.Editor.GetBookmark(2); !ok {
		t.Fatal("toggle did not add a bookmark")
	}

	g.ToggleBookmark()
	if _, ok := g.Editor.GetBookmark(2); ok {
		t.Fatal("toggle did not remove the bookmark")
	}
}

func TestToggleBookmarkOnReadOnlyPane(t *testing.T) {
	g, a, _ := openBookmarkFiles(t)
	requireNoError(t, g.OpenFileReadOnly(a, ""))
	e := g.Editor
	e.Cursor.Line = 2

	g.ToggleBookmark()
	if _, ok := g.Editor.GetBookmark(2); !ok {
		t.Fatal("toggle did not add a bookmark in a read-only pane")
	}

	g.ToggleBookmark()
	if _, ok := g.Editor.GetBookmark(2); ok {
		t.Fatal("toggle did not remove a bookmark in a read-only pane")
	}
}

func TestJumpBookmarkWrapsAtBothEnds(t *testing.T) {
	g, a, _ := openBookmarkFiles(t)
	requireNoError(t, g.OpenFile(a))
	g.Editor.ClearBookmarks()
	g.Editor.SetBookmark(0, '*', term.StyleDefault)
	g.Editor.SetBookmark(2, '*', term.StyleDefault)

	g.Editor.Cursor.Line = 1
	if !g.JumpBookmark(1) || g.Editor.Cursor.Line != 2 {
		t.Fatalf("next bookmark from line 1 = %d, want 2", g.Editor.Cursor.Line)
	}
	if !g.JumpBookmark(1) || g.Editor.Cursor.Line != 0 {
		t.Fatalf("next bookmark from the last = %d, want it to wrap to 0", g.Editor.Cursor.Line)
	}
	if !g.JumpBookmark(-1) || g.Editor.Cursor.Line != 2 {
		t.Fatalf("previous bookmark from the first = %d, want it to wrap to 2", g.Editor.Cursor.Line)
	}
}

func TestJumpBookmarkExpandsCollapsedFold(t *testing.T) {
	e := newEditorWithLines(foldSample...)
	e.Folds = fold.NewState()
	e.Folds.SetRanges(fold.ComputeIndentRanges(e.Buf.Lines))
	e.Folds.Toggle(1)
	e.SetBookmark(2, '*', term.StyleDefault)
	e.Cursor.Line = 0

	if !e.JumpBookmark(1) {
		t.Fatal("jump found no bookmark")
	}
	if e.Folds.IsCollapsed(1) {
		t.Fatal("fold hiding the bookmark was not expanded")
	}
	if e.Cursor.Line != 2 {
		t.Fatalf("cursor line = %d, want the bookmarked line 2", e.Cursor.Line)
	}
}

func TestBookmarksShiftWithInsertedLines(t *testing.T) {
	e := newEditorWithLines("a", "b", "c")
	e.SetBookmark(1, 'B', term.StyleDefault)
	e.SetBookmark(2, 'C', term.StyleDefault)
	bookmarks := e.Bookmarks

	e.ExecCommand(&undo.InsertLineCommand{Idx: 0, Text: "new"})

	if _, ok := e.Bookmarks[1]; ok {
		t.Fatal("a bookmark stayed on the line number of an unrelated line")
	}
	if b, ok := bookmarks[2]; !ok || b.Icon != 'B' {
		t.Fatalf("bookmark for old line 1 = %+v, want it at 2 on the same map", b)
	}
	if _, ok := bookmarks[3]; !ok {
		t.Fatal("bookmark for old line 2 was not shifted to 3")
	}
}

func TestBookmarksOnDeletedLinesAreDropped(t *testing.T) {
	e := newEditorWithLines("a", "b", "c", "d")
	e.SetBookmark(1, 'B', term.StyleDefault)
	e.SetBookmark(2, 'C', term.StyleDefault)
	e.SetBookmark(3, 'D', term.StyleDefault)

	e.ExecCommand(&undo.DeleteLineCommand{Idx: 1})

	if len(e.Bookmarks) != 2 {
		t.Fatalf("bookmarks = %v, want the deleted line's bookmark dropped", e.Bookmarks)
	}
	if b, ok := e.Bookmarks[1]; !ok || b.Icon != 'C' {
		t.Fatalf("bookmark at 1 = %+v, want the one from old line 2", b)
	}
	if b, ok := e.Bookmarks[2]; !ok || b.Icon != 'D' {
		t.Fatalf("bookmark at 2 = %+v, want the one from old line 3", b)
	}
}

func TestBookmarksMergeWhenLinesCollapse(t *testing.T) {
	e := newEditorWithLines("a", "b", "c", "d")
	e.SetBookmark(1, 'B', term.StyleDefault)
	e.SetBookmark(2, 'C', term.StyleDefault)

	e.ExecCommand(&undo.ReplaceLinesCommand{
		Start:    1,
		OldLines: []string{"b", "c"},
		NewLines: []string{"bc"},
	})

	if len(e.Bookmarks) != 1 {
		t.Fatalf("bookmarks = %v, want colliding bookmarks merged", e.Bookmarks)
	}
	if b, ok := e.Bookmarks[1]; !ok || b.Icon != 'B' {
		t.Fatalf("bookmark at 1 = %+v, want the earliest bookmark to win", b)
	}
}

func TestBookmarksSurviveUndoGroupLongerThanChangeLog(t *testing.T) {
	g, a, _ := openBookmarkFiles(t)
	requireNoError(t, g.OpenFile(a))
	g.Editor.SetBookmark(2, 'C', term.StyleDefault)
	g.Editor.Cursor.Line = 0
	g.Editor.Cursor.Col = 0
	for range 65 {
		g.Editor.execRune('x')
	}

	g.Undo()

	if got := g.Editor.Buf.Lines[0]; got != "one" {
		t.Fatalf("undo left line 0 = %q, want the original text", got)
	}
	if b, ok := g.Editor.GetBookmark(2); !ok || b.Icon != 'C' {
		t.Fatalf("bookmark on an untouched line = %+v, want it kept at line 2", b)
	}
}

func TestBookmarksFollowBatchedSplitsLongerThanChangeLog(t *testing.T) {
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = "text"
	}
	e := newEditorWithLines(lines...)
	e.SetBookmark(90, 'B', term.StyleDefault)

	var cmds []undo.EditCommand
	for i := range 65 {
		cmds = append(cmds, &undo.SplitLineCommand{Line: i, Col: 0})
	}
	e.ExecCommand(&undo.BatchCommand{Commands: cmds})

	if b, ok := e.GetBookmark(155); !ok || b.Icon != 'B' {
		t.Fatalf("bookmark at 155 = %+v (found %v), want the one from line 90; bookmarks %v", b, ok, e.Bookmarks)
	}
}

func TestBookmarksFollowRepeatedEnterSplits(t *testing.T) {
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = "text"
	}
	e := newEditorWithLines(lines...)
	e.SetBookmark(90, 'B', term.StyleDefault)
	e.Cursor.Line = 0

	for range 65 {
		e.execEnter()
	}

	if b, ok := e.GetBookmark(155); !ok || b.Icon != 'B' {
		t.Fatalf("bookmark at 155 = %+v (found %v), want the one from line 90; bookmarks %v", b, ok, e.Bookmarks)
	}
}

func TestJumpBookmarkWithoutBookmarksReportsNothing(t *testing.T) {
	g, a, _ := openBookmarkFiles(t)
	requireNoError(t, g.OpenFile(a))
	g.Editor.ClearBookmarks()

	if g.JumpBookmark(1) {
		t.Fatal("jump reported a bookmark in an unmarked file")
	}
}

func TestBookmarksFollowInactiveTabRename(t *testing.T) {
	g, _, b := openBookmarkFiles(t)
	renamed := filepath.Join(filepath.Dir(b), "renamed.txt")

	g.RenamePath(b, renamed)
	requireNoError(t, g.OpenFile(renamed))

	if _, ok := g.Editor.GetBookmark(1); !ok || g.ActiveFilePath() != renamed {
		t.Fatalf("bookmark lost after renaming an inactive tab (active %q)", g.ActiveFilePath())
	}
}

func TestBookmarksFollowActiveTabRename(t *testing.T) {
	g, a, b := openBookmarkFiles(t)
	requireNoError(t, g.OpenFile(a))
	g.Editor.SetBookmark(1, '*', term.StyleDefault)
	renamed := filepath.Join(filepath.Dir(a), "renamed.txt")

	g.RenamePath(a, renamed)
	requireNoError(t, g.OpenFile(b))
	requireNoError(t, g.OpenFile(renamed))

	if _, ok := g.Editor.GetBookmark(1); !ok {
		t.Fatal("bookmark lost after renaming the active tab and switching away")
	}
}

func TestBookmarksFollowSaveAs(t *testing.T) {
	g, a, b := openBookmarkFiles(t)
	requireNoError(t, g.OpenFile(a))
	g.Editor.SetBookmark(1, '*', term.StyleDefault)
	saved := filepath.Join(filepath.Dir(a), "saved.txt")

	if !g.SaveAs(saved) {
		t.Fatal("SaveAs failed")
	}
	requireNoError(t, g.OpenFile(b))
	requireNoError(t, g.OpenFile(saved))

	if _, ok := g.Editor.GetBookmark(1); !ok {
		t.Fatal("bookmark lost after Save As and switching away")
	}
}

func TestBookmarksFollowRenameOfReplacedPreviewTab(t *testing.T) {
	tmp := t.TempDir()
	a := filepath.Join(tmp, "a.txt")
	b := filepath.Join(tmp, "b.txt")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("one\ntwo"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	g := NewEditorGroupWidget(nil, 4, true, "relative")
	requireNoError(t, g.OpenFile(a))
	g.Editor.SetBookmark(1, '*', term.StyleDefault)
	requireNoError(t, g.OpenFile(b))
	renamed := filepath.Join(tmp, "renamed.txt")

	g.RenamePath(a, renamed)
	requireNoError(t, g.OpenFile(renamed))

	if _, ok := g.Editor.GetBookmark(1); !ok {
		t.Fatal("bookmark lost after renaming a file whose preview tab was replaced")
	}
}

func TestBookmarksFollowFolderRename(t *testing.T) {
	g, a, b := openBookmarkFiles(t)
	dir := filepath.Dir(a)
	moved := dir + "-moved"

	g.RenamePath(dir, moved)
	// The bookmark lives on b (opened second), which is renamed to moved/Base(b).
	// Open b last so the active tab is the renamed b file, the path that holds the bookmark.
	requireNoError(t, g.OpenFile(filepath.Join(moved, filepath.Base(a))))
	requireNoError(t, g.OpenFile(filepath.Join(moved, filepath.Base(b))))

	want := filepath.Join(moved, filepath.Base(b))
	if got := g.ActiveFilePath(); got != want {
		t.Fatalf("active tab = %q, want %q", got, want)
	}
	if _, ok := g.Editor.GetBookmark(1); !ok {
		t.Fatal("bookmark lost after renaming the parent folder")
	}
}
