package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/ui"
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
	a.recordDiffNavigationJump(navPosition{}, false, "x.txt (diff)", 3, true, 4, 2)
	want := []navPosition{
		{Path: "a.txt", Line: 0, Col: 0},
		{Path: "x.txt (diff)", Line: 3, Col: 2, Diff: true, Right: true, SrcLine: 4},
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

func TestNavigationHistoryDiffRestoresBySourceLine(t *testing.T) {
	a, _, bPath := navDispatchApp(t)
	a.FocusEditor()
	oldLines := make([]string, 100)
	newLines := make([]string, 100)
	for i := range oldLines {
		oldLines[i] = fmt.Sprintf("line-%03d", i+1)
		newLines[i] = oldLines[i]
	}
	newLines[79] = "changed eighty"
	var sb strings.Builder
	sb.WriteString("--- a/file.txt\n+++ b/file.txt\n@@ -77,7 +77,7 @@\n")
	for i := 76; i < 79; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	sb.WriteString("-" + oldLines[79] + "\n+" + newLines[79] + "\n")
	for i := 80; i < 83; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	fd := diff.Parse(sb.String())
	a.EditorGroup.OpenDiff("file.txt", fd, oldLines, newLines, true)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab did not activate")
	}
	dv.ScrollToLineOnSide(79, true)
	placeDiffCursorCol(dv, 0)
	if pos, ok := a.currentNavPosition(); !ok || !pos.Diff || pos.Line != 79 || pos.SrcLine != 80 || !pos.Right {
		t.Fatalf("recorded position = %+v ok=%v, want full-context row 79 at source line 80", pos, ok)
	}

	a.navigateToLocation(bPath, 1, 1)
	dv.SetContextMode(ui.DiffContextChangesOnly)
	a.NavigateBack()
	pos, ok := a.currentNavPosition()
	if !ok || !pos.Diff || pos.SrcLine != 80 || !pos.Right {
		t.Fatalf("restored position = %+v ok=%v, want source line 80 on the right side", pos, ok)
	}
	if pos.Line >= 79 {
		t.Fatalf("restored row = %d, want the compact-projection row for source line 80", pos.Line)
	}
}

func TestNavigationHistorySkipsUnopenableFileEntry(t *testing.T) {
	a, start, bPath := navDispatchApp(t)
	a.FocusEditor()
	bPos := navPosition{Path: bPath, Line: 2, Col: 3}
	xPath := writeNavTarget(t, "x.txt", "x1\nx2\n")
	a.navigateToLocation(xPath, 1, 1)
	a.navigateToLocation(bPath, 2, 3)
	if got := navTestPosition(a); got != bPos {
		t.Fatalf("setup position = %+v, want %+v", got, bPos)
	}
	if err := os.Remove(xPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(xPath, 0o755); err != nil {
		t.Fatal(err)
	}

	a.NavigateBack()
	if got := navTestPosition(a); got != bPos {
		t.Fatalf("back over unopenable entry = %+v, want %+v", got, bPos)
	}
	for _, e := range a.navHistory {
		if e.Path == xPath {
			t.Fatalf("unopenable entry still in history %+v", a.navHistory)
		}
	}
	a.NavigateBack()
	if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
		t.Fatalf("second back = %+v, want %+v", got, want)
	}
}

func TestNavigationHistoryDiffRestoresHiddenSourceLine(t *testing.T) {
	a, _, bPath := navDispatchApp(t)
	a.FocusEditor()
	oldLines := make([]string, 100)
	newLines := make([]string, 100)
	for i := range oldLines {
		oldLines[i] = fmt.Sprintf("line-%03d", i+1)
		newLines[i] = oldLines[i]
	}
	newLines[79] = "changed eighty"
	var sb strings.Builder
	sb.WriteString("--- a/file.txt\n+++ b/file.txt\n@@ -77,7 +77,7 @@\n")
	for i := 76; i < 79; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	sb.WriteString("-" + oldLines[79] + "\n+" + newLines[79] + "\n")
	for i := 80; i < 83; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	a.EditorGroup.OpenDiff("file.txt", diff.Parse(sb.String()), oldLines, newLines, true)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab did not activate")
	}
	// Source line 40 is an unchanged line far above the hunk: visible in
	// full context, hidden inside the collapsed prefix in changes-only.
	dv.ScrollToLineOnSide(39, true)
	placeDiffCursorCol(dv, 0)
	if pos, ok := a.currentNavPosition(); !ok || pos.SrcLine != 40 {
		t.Fatalf("recorded position = %+v ok=%v, want source line 40", pos, ok)
	}

	a.navigateToLocation(bPath, 1, 1)
	dv.SetContextMode(ui.DiffContextChangesOnly)
	recomputes := 0
	dv.OnRecompute = func() { recomputes++ }
	a.NavigateBack()
	pos, ok := a.currentNavPosition()
	if !ok || !pos.Diff || pos.SrcLine != 40 || !pos.Right {
		t.Fatalf("restored position = %+v ok=%v, want hidden source line 40 revealed on the right side", pos, ok)
	}
	if recomputes == 0 {
		t.Fatal("expanding the gap to restore the hidden line did not notify the find bar (OnRecompute)")
	}
}

