package app

import (
	"fmt"
	"slices"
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

func TestRecordDiffNavigationJumpWithoutSource(t *testing.T) {
	a := &App{navHistory: []navPosition{
		{Path: "a.txt", Line: 0, Col: 0},
		{Path: "b.txt", Line: 1, Col: 1},
	}, navIndex: 0}
	a.recordDiffNavigationJump(navPosition{}, false, "x.txt (diff)", 3, true, 2)
	want := []navPosition{
		{Path: "a.txt", Line: 0, Col: 0},
		{Path: "x.txt (diff)", Line: 3, Col: 2, Diff: true, Right: true},
	}
	if !slices.Equal(a.navHistory, want) || a.navIndex != 1 {
		t.Fatalf("history = %+v idx %d, want %+v idx 1 (forward truncated, destination recorded)", a.navHistory, a.navIndex, want)
	}
}

func TestNavigationHistoryClosedDiffDoesNotBlockBack(t *testing.T) {
	a, start, bPath := navDispatchApp(t)
	a.FocusEditor()
	p0 := navPosition{Path: start, Line: 1, Col: 1}
	p1 := navPosition{Path: bPath, Line: 2, Col: 3}

	oldLines := make([]string, 20)
	newLines := make([]string, 20)
	for i := range oldLines {
		oldLines[i] = fmt.Sprintf("old-%02d", i+1)
		newLines[i] = fmt.Sprintf("new-%02d needle", i+1)
	}
	a.EditorGroup.OpenDiff("file.txt", diff.FileDiff{}, oldLines, newLines, true)
	requireNoError(t, a.EditorGroup.OpenFile(bPath))
	a.EditorGroup.GoToLineCol(3, 4)
	a.Search.Input.SetText("needle")
	a.NavigateToSearchMatch("file.txt (diff)", 15, 0)
	if a.EditorGroup.ActiveDiffWidget() == nil || a.navIndex != 2 {
		t.Fatalf("setup: dv=%v idx=%d hist=%+v", a.EditorGroup.ActiveDiffWidget() != nil, a.navIndex, a.navHistory)
	}

	cPath := writeNavTarget(t, "c.txt", "c1\nc2\n")
	a.navigateToLocation(cPath, 1, 1)
	if !a.switchToDiffTab("file.txt (diff)") {
		t.Fatal("setup: could not reactivate diff tab")
	}
	a.EditorGroup.CloseTab()
	if a.EditorGroup.ActiveDiffWidget() != nil {
		t.Fatal("diff tab still active after close")
	}
	requireNoError(t, a.EditorGroup.OpenFile(cPath))
	a.EditorGroup.GoToLineCol(1, 1)
	a.NavigateBack()
	if got := navTestPosition(a); got != p1 {
		t.Fatalf("back over closed diff = %+v, want %+v", got, p1)
	}
	for _, e := range a.navHistory {
		if e.Diff {
			t.Fatalf("closed diff entry still in history %+v", a.navHistory)
		}
	}
	a.NavigateBack()
	if got := navTestPosition(a); got != p0 {
		t.Fatalf("second back = %+v, want %+v", got, p0)
	}
}

func TestNavigationHistoryDiffSearchLandsOnRightPaneColumn(t *testing.T) {
	a, _, bPath := navDispatchApp(t)
	a.FocusEditor()
	a.EditorGroup.OpenDiff("file.txt", diff.FileDiff{},
		[]string{"alpha", "old", "omega"}, []string{"alpha", "new needle", "omega"}, true)
	requireNoError(t, a.EditorGroup.OpenFile(bPath))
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
	entry := a.navHistory[a.navIndex]
	if !entry.Diff || !entry.Right || entry.Line != 1 || entry.Col != 4 {
		t.Fatalf("recorded entry = %+v, want diff right entry line 1 col 4", entry)
	}
}

func TestNavigationHistoryRestoresDiffProjectionSide(t *testing.T) {
	a, _, bPath := navDispatchApp(t)
	a.FocusEditor()
	a.EditorGroup.OpenDiff("file.txt", diff.FileDiff{},
		[]string{"alpha", "old line", "omega"}, []string{"alpha", "new line", "omega"}, true)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab did not activate")
	}
	dv.ScrollToLineOnSide(1, false)
	placeDiffCursorCol(dv, 2)
	if pos, ok := a.currentNavPosition(); !ok || !pos.Diff || pos.Right || pos.Line != 1 || pos.Col != 2 {
		t.Fatalf("left-side position = %+v ok=%v, want diff left entry line 1 col 2", pos, ok)
	}

	a.navigateToLocation(bPath, 1, 1)
	a.NavigateBack()
	dv = a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab not restored")
	}
	if pos, ok := a.currentNavPosition(); !ok || pos.Right || pos.Line != 1 || pos.Col != 2 {
		t.Fatalf("restored position = %+v ok=%v, want left side line 1 col 2", pos, ok)
	}
}

func TestNavigateToSearchMatchClosedDiffRecordsNothing(t *testing.T) {
	a, _, _ := navDispatchApp(t)
	a.FocusEditor()
	a.EditorGroup.OpenDiff("y.txt", diff.FileDiff{}, []string{"y-old"}, []string{"y-new"}, true)
	if a.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("setup diff did not activate")
	}
	before := append([]navPosition(nil), a.navHistory...)
	beforeIdx := a.navIndex

	a.NavigateToSearchMatch("x.txt (diff)", 1, 0)
	if !slices.Equal(a.navHistory, before) || a.navIndex != beforeIdx {
		t.Fatalf("history changed after failed selection: %+v idx %d, want %+v idx %d", a.navHistory, a.navIndex, before, beforeIdx)
	}
	if got := a.EditorGroup.ActiveFilePath(); got != "y.txt (diff)" {
		t.Fatalf("active path = %q, want the still-active diff", got)
	}
}

func TestNavigationHistorySaveAsFollowsDocument(t *testing.T) {
	a, _, _ := navigationTestApp(t)
	bPath := writeNavTarget(t, "b.txt", "b1\nb2\n")
	a.EditorGroup.NewFile()
	untitledPath := a.EditorGroup.ActiveFilePath()
	a.EditorGroup.ActiveBuffer().SetLines([]string{"u-one", "u-two"})
	a.EditorGroup.ActiveBuffer().Dirty = true

	a.navigateToLocation(bPath, 1, 1)
	a.NavigateBack()
	if got := a.EditorGroup.ActiveFilePath(); got != untitledPath {
		t.Fatalf("back path = %q, want untitled %q", got, untitledPath)
	}

	savedPath := writeNavTarget(t, "saved.txt", "placeholder\n")
	a.saveFileAs(savedPath, nil)
	for _, e := range a.navHistory {
		if e.Path == untitledPath {
			t.Fatalf("history still records the untitled path after Save As: %+v", a.navHistory)
		}
	}

	a.navigateToLocation(bPath, 1, 1)
	a.NavigateBack()
	if got := a.EditorGroup.ActiveFilePath(); got != savedPath {
		t.Fatalf("back after Save As path = %q, want %q", got, savedPath)
	}
	if lines := a.EditorGroup.ActiveBuffer().Lines; !slices.Equal(lines, []string{"u-one", "u-two"}) {
		t.Fatalf("lines after back = %q, want the saved document content", lines)
	}
}
