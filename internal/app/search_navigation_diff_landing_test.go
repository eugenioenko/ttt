package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/diff"
)

func TestDiffSearchPaneTarget(t *testing.T) {
	cases := []struct {
		left, right string
		col         int
		wantRight   bool
		wantCol     int
		wantChanged bool
	}{
		{"old", "new needle", 8, true, 4, true},
		{"old needle", "new", 5, false, 5, true},
		{"", "added needle", 7, true, 6, true},
		{"deleted needle", "", 8, false, 8, true},
		{"same needle", "same needle", 5, false, 5, false},
	}
	for _, tc := range cases {
		right, col, changed := diffSearchPaneTarget(tc.left, tc.right, tc.col)
		if right != tc.wantRight || col != tc.wantCol || changed != tc.wantChanged {
			t.Errorf("diffSearchPaneTarget(%q, %q, %d) = (%v, %d, %v), want (%v, %d, %v)",
				tc.left, tc.right, tc.col, right, col, changed, tc.wantRight, tc.wantCol, tc.wantChanged)
		}
	}
}

func TestNavigateToSearchMatchDiffLandsOnRightPaneColumn(t *testing.T) {
	a, _, second := historyTestApp(t)
	a.FocusEditor()
	a.EditorGroup.OpenDiff("file.txt", diff.FileDiff{},
		[]string{"alpha", "old", "omega"}, []string{"alpha", "new needle", "omega"}, true)
	if err := a.EditorGroup.OpenFile(second); err != nil {
		t.Fatal(err)
	}
	a.EditorGroup.GoToLineCol(3, 4)

	a.Search.Input.SetText("needle")
	// Combined line is "old new needle": "needle" starts at rune column 8,
	// which is column 4 of the right pane.
	a.NavigateToSearchMatch("file.txt (diff)", 2, 8)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab not active after selection")
	}
	if got := dv.KeyPane().Cursor.Col; got != 4 {
		t.Fatalf("landed column = %d, want 4 (right-pane column)", got)
	}
	if got := dv.CursorRow(); got != 1 {
		t.Fatalf("landed row = %d, want 1", got)
	}
}

func TestNavigateToSearchMatchDiffLandsOnLeftPaneColumn(t *testing.T) {
	a, _, second := historyTestApp(t)
	a.FocusEditor()
	a.EditorGroup.OpenDiff("file.txt", diff.FileDiff{},
		[]string{"alpha", "old needle here", "omega"}, []string{"alpha", "new", "omega"}, true)
	if err := a.EditorGroup.OpenFile(second); err != nil {
		t.Fatal(err)
	}
	a.EditorGroup.GoToLineCol(3, 4)

	a.Search.Input.SetText("needle")
	// Combined line is "old needle here new": "needle" starts at rune
	// column 4 of the left pane.
	a.NavigateToSearchMatch("file.txt (diff)", 2, 4)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab not active after selection")
	}
	if got := dv.KeyPane().Cursor.Col; got != 4 {
		t.Fatalf("landed column = %d, want 4 (left-pane column)", got)
	}
	if got := dv.CursorRow(); got != 1 {
		t.Fatalf("landed row = %d, want 1", got)
	}
}

func TestNavigateToSearchMatchClosedDiffLeavesActiveDiff(t *testing.T) {
	a, _, _ := historyTestApp(t)
	a.FocusEditor()
	a.EditorGroup.OpenDiff("y.txt", diff.FileDiff{},
		[]string{"y1-old", "y2-old"}, []string{"y1-new", "y2-new"}, true)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("setup diff did not activate")
	}
	dv.ScrollToLine(1)
	if got := dv.CursorRow(); got != 1 {
		t.Fatalf("setup row = %d, want 1", got)
	}

	a.NavigateToSearchMatch("x.txt (diff)", 1, 0)
	if got := a.EditorGroup.ActiveFilePath(); got != "y.txt (diff)" {
		t.Fatalf("active path = %q, want the still-active diff", got)
	}
	if got := dv.CursorRow(); got != 1 {
		t.Fatalf("cursor row = %d, want 1 (failed selection must not scroll the active diff)", got)
	}
}

func TestNavigateToLocationUsesColumn(t *testing.T) {
	a, _, second := historyTestApp(t)
	a.navigateToLocation(second, 1, 2)
	cursor := a.EditorGroup.Editor.Cursor
	if cursor.Line != 1 || cursor.Col != 2 {
		t.Fatalf("cursor = line %d col %d, want line 1 col 2", cursor.Line, cursor.Col)
	}
}

