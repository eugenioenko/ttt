package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/fold"
	"github.com/gdamore/tcell/v3"
)

func sharedTestGroups(t *testing.T) (*EditorGroupWidget, *EditorGroupWidget) {
	t.Helper()
	left := newRenameGroup(t, filepath.Join(t.TempDir(), "shared.go"), "package main\n\nvar message = \"hello\"\n")
	right := NewEditorGroupWidget(nil, 4, true, "relative")
	right.SyntaxHighlight = true
	groups := []*EditorGroupWidget{left, right}
	for _, g := range groups {
		g.RelatedGroups = func() []*EditorGroupWidget { return groups }
	}
	if !left.CloneActiveTabTo(right) {
		t.Fatal("failed to split document")
	}
	t.Cleanup(func() { left.CloseAllTabs(); right.CloseAllTabs() })
	return left, right
}

func TestSharedDocumentIndependentViewsAndUndo(t *testing.T) {
	left, right := sharedTestGroups(t)
	if left.Editor.Cursor == right.Editor.Cursor || left.Editor.Viewport == right.Editor.Viewport || left.Editor.Selection == right.Editor.Selection || left.Editor.Highlighter == right.Editor.Highlighter {
		t.Fatal("split shared per-view state")
	}
	if left.ActiveBuffer() != right.ActiveBuffer() || left.Editor.Undo != right.Editor.Undo {
		t.Fatal("split copied the document instead of sharing it")
	}
	left.GoToLineCol(3, 5)
	left.Editor.Selection.Active = true
	left.Editor.Selection.Anchor.Line, left.Editor.Selection.Anchor.Col = 2, 1
	left.activeTab().rememberView()
	right.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	right.SyncDocumentViews()
	if left.Editor.Cursor.Line != 3 || left.Editor.Cursor.Col != 4 || left.ActiveBuffer().Lines[3] != "var message = \"hello\"" {
		t.Fatalf("other view lost its position after a newline above it: %+v", left.Editor.Cursor)
	}
	if left.Editor.Selection.Anchor.Line != 3 || left.Editor.Selection.Anchor.Col != 1 {
		t.Fatal("the other view's selection did not follow the inserted line")
	}
	right.Undo()
	right.SyncDocumentViews()
	if left.Editor.Cursor.Line != 2 || left.ActiveBuffer().Dirty {
		t.Fatalf("shared undo did not restore the document: %+v dirty %v", left.Editor.Cursor, left.ActiveBuffer().Dirty)
	}
	if left.Editor.Selection.Anchor.Line != 2 || left.Editor.Selection.Anchor.Col != 1 {
		t.Fatal("shared undo did not restore the other view's selection")
	}
	top := right.Editor.Viewport.TopLine
	left.Editor.Viewport.TopLine = top + 1
	if right.Editor.Viewport.TopLine != top {
		t.Fatal("scrolling one view scrolled the other")
	}
}

func TestSharedDocumentRefreshesSourceLanguageBeforeSync(t *testing.T) {
	left, right := sharedTestGroups(t)
	source, peer := left.activeTab(), right.activeTab()
	prevSource, prevPeer := source.Highlighter, peer.Highlighter
	source.FilePath = filepath.Join(filepath.Dir(source.FilePath), "renamed.py")
	source.LanguageID = ""

	left.SyncDocumentViews()

	if source.LanguageID != "python" {
		t.Fatalf("source language = %q, want python", source.LanguageID)
	}
	if peer.LanguageID != "python" {
		t.Fatalf("peer language = %q, want python", peer.LanguageID)
	}
	if source.Highlighter == nil || source.Highlighter == prevSource {
		t.Fatal("source highlighter was not rebuilt for the new language")
	}
	if left.Editor.Highlighter != source.Highlighter {
		t.Fatal("the active editor kept the stale highlighter")
	}
	if peer.Highlighter == nil || peer.Highlighter == prevPeer || right.Editor.Highlighter != peer.Highlighter {
		t.Fatal("the peer highlighter was not rebuilt")
	}
}

