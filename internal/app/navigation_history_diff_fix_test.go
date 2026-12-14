package app

import (
	"fmt"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/ui"

	"github.com/gdamore/tcell/v3"
)

// Regression for CHECK-confirmed defect NAV-72-1/diff-search-history
// (attempt n=2): selecting a search result inside a diff tab from a
// restorable editor position records a restorable navigation position, so
// Alt+Left restores the immediately preceding position and Alt+Right
// restores the diff result position. Authored against the pre-fix candidate
// (must fail there) and not rewritten after the fix.
func TestNavigationHistoryDiffSearchBackForward(t *testing.T) {
	a, start, bPath := navDispatchApp(t)
	a.FocusEditor()
	p1 := navPosition{Path: bPath, Line: 2, Col: 3}
	p0 := navPosition{Path: start, Line: 1, Col: 1}
	if got := navTestPosition(a); got != p1 {
		t.Fatalf("setup position = %+v, want %+v", got, p1)
	}
	p0.Group, p1.Group = a.EditorGroup, a.EditorGroup
	if len(a.navHistory) != 2 || a.navHistory[0] != p0 || a.navHistory[1] != p1 || a.navIndex != 1 {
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
	// the selection itself is the jump under test.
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
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab not active after search-result selection")
	}
	if got := a.EditorGroup.ActiveFilePath(); got != "file.txt (diff)" {
		t.Fatalf("active path after selection = %q, want the diff tab", got)
	}
	if got := dv.CursorRow(); got != 14 {
		t.Fatalf("diff cursor row after selection = %d, want 14", got)
	}
	// The selection must be recorded as a restorable history entry after P1.
	if len(a.navHistory) != 3 || a.navHistory[0] != p0 || a.navHistory[1] != p1 || a.navIndex != 2 {
		t.Fatalf("history after diff search selection = %+v idx %d, want [%+v %+v <diff file.txt (diff) line 14>] idx 2", a.navHistory, a.navIndex, p0, p1)
	}
	diffEntry := a.navHistory[2]
	if diffEntry.Path != "file.txt (diff)" || diffEntry.Line != 14 {
		t.Fatalf("recorded diff entry = %+v, want path %q line 14", diffEntry, "file.txt (diff)")
	}

	altLeft := tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt)
	altRight := tcell.NewEventKey(tcell.KeyRight, "", tcell.ModAlt)
	if res := a.Root.HandleEvent(altLeft); res != ui.EventConsumed {
		t.Fatalf("alt+left from diff: result = %v, want consumed", res)
	}
	if got := navTestPosition(a); got != p1NoGroup {
		t.Fatalf("alt+left from diff = %+v, want %+v (immediately preceding position)", got, p1NoGroup)
	}
	if a.EditorGroup.ActiveDiffWidget() != nil {
		t.Fatal("editor tab not active after alt+left from diff")
	}
	if res := a.Root.HandleEvent(altRight); res != ui.EventConsumed {
		t.Fatalf("alt+right: result = %v, want consumed", res)
	}
	dv = a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab not restored by alt+right")
	}
	if got := a.EditorGroup.ActiveFilePath(); got != "file.txt (diff)" {
		t.Fatalf("active path after alt+right = %q, want the diff tab", got)
	}
	if got := dv.CursorRow(); got != 14 {
		t.Fatalf("diff cursor row after alt+right = %d, want 14 (the search-result position)", got)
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
	if res := a.Root.HandleEvent(altRight); res != ui.EventConsumed {
		t.Fatalf("alt+right again: result = %v, want consumed", res)
	}
	if got := navTestPosition(a); got != p1NoGroup {
		t.Fatalf("alt+right again = %+v, want %+v", got, p1NoGroup)
	}
}