func TestNavigateToSearchMatchStagedDiffLandsOnMatch(t *testing.T) {
	cases := []struct {
		name             string
		line, col        int
		wantRow, wantCol int
		wantText         string
	}{
		{"added text", 2, 8, 1, 4, "new needle"},
		{"unchanged text", 3, 5, 2, 5, "keep needle same"},
		{"removed text", 4, 8, 3, 8, "removed needle here"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, _, second := historyTestApp(t)
			a.EditorGroup.OpenDiffTab("file.txt (staged)", "", "file.txt", diff.FileDiff{},
				[]string{"alpha", "old", "keep needle same", "removed needle here", "omega"},
				[]string{"alpha", "new needle", "keep needle same", "replaced", "omega"}, true)
			if err := a.EditorGroup.OpenFile(second); err != nil {
				t.Fatal(err)
			}

			a.Search.Input.SetText("needle")
			a.NavigateToSearchMatch("file.txt (staged)", tc.line, tc.col)

			dv := a.EditorGroup.ActiveDiffWidget()
			if dv == nil {
				t.Fatal("staged diff tab not active after selecting a result")
			}
			pane := dv.KeyPane()
			if got := dv.CursorRow(); got != tc.wantRow {
				t.Errorf("row = %d, want %d", got, tc.wantRow)
			}
			if got := pane.Cursor.Col; got != tc.wantCol {
				t.Errorf("column = %d, want %d", got, tc.wantCol)
			}
			if got := pane.Buf.Lines[pane.Cursor.Line]; got != tc.wantText {
				t.Errorf("line = %q, want %q", got, tc.wantText)
			}
		})
	}
}

func TestNavigateToSearchMatchClosedStagedDiffOpensNothing(t *testing.T) {
	a, first, _ := historyTestApp(t)
	a.NavigateToSearchMatch("file.txt (staged)", 2, 4)
	if got := a.EditorGroup.ActiveFilePath(); got != first {
		t.Fatalf("active path = %q, want %q", got, first)
	}
}

func TestNavigateToSearchMatchOpensRealFileNamedLikeADiffTab(t *testing.T) {
	for _, suffix := range []string{" (staged)", " (diff)"} {
		t.Run(suffix, func(t *testing.T) {
			a, first, _ := historyTestApp(t)
			path := filepath.Join(t.TempDir(), "notes"+suffix)
			if err := os.WriteFile(path, []byte("alpha\nneedle here\nneedle again\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			a.NavigateToSearchMatch(path, 2, 0)

			if got := a.EditorGroup.ActiveFilePath(); got != path {
				t.Fatalf("active path = %q, want the real file %q", got, path)
			}
			if got := a.EditorGroup.Editor.Cursor.Line; got != 1 {
				t.Fatalf("cursor line = %d, want 1", got)
			}

			// A second selection while the file's tab is already open must
			// still move the cursor to the match.
			a.EditorGroup.GoToLine(1)
			a.NavigateToSearchMatch(path, 3, 0)
			if got := a.EditorGroup.Editor.Cursor.Line; got != 2 {
				t.Fatalf("cursor line after second selection = %d, want 2", got)
			}

			// Coming from another file, one Back must return to that file,
			// not stop at the already open tab's previous cursor.
			a.EditorGroup.OpenFile(first)
			a.EditorGroup.PlaceCursor(5, 2)
			a.NavigateToSearchMatch(path, 2, 0)
			a.NavigateBack()
			checkLocation(t, a, first, 5, 2)
		})
	}
}

func TestNavigateToSearchMatchPrefersUnopenedPRDiffOverSameNamedFile(t *testing.T) {
	a, _, _ := historyTestApp(t)
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "file.txt (diff)"), []byte("unrelated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const diffText = "--- a/file.txt\n+++ b/file.txt\n@@ -1 +1 @@\n-old\n+new\n"
	a.Changes.PRGroups = []prGroup{{PRDiffs: map[string]string{"file.txt": diffText}}}

	a.NavigateToSearchMatch("file.txt (diff)", 1, 0)

	if a.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatalf("active tab = %q, want the PR diff for file.txt", a.EditorGroup.ActiveFilePath())
	}
}

func TestNavigateToSearchMatchMovesCursorInOpenTabOfDeletedFile(t *testing.T) {
	a, _, _ := historyTestApp(t)
	path := filepath.Join(t.TempDir(), "notes (staged)")
	if err := os.WriteFile(path, []byte("alpha\nneedle here\nneedle again\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.NavigateToSearchMatch(path, 2, 0)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	a.NavigateToSearchMatch(path, 3, 0)

	if got := a.EditorGroup.ActiveFilePath(); got != path {
		t.Fatalf("active path = %q, want %q", got, path)
	}
	if got := a.EditorGroup.Editor.Cursor.Line; got != 2 {
		t.Fatalf("cursor line = %d, want 2", got)
	}
}