// Saving can change the detected language, so the source tab and its active
// editor must pick up the rebuilt highlighter, not just the peer views.
func TestSaveRebuildsSourceHighlighter(t *testing.T) {
	left, right := sharedTestGroups(t)
	source := left.activeTab()
	prev := source.Highlighter
	source.FilePath = filepath.Join(filepath.Dir(source.FilePath), "renamed.py")
	source.LanguageID = ""

	if !left.finishSave(source, nil) {
		t.Fatal("save failed")
	}
	if source.LanguageID != "python" || source.Highlighter == nil || source.Highlighter == prev {
		t.Fatalf("source language = %q, highlighter rebuilt = %v", source.LanguageID, source.Highlighter != prev)
	}
	if left.Editor.Highlighter != source.Highlighter || left.Editor.languageID != "python" {
		t.Fatal("the active editor kept the stale language or highlighter")
	}
	if peer := right.activeTab(); peer.LanguageID != "python" || right.Editor.Highlighter != peer.Highlighter {
		t.Fatal("the peer view did not follow the save")
	}
}

func TestSharedDocumentPropagatesEmptyDetectionToPeer(t *testing.T) {
	left, right := sharedTestGroups(t)
	source, peer := left.activeTab(), right.activeTab()
	source.FilePath, source.IconPath = "", ""
	peer.FilePath, peer.IconPath = "", ""
	source.LanguageID = ""
	peer.LanguageID = "peer-detected"

	left.SyncDocumentViews()

	if source.LanguageID != "" {
		t.Fatalf("source language = %q, want empty", source.LanguageID)
	}
	if peer.LanguageID != "" {
		t.Fatalf("peer language = %q, want empty after propagation", peer.LanguageID)
	}
}

func TestSharedDocumentCloseKeepsLanguageAndSaveAsUpdatesBoth(t *testing.T) {
	left, right := sharedTestGroups(t)
	closed := 0
	for _, group := range []*EditorGroupWidget{left, right} {
		group.OnFileClose = func(string, string) { closed++ }
	}
	path := filepath.Join(t.TempDir(), "renamed.go")
	if !right.SaveAs(path) || left.ActiveFilePath() != path || left.ActiveBuffer() != right.ActiveBuffer() {
		t.Fatal("Save As did not update both views")
	}
	left.CloseTab()
	if closed != 0 || right.Editor.Highlighter == nil {
		t.Fatal("closing one view closed the shared document")
	}
	right.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	right.Editor.FlushOnChange()
	right.CloseTab()
	if closed != 1 {
		t.Fatalf("document closes = %d, want one", closed)
	}
}

