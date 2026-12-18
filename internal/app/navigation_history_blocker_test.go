package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/ui"

	"github.com/gdamore/tcell/v3"
)

// Diff search selection from a restorable editor position (item-72 CHECK
// blocker resolution; expectation corrected by the CHECK-confirmed defect
// NAV-72-1/diff-search-history fix in attempt n=2): the selection changes
// the active view (editor tab -> diff tab, whose actual position is the
// current nav position) and records a restorable diff history entry, so Alt+Left
// from the diff restores the immediately preceding editor position and
// Alt+Right restores the diff position.
func TestNavigationHistoryDiffSearchSelectionFromEditor(t *testing.T) {
	a, start, bPath := navDispatchApp(t)
	a.FocusEditor()
	p1 := navPosition{Path: bPath, Line: 2, Col: 3}
	p0 := navPosition{Path: start, Line: 1, Col: 1}
	if got := navTestPosition(a); got != p1 {
		t.Fatalf("setup position = %+v, want %+v", got, p1)
	}
	p0.Group, p1.Group = a.EditorGroup, a.EditorGroup
	if !slices.Equal(a.navHistory, []navPosition{p0, p1}) || a.navIndex != 1 {
		t.Fatalf("setup history = %+v idx %d, want [%+v %+v] idx 1", a.navHistory, a.navIndex, p0, p1)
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
	// Return to the restorable editor position P1 before the selection, so
	// the selection itself is the change under test.
	requireNoError(t, a.EditorGroup.OpenFile(bPath))
	a.EditorGroup.GoToLineCol(3, 4)
	if a.EditorGroup.ActiveDiffWidget() != nil {
		t.Fatal("editor tab did not reactivate before selection")
	}
	p1NoGroup := p1
	p1NoGroup.Group = nil
	p0NoGroup := p0
	p0NoGroup.Group = nil
	if got := navTestPosition(a); got != p1NoGroup {
		t.Fatalf("pre-selection position = %+v, want %+v", got, p1NoGroup)
	}

	a.Search.Input.SetText("needle")
	a.NavigateToSearchMatch("file.txt (diff)", 15, 0)
	if a.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("diff tab not active after search-result selection")
	}
	if got := a.EditorGroup.ActiveFilePath(); got != "file.txt (diff)" {
		t.Fatalf("active path after selection = %q, want the diff tab", got)
	}
	if pos, ok := a.currentNavPosition(); !ok || !pos.Diff || pos.Path != "file.txt (diff)" {
		t.Fatalf("current nav position after selection = %+v ok=%v, want a diff position for the diff tab", pos, ok)
	}
	if len(a.navHistory) != 3 || a.navHistory[0] != p0 || a.navHistory[1] != p1 || a.navIndex != 2 {
		t.Fatalf("history after diff search selection = %+v idx %d, want [%+v %+v <diff entry>] idx 2", a.navHistory, a.navIndex, p0, p1)
	}
	if entry := a.navHistory[2]; entry.Path != "file.txt (diff)" || entry.Line != 14 || !entry.Diff {
		t.Fatalf("recorded diff entry = %+v, want the file.txt (diff) entry at line 14", entry)
	}

	a.FocusEditor()
	altLeft := tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt)
	altRight := tcell.NewEventKey(tcell.KeyRight, "", tcell.ModAlt)
	if res := a.Root.HandleEvent(altLeft); res != ui.EventConsumed {
		t.Fatalf("alt+left from diff: result = %v, want consumed", res)
	}
	if got := navTestPosition(a); got != p1NoGroup {
		t.Fatalf("alt+left from diff = %+v, want %+v (immediately preceding position)", got, p1NoGroup)
	}
	if a.navIndex != 1 || a.EditorGroup.ActiveDiffWidget() != nil {
		t.Fatalf("after alt+left from diff: idx %d dvActive=%v, want idx 1 and editor active", a.navIndex, a.EditorGroup.ActiveDiffWidget() != nil)
	}
	if res := a.Root.HandleEvent(altRight); res != ui.EventConsumed {
		t.Fatalf("alt+right: result = %v, want consumed", res)
	}
	if a.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("alt+right did not restore the diff tab")
	}
	if got := a.EditorGroup.ActiveFilePath(); got != "file.txt (diff)" {
		t.Fatalf("active path after alt+right = %q, want the diff tab", got)
	}
	if a.navIndex != 2 {
		t.Fatalf("after alt+right: idx %d, want 2", a.navIndex)
	}
	if res := a.Root.HandleEvent(altLeft); res != ui.EventConsumed {
		t.Fatalf("second alt+left: result = %v, want consumed", res)
	}
	if got := navTestPosition(a); got != p1NoGroup {
		t.Fatalf("second alt+left = %+v, want %+v", got, p1NoGroup)
	}
	if res := a.Root.HandleEvent(altLeft); res != ui.EventConsumed {
		t.Fatalf("third alt+left: result = %v, want consumed", res)
	}
	if got := navTestPosition(a); got != p0NoGroup {
		t.Fatalf("third alt+left = %+v, want %+v", got, p0NoGroup)
	}
}
