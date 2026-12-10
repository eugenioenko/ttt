package app

import (
	"fmt"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/ui"

	"github.com/gdamore/tcell/v3"
)

// Regression tests for the recurrence of defect NAV-72-1/diff-search-history
// (attempt n=3): a successful jump FROM a diff must record the actual diff
// position occupied immediately before the jump as the source, so Alt+Left
// restores that exact diff position (active diff, row and column) and
// Alt+Right restores the exact destination. Authored against the pre-fix
// candidate (must fail there) and not rewritten after the fix.

func setupNavDiffSourceApp(t *testing.T) (*App, string, string) {
	t.Helper()
	a, start, bPath := navDispatchApp(t)
	a.FocusEditor()
	p1 := navPosition{Path: bPath, Line: 2, Col: 3}
	if got := navTestPosition(a); got != p1 {
		t.Fatalf("setup position = %+v, want %+v", got, p1)
	}

	oldLines := make([]string, 20)
	newLines := make([]string, 20)
	for i := range oldLines {
		oldLines[i] = fmt.Sprintf("old-%02d", i+1)
		newLines[i] = fmt.Sprintf("new-%02d needle", i+1)
	}
	a.EditorGroup.OpenDiff("file.txt", diff.FileDiff{}, oldLines, newLines, true)
	if a.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("diff tab did not activate on OpenDiff")
	}
	requireNoError(t, a.EditorGroup.OpenFile(bPath))
	a.EditorGroup.GoToLineCol(3, 4)
	if a.EditorGroup.ActiveDiffWidget() != nil {
		t.Fatal("editor tab did not reactivate before selection")
	}
	if got := navTestPosition(a); got != p1 {
		t.Fatalf("pre-selection position = %+v, want %+v", got, p1)
	}

	a.Search.Input.SetText("needle")
	a.NavigateToSearchMatch("file.txt (diff)", 15, 0)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab not active after search-result selection")
	}
	if got := dv.CursorRow(); got != 14 {
		t.Fatalf("diff cursor row after selection = %d, want 14", got)
	}

	// Occupy an actual diff position distinct from the recorded arrival
	// entry (row 14, col 0): row 9, col 2. This is the source a jump away
	// from the diff must retain.
	dv.ScrollToLine(9)
	pane := dv.KeyPane()
	if pane == nil || pane.Cursor == nil {
		t.Fatal("diff pane cursor unavailable after ScrollToLine")
	}
	pane.Cursor.Col = 2
	if got := dv.CursorRow(); got != 9 {
		t.Fatalf("actual diff source row = %d, want 9", got)
	}
	return a, start, bPath
}

func assertNavDiffPosition(t *testing.T, a *App, want navPosition, label string) {
	t.Helper()
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatalf("%s: diff tab not active, want %q row %d col %d", label, want.Path, want.Line, want.Col)
	}
	if got := a.EditorGroup.ActiveFilePath(); got != want.Path {
		t.Fatalf("%s: active path = %q, want %q", label, got, want.Path)
	}
	if got := dv.CursorRow(); got != want.Line {
		t.Fatalf("%s: diff row = %d, want %d", label, got, want.Line)
	}
	pane := dv.KeyPane()
	if pane == nil || pane.Cursor == nil {
		t.Fatalf("%s: diff pane cursor unavailable", label)
	}
	if got := pane.Cursor.Col; got != want.Col {
		t.Fatalf("%s: diff column = %d, want %d", label, got, want.Col)
	}
}

func TestNavigationHistoryDiffToFileRestoresActualDiffSource(t *testing.T) {
	a, _, _ := setupNavDiffSourceApp(t)
	a.FocusEditor()
	src := navPosition{Path: "file.txt (diff)", Line: 9, Col: 2, Diff: true}
	cPath := writeNavTarget(t, "c.txt", "c-one\nc-two\nc-three\nc-four\n")
	dest := navPosition{Path: cPath, Line: 1, Col: 2}

	a.navigateToLocation(cPath, 1, 2)
	a.FocusEditor()
	if got := navTestPosition(a); got != dest {
		t.Fatalf("jump from diff to file = %+v, want %+v", got, dest)
	}

	altLeft := tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt)
	altRight := tcell.NewEventKey(tcell.KeyRight, "", tcell.ModAlt)
	if res := a.Root.HandleEvent(altLeft); res != ui.EventConsumed {
		t.Fatalf("alt+left from file after diff jump: result = %v, want consumed", res)
	}
	assertNavDiffPosition(t, a, src, "alt+left (actual diff source)")

	if res := a.Root.HandleEvent(altRight); res != ui.EventConsumed {
		t.Fatalf("alt+right: result = %v, want consumed", res)
	}
	if got := navTestPosition(a); got != dest {
		t.Fatalf("alt+right = %+v, want %+v (exact destination)", got, dest)
	}
}