func TestSharedDocumentSaveAsGuardsOtherGroup(t *testing.T) {
	left, right := sharedTestGroups(t)
	path := filepath.Join(t.TempDir(), "destination.txt")
	if err := os.WriteFile(path, []byte("destination\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := right.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	right.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if left.SaveAs(path) {
		t.Fatal("Save As replaced an unsaved document in another group")
	}
	right.Undo()
	if !left.SaveAs(path) {
		t.Fatal("Save As could not replace a clean destination")
	}
	if right.TabCount() != 1 || right.ActiveBuffer() != left.ActiveBuffer() || right.Editor.Undo != left.Editor.Undo {
		t.Fatal("Save As left duplicate or independent destination views")
	}
}

func TestClonedDocumentDoesNotInheritPlaceholderPin(t *testing.T) {
	source := newRenameGroup(t, filepath.Join(t.TempDir(), "file.txt"), "text")
	target := NewEditorGroupWidget(nil, 4, true, "relative")
	target.TogglePinTab()
	placeholder := target.ActiveBuffer()
	if !source.CloneActiveTabTo(target) || target.TabCount() != 2 || target.IsActiveTabPinned() || target.pinnedCount != 1 || target.tabs[0].Buf != placeholder {
		t.Fatal("shared open discarded the pinned placeholder or inherited its pin")
	}
}

func TestSharedDocumentReloadAndRenameKeepOneLifecycle(t *testing.T) {
	left, right := sharedTestGroups(t)
	oldPath := left.ActiveFilePath()
	if err := os.WriteFile(oldPath, []byte("package updated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !left.ReloadFile(oldPath) || right.ActiveBuffer().Lines[0] != "package updated" {
		t.Fatal("reloading one view did not update the shared document")
	}
	var closed, opened []string
	for _, group := range []*EditorGroupWidget{left, right} {
		group.OnFileClose = func(path, _ string) { closed = append(closed, path) }
		group.OnFileOpen = func(path, _ string, _ []string) { opened = append(opened, path) }
	}
	newPath := filepath.Join(filepath.Dir(oldPath), "renamed.go")
	if err := os.Rename(oldPath, newPath); err != nil {
		t.Fatal(err)
	}
	if !left.RenamePath(oldPath, newPath) || right.RenamePath(oldPath, newPath) {
		t.Fatal("rename was not applied once across related views")
	}
	if right.ActiveFilePath() != newPath || left.ActiveBuffer() != right.ActiveBuffer() {
		t.Fatal("renaming one view detached its peer")
	}
	if len(closed) != 1 || closed[0] != oldPath || len(opened) != 1 || opened[0] != newPath {
		t.Fatalf("document lifecycle: closed %v, opened %v", closed, opened)
	}
}

func TestCloningKeepsAnEditedThenUndonePlaceholder(t *testing.T) {
	source := newRenameGroup(t, filepath.Join(t.TempDir(), "file.txt"), "text")
	target := NewEditorGroupWidget(nil, 4, true, "relative")
	buf := target.ActiveBuffer()
	target.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	target.Undo()
	if buf.Dirty || buf.Lines[0] != "" {
		t.Fatal("undo did not return the placeholder to empty")
	}
	if !source.CloneActiveTabTo(target) || target.TabCount() != 2 || target.tabs[0].Buf != buf {
		t.Fatal("cloning discarded a placeholder the user had edited")
	}
}

func TestSharedSaveAsResetsReplacedViewState(t *testing.T) {
	left, right := sharedTestGroups(t)
	path := filepath.Join(t.TempDir(), "target.go")
	if err := os.WriteFile(path, []byte("root\n"+strings.Repeat(" child\n", 9)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := right.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	right.GoToLineCol(10, 3)
	right.Editor.Selection.Active = true
	right.Editor.Selection.Anchor.Line, right.Editor.Selection.Anchor.Col = 9, 4
	right.activeTab().Folds.SetRanges([]fold.Range{{StartLine: 0, EndLine: 9}})
	right.activeTab().Folds.Collapse(0)
	if !left.SaveAs(path) {
		t.Fatal("Save As failed")
	}
	right.activeTab().Folds.Resolve()
	if right.activeTab().Folds.FoldAt(0) != nil || right.Editor.Selection.Active {
		t.Fatal("replaced view retained folds or a selection from the previous document")
	}
	if right.Editor.Cursor.Line >= len(right.ActiveBuffer().Lines) {
		t.Fatal("replaced view retained a cursor outside the new document")
	}
}

func TestPeerEditsClearSecondaryCursorsInChangedViews(t *testing.T) {
	for _, inactive := range []bool{false, true} {
		name := "active tab"
		if inactive {
			name = "inactive tab"
		}
		t.Run(name, func(t *testing.T) {
			left, right := sharedTestGroups(t)
			path := left.ActiveFilePath()
			left.AddCursor(2, 3)
			if left.MultiCursorCount() != 2 {
				t.Fatal("secondary cursor was not added")
			}
			if inactive {
				left.NewFileFromText("unrelated\ntext")
				left.AddCursor(1, 1)
			}
			otherMulti := left.Editor.Multi
			right.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			right.SyncDocumentViews()
			if inactive {
				if left.Editor.Multi != otherMulti || left.MultiCursorCount() != 2 {
					t.Fatal("a peer edit changed cursors in an unrelated active tab")
				}
				left.SwitchToTabByPath(path)
			}
			if left.Editor.Multi != nil || left.activeTab().Multi != nil {
				t.Fatal("the changed view retained stale secondary cursors")
			}
			left.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "z", 0))
			if strings.Count(strings.Join(left.ActiveBuffer().Lines, "\n"), "z") != 1 {
				t.Fatal("the next edit used stale secondary cursor positions")
			}
		})
	}
}
