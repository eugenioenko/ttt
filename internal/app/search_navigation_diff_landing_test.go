package app

import (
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