func TestNavigationHistoryDiffToDiffRestoresActualDiffSource(t *testing.T) {
	a, _, _ := setupNavDiffSourceApp(t)
	a.FocusEditor()
	src := navPosition{Path: "file.txt (diff)", Line: 9, Col: 2, Diff: true}
	dest := navPosition{Path: "file.txt (diff)", Line: 5, Col: 3, Diff: true}

	a.NavigateToSearchMatch("file.txt (diff)", 6, 3)
	a.FocusEditor()
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab not active after diff-to-diff selection")
	}
	if got := dv.CursorRow(); got != 5 {
		t.Fatalf("diff cursor row after selection = %d, want 5", got)
	}

	altLeft := tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt)
	altRight := tcell.NewEventKey(tcell.KeyRight, "", tcell.ModAlt)
	if res := a.Root.HandleEvent(altLeft); res != ui.EventConsumed {
		t.Fatalf("alt+left from second diff position: result = %v, want consumed", res)
	}
	assertNavDiffPosition(t, a, src, "alt+left (actual diff source)")

	if res := a.Root.HandleEvent(altRight); res != ui.EventConsumed {
		t.Fatalf("alt+right: result = %v, want consumed", res)
	}
	assertNavDiffPosition(t, a, dest, "alt+right (exact diff destination)")
}

func TestNavigationHistoryDiffForwardTruncationChain(t *testing.T) {
	a, _, _ := setupNavDiffSourceApp(t)
	a.FocusEditor()
	srcA := navPosition{Path: "file.txt (diff)", Line: 9, Col: 2, Diff: true}
	bPath := writeNavTarget(t, "chain-b.txt", "b-one\nb-two\nb-three\n")
	cPath := writeNavTarget(t, "chain-c.txt", "c-one\nc-two\nc-three\nc-four\n")
	posB := navPosition{Path: bPath, Line: 0, Col: 1}
	posC := navPosition{Path: cPath, Line: 2, Col: 1}

	// diff A -> file B
	a.navigateToLocation(bPath, 0, 1)
	a.FocusEditor()
	if got := navTestPosition(a); got != posB {
		t.Fatalf("diff A -> file B = %+v, want %+v", got, posB)
	}
	// Back to A (the actual diff source, not the earlier recorded arrival).
	a.NavigateBack()
	assertNavDiffPosition(t, a, srcA, "back to A")

	// A failed jump adds no entry and keeps the forward continuation (B).
	a.navigateToLocation(t.TempDir(), 0, 0)
	assertNavDiffPosition(t, a, srcA, "after failed jump")
	a.NavigateForward()
	if got := navTestPosition(a); got != posB {
		t.Fatalf("forward after failed jump = %+v, want %+v", got, posB)
	}
	a.NavigateBack()
	assertNavDiffPosition(t, a, srcA, "back to A again")

	// An unchanged-position jump (reselecting A) adds no entry and keeps B.
	a.NavigateToSearchMatch("file.txt (diff)", 10, 2)
	a.FocusEditor()
	assertNavDiffPosition(t, a, srcA, "after unchanged jump")
	a.NavigateForward()
	if got := navTestPosition(a); got != posB {
		t.Fatalf("forward after unchanged jump = %+v, want %+v", got, posB)
	}
	a.NavigateBack()
	assertNavDiffPosition(t, a, srcA, "back to A before C")

	// Successful jump from A to distinct C truncates the forward branch:
	// Forward must not revisit B.
	a.navigateToLocation(cPath, 2, 1)
	a.FocusEditor()
	if got := navTestPosition(a); got != posC {
		t.Fatalf("diff A -> file C = %+v, want %+v", got, posC)
	}
	a.NavigateForward()
	if got := navTestPosition(a); got != posC {
		t.Fatalf("forward after jump to C = %+v, want unchanged %+v (must not revisit B)", got, posC)
	}
	a.NavigateBack()
	assertNavDiffPosition(t, a, srcA, "back to A after C")
}