// TestNavigationHistoryDiffRestoresAfterAsyncFetch: when restoring a
// hidden source line needs the diff's file contents fetched first, the
// Back step is deferred (not committed against the fallback row) and
// completes once the fetch lands.
func TestNavigationHistoryDiffRestoresAfterAsyncFetch(t *testing.T) {
	a, _, bPath := navDispatchApp(t)
	a.FocusEditor()
	oldLines := make([]string, 100)
	newLines := make([]string, 100)
	for i := range oldLines {
		oldLines[i] = fmt.Sprintf("line-%03d", i+1)
		newLines[i] = oldLines[i]
	}
	newLines[79] = "changed eighty"
	var sb strings.Builder
	sb.WriteString("--- a/file.txt\n+++ b/file.txt\n@@ -77,7 +77,7 @@\n")
	for i := 76; i < 79; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	sb.WriteString("-" + oldLines[79] + "\n+" + newLines[79] + "\n")
	for i := 80; i < 83; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	a.EditorGroup.OpenDiff("file.txt", diff.Parse(sb.String()), oldLines, newLines, true)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab did not activate")
	}
	dv.ScrollToLineOnSide(39, true)
	placeDiffCursorCol(dv, 0)

	a.navigateToLocation(bPath, 1, 1)
	// Reopen the same diff tab with a fresh widget that has no loaded
	// contents, as after a restart or a content refetch.
	a.EditorGroup.OpenDiff("file.txt", diff.Parse(sb.String()), nil, nil, false)
	dv = a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("reopened diff tab did not activate")
	}
	dv.SetContextMode(ui.DiffContextChangesOnly)
	fetched := false
	dv.OnFetchExtended = func(*ui.DiffEditorWidget) { fetched = true }

	a.NavigateBack()
	if !fetched {
		t.Fatal("restoring the hidden line did not start the context fetch")
	}
	if a.pendingNav == nil || a.pendingNav.dir != -1 || a.pendingNav.widget != dv {
		t.Fatalf("pendingNav = %+v, want deferred -1 step bound to the fetched widget", a.pendingNav)
	}

	a.applyDiffContent(&DiffContentResult{Widget: dv, OldLines: oldLines, NewLines: newLines})
	pos, ok := a.currentNavPosition()
	if !ok || !pos.Diff || pos.SrcLine != 40 || !pos.Right {
		t.Fatalf("restored position = %+v ok=%v, want source line 40 on the right side after fetch", pos, ok)
	}
	if a.pendingNav != nil {
		t.Fatalf("pendingNav = %+v after completed step, want nil", a.pendingNav)
	}
}

// TestNavigationHistoryOppositeStepRestoresSourceWhileDiffLoading: pressing
// Forward while a Back step is deferred on a loading diff restores the
// source position instead of computing from the uncommitted navIndex
// (which still sits at the source and would fall off the history end),
// and the later fetch completion does not jump back into the diff.
func TestNavigationHistoryOppositeStepRestoresSourceWhileDiffLoading(t *testing.T) {
	a, _, bPath := navDispatchApp(t)
	a.FocusEditor()
	oldLines := make([]string, 100)
	newLines := make([]string, 100)
	for i := range oldLines {
		oldLines[i] = fmt.Sprintf("line-%03d", i+1)
		newLines[i] = oldLines[i]
	}
	newLines[79] = "changed eighty"
	var sb strings.Builder
	sb.WriteString("--- a/file.txt\n+++ b/file.txt\n@@ -77,7 +77,7 @@\n")
	for i := 76; i < 79; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	sb.WriteString("-" + oldLines[79] + "\n+" + newLines[79] + "\n")
	for i := 80; i < 83; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	a.EditorGroup.OpenDiff("file.txt", diff.Parse(sb.String()), oldLines, newLines, true)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab did not activate")
	}
	dv.ScrollToLineOnSide(39, true)
	placeDiffCursorCol(dv, 0)

	a.navigateToLocation(bPath, 1, 1)
	a.EditorGroup.OpenDiff("file.txt", diff.Parse(sb.String()), nil, nil, false)
	dv = a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("reopened diff tab did not activate")
	}
	dv.SetContextMode(ui.DiffContextChangesOnly)
	dv.OnFetchExtended = func(*ui.DiffEditorWidget) {}

	a.NavigateBack()
	if a.pendingNav == nil || a.pendingNav.dir != -1 || a.pendingNav.widget != dv {
		t.Fatalf("pendingNav = %+v, want deferred -1 step bound to the fetched widget", a.pendingNav)
	}

	a.NavigateForward()
	if a.pendingNav != nil {
		t.Fatalf("pendingNav = %+v after opposite step, want nil", a.pendingNav)
	}
	pos, ok := a.currentNavPosition()
	if !ok || pos.Diff || pos.Path != bPath {
		t.Fatalf("position after opposite step = %+v ok=%v, want restored source %s", pos, ok, bPath)
	}

	a.applyDiffContent(&DiffContentResult{Widget: dv, OldLines: oldLines, NewLines: newLines})
	pos, ok = a.currentNavPosition()
	if !ok || pos.Diff || pos.Path != bPath {
		t.Fatalf("position after fetch completion = %+v ok=%v, want still at restored source %s", pos, ok, bPath)
	}
}

func TestNavigationHistoryForwardFromAnotherTabWhileDiffLoads(t *testing.T) {
	a, source, destination := navDispatchApp(t)
	a.EditorGroup.OpenDiff("loading.txt", diff.FileDiff{}, nil, nil, false)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab did not activate")
	}
	dv.Loading = true
	diffPath := a.EditorGroup.ActiveFilePath()
	requireNoError(t, a.EditorGroup.OpenFile(source))
	a.navHistory = []navPosition{{Path: diffPath, Diff: true}, {Path: source}, {Path: destination}}
	a.navIndex = 1
	a.pendingNav = &pendingNavStep{dir: -1, widget: dv, targetIdx: 0}

	a.NavigateForward()
	if a.navIndex != 2 || a.EditorGroup.ActiveFilePath() != destination {
		t.Fatalf("Forward landed at history index %d in %q, want %q", a.navIndex, a.EditorGroup.ActiveFilePath(), destination)
	}
}

// TestNavigationHistoryDiffSearchAfterGapExpansion: searching after a
// gap was expanded indexes the same unexpanded projection navigation
// resolves through, so the selected hit lands on its own source line.
func TestNavigationHistoryDiffSearchAfterGapExpansion(t *testing.T) {
	a, _, _ := navDispatchApp(t)
	a.FocusEditor()
	oldLines := make([]string, 100)
	newLines := make([]string, 100)
	for i := range oldLines {
		oldLines[i] = fmt.Sprintf("line-%03d", i+1)
		newLines[i] = oldLines[i]
	}
	newLines[79] = "changed eighty"
	var sb strings.Builder
	sb.WriteString("--- a/file.txt\n+++ b/file.txt\n@@ -77,7 +77,7 @@\n")
	for i := 76; i < 79; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	sb.WriteString("-" + oldLines[79] + "\n+" + newLines[79] + "\n")
	for i := 80; i < 83; i++ {
		sb.WriteString(" " + oldLines[i] + "\n")
	}
	a.EditorGroup.OpenDiff("file.txt", diff.Parse(sb.String()), oldLines, newLines, true)
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("diff tab did not activate")
	}
	dv.SetContextMode(ui.DiffContextChangesOnly)
	if _, ok := dv.ScrollToSourceLine(40, true); !ok {
		t.Fatal("expanding the prefix gap to line 40 failed")
	}

	var source *ui.DiffSearchSource
	for i, src := range a.DiffSearchSources() {
		if src.TabName == "file.txt (diff)" {
			source = &a.DiffSearchSources()[i]
			break
		}
	}
	if source == nil {
		t.Fatal("no diff search source for file.txt (diff)")
	}
	matches, err := ui.FindInLines(source.Lines, "changed eighty", ui.SearchOptions{})
	if err != nil || len(matches) != 1 {
		t.Fatalf("search matches = %+v err=%v, want one hit", matches, err)
	}
	a.FocusEditor()
	a.NavigateToSearchMatch("file.txt (diff)", matches[0].Line+1, matches[0].Col)
	pos, ok := a.currentNavPosition()
	if !ok || !pos.Diff || pos.SrcLine != 80 {
		t.Fatalf("landed position = %+v ok=%v, want the changed line at source line 80", pos, ok)
	}
}
