package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/app"
	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/git"
	"github.com/gdamore/tcell/v3"
)

func TestOpenChangesEditsInlineDiff(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	path := filepath.Join(h.dir, "code.txt")
	requireNoError(t, os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0644))
	initializeHarnessRepository(t, h.dir)
	h.app.Repository.RefreshNow(app.RepositoryWorktree)
	requireNoError(t, os.WriteFile(path, []byte("one\nTWO\nthree\n"), 0644))

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "code.txt", Status: "M"}), false)
	h.redraw()

	if h.app.EditorGroup.ActiveDiffWidget() != nil {
		t.Fatal("working-tree change opened the read-only diff view")
	}
	if !h.app.EditorGroup.IsInlineDiffActive() {
		t.Fatal("inline diff not active")
	}
	h.assertContains("code.txt (diff)")
	h.assertContains("two")
	h.assertContains("TWO")

	h.app.EditorGroup.GoToLine(3)
	h.exec("editor.focus")
	h.pressKey(tcell.KeyEnd, tcell.ModNone)
	h.pressRune('!')
	h.flushOnChange()
	h.app.RequestGitGutterForActiveFile()
	h.redraw()

	screen := h.screenText()
	if !strings.Contains(screen, "three!") {
		t.Fatalf("edit not rendered:\n%s", screen)
	}
	if strings.Count(screen, "three") != 2 {
		t.Fatalf("expected the old line as a deleted row above the edit:\n%s", screen)
	}
	if got := h.app.EditorGroup.ActiveBuffer().Lines[2]; got != "three!" {
		t.Fatalf("buffer line 3 = %q", got)
	}

	h.exec("file.save")
	data, _ := os.ReadFile(path)
	if string(data) != "one\nTWO\nthree!\n" {
		t.Fatalf("saved content = %q", data)
	}

	h.exec("editor.toggleDiff")
	h.redraw()
	if h.app.EditorGroup.IsInlineDiffActive() {
		t.Fatal("toggle did not leave inline diff")
	}
	if strings.Contains(h.screenText(), "two") {
		t.Fatal("deleted row still shown after leaving inline diff")
	}
}

func TestChangesOpenFileLeavesInlineDiffAndPreservesEdits(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	path := filepath.Join(h.dir, "code.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initializeHarnessRepository(t, h.dir)
	if err := os.WriteFile(path, []byte("one\nTWO\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.app.RefreshChanges()
	h.exec("sidebar.changes")
	fileRow := -1
	for y, row := range strings.Split(h.screenText(), "\n") {
		if strings.Contains(row, "code.txt") {
			fileRow = y
			break
		}
	}
	if fileRow < 0 {
		t.Fatal("changed file missing from panel")
	}
	h.click(10, fileRow)
	h.exec("changes.openDiff")
	if !h.app.EditorGroup.IsInlineDiffActive() {
		t.Fatal("inline diff not active")
	}
	h.app.EditorGroup.GoToLine(3)
	h.exec("editor.focus")
	h.pressKey(tcell.KeyEnd, tcell.ModNone)
	h.pressRune('!')
	buf := h.app.EditorGroup.ActiveBuffer()
	line, col := h.app.EditorGroup.ActiveCursor()
	tabCount := len(h.app.EditorGroup.TabBar.Tabs)

	h.rightClick(10, fileRow)
	menu := focusedContextMenu(t, h)
	for i, item := range menu.Items {
		if item.Command == "changes.openFile" {
			menu.Selected = i
			break
		}
	}
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	if h.app.EditorGroup.IsInlineDiffActive() {
		t.Fatal("Open File left the tab in diff mode")
	}
	if h.app.EditorGroup.ActiveBuffer() != buf || buf.Lines[2] != "three!" || !buf.Dirty {
		t.Fatal("Open File lost the edited buffer")
	}
	if gotLine, gotCol := h.app.EditorGroup.ActiveCursor(); gotLine != line || gotCol != col {
		t.Fatalf("cursor = %d:%d, want %d:%d", gotLine, gotCol, line, col)
	}
	if len(h.app.EditorGroup.TabBar.Tabs) != tabCount {
		t.Fatal("Open File created another tab")
	}
	h.assertNotContains("code.txt (diff)")
	h.assertNotContains("two")
	h.exec("editor.undo")
	if buf.Lines[2] != "three" {
		t.Fatal("Open File lost undo history")
	}
}

func TestSplitInlineDiffScrollsInStep(t *testing.T) {
	h := newTestHarness(t, 120, 20)
	defer h.stop()
	path := filepath.Join(h.dir, "long.txt")
	var old, cur []string
	for i := 1; i <= 100; i++ {
		line := fmt.Sprintf("line %03d", i)
		old = append(old, line)
		switch i {
		case 10:
			cur = append(cur, "changed 010")
		case 20:
			cur = append(cur, line, "added a", "added b", "added c")
		case 30:
		default:
			cur = append(cur, line)
		}
	}
	requireNoError(t, os.WriteFile(path, []byte(strings.Join(old, "\n")+"\n"), 0644))
	initializeHarnessRepository(t, h.dir)
	requireNoError(t, os.WriteFile(path, []byte(strings.Join(cur, "\n")+"\n"), 0644))

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "long.txt", Status: "M"}), false)
	h.exec("diff.splitView")
	h.app.EditorGroup.GoToLine(80)
	h.redraw()

	aligned := 0
	for y := 0; y < 20; y++ {
		row := h.screenRow(y)
		idx := strings.Index(row, "line ")
		if idx < 0 {
			continue
		}
		label := row[idx : idx+len("line 000")]
		if strings.Count(row, label) != 2 {
			t.Fatalf("row %d not aligned across panes: %q", y, row)
		}
		aligned++
	}
	if aligned == 0 {
		t.Fatalf("no context rows visible after scrolling:\n%s", h.screenText())
	}
	h.assertContains("line 078")
}

func TestSplitInlineDiffWrapsInStepAndCopiesFromHead(t *testing.T) {
	clipboard.DisableSystem()
	h := newTestHarness(t, 100, 20)
	defer h.stop()
	path := filepath.Join(h.dir, "wrap.txt")
	requireNoError(t, os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0644))
	initializeHarnessRepository(t, h.dir)
	requireNoError(t, os.WriteFile(path, []byte("alpha\nbeta "+strings.Repeat("wrapped ", 12)+"\ngamma\n"), 0644))

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "wrap.txt", Status: "M"}), false)
	h.exec("diff.splitView")
	if !h.app.Settings.Editor.WordWrap {
		h.exec("options.toggleWordWrap")
	}
	h.redraw()

	gammaRows := 0
	for y := 0; y < 20; y++ {
		if strings.Count(h.screenRow(y), "gamma") == 2 {
			gammaRows++
		}
	}
	if gammaRows != 1 {
		t.Fatalf("wrapped split rows are not aligned:\n%s", h.screenText())
	}

	alphaY := -1
	for y := 0; y < 20; y++ {
		if strings.Contains(h.screenRow(y), "alpha") {
			alphaY = y
			break
		}
	}
	x := strings.Index(h.screenRow(alphaY), "alpha")
	x = len([]rune(h.screenRow(alphaY)[:x]))
	h.click(x+1, alphaY)
	h.click(x+1, alphaY)
	h.exec("editor.copy")
	if got := clipboard.Get(); got != "alpha" {
		t.Fatalf("copy from HEAD pane = %q", got)
	}
}

func TestInlineDiffSuspendsFoldsAndRestoresThem(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	path := filepath.Join(h.dir, "fold.txt")
	content := "top\nblock:\n    inner one\n    inner two\nend\n"
	requireNoError(t, os.WriteFile(path, []byte(content), 0644))
	initializeHarnessRepository(t, h.dir)
	requireNoError(t, os.WriteFile(path, []byte(strings.Replace(content, "top", "TOP", 1)), 0644))

	h.openFile(path)
	h.app.EditorGroup.GoToLine(2)
	h.exec("fold.toggle")
	h.redraw()
	if strings.Contains(h.screenText(), "inner one") {
		t.Fatal("fold did not collapse before opening the diff")
	}

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "fold.txt", Status: "M"}), false)
	h.redraw()
	h.assertContains("inner one")
	h.exec("fold.collapseAll")
	h.redraw()
	h.assertContains("inner one")

	h.exec("editor.toggleDiff")
	h.redraw()
	if strings.Contains(h.screenText(), "inner one") {
		t.Fatal("file folds not restored after leaving the diff")
	}
}

func TestInlineDiffGapRowExpands(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	path := filepath.Join(h.dir, "gaps.txt")
	var old []string
	for i := 1; i <= 40; i++ {
		old = append(old, fmt.Sprintf("row %02d", i))
	}
	cur := append([]string(nil), old...)
	cur[19] = "row 20 edited"
	requireNoError(t, os.WriteFile(path, []byte(strings.Join(old, "\n")+"\n"), 0644))
	initializeHarnessRepository(t, h.dir)
	requireNoError(t, os.WriteFile(path, []byte(strings.Join(cur, "\n")+"\n"), 0644))

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "gaps.txt", Status: "M"}), false)
	h.redraw()
	h.assertContains("⋯ 16 lines ⋯")
	if strings.Contains(h.screenText(), "row 05") {
		t.Fatalf("unchanged rows not collapsed:\n%s", h.screenText())
	}
	for y := 0; y < 30; y++ {
		row := h.screenRow(y)
		if i := strings.Index(row, "⋯ 16 lines ⋯"); i >= 0 {
			h.click(len([]rune(row[:i]))+2, y)
			break
		}
	}
	h.redraw()
	h.assertContains("row 05")
	if strings.Contains(h.screenText(), "⋯ 16 lines ⋯") {
		t.Fatalf("gap still shown after click:\n%s", h.screenText())
	}
}

func TestOpenChangesFocusFollowsFocusOnOpen(t *testing.T) {
	for _, focusOnOpen := range []bool{false, true} {
		h := newTestHarness(t, 100, 30)
		path := filepath.Join(h.dir, "focus.txt")
		requireNoError(t, os.WriteFile(path, []byte("one\ntwo\n"), 0644))
		initializeHarnessRepository(t, h.dir)
		requireNoError(t, os.WriteFile(path, []byte("one\nTWO\n"), 0644))
		h.app.Settings.Editor.FocusOnOpen = focusOnOpen
		h.app.FocusSidebar()
		before := h.app.Root.Focused

		h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "focus.txt", Status: "M"}), false)
		h.redraw()
		if !h.app.EditorGroup.IsInlineDiffActive() {
			t.Fatal("inline diff not active")
		}
		focusedEditor := h.app.Root.Focused == h.app.EditorGroup
		if focusOnOpen && !focusedEditor {
			t.Fatal("focusOnOpen did not focus the editable diff")
		}
		if !focusOnOpen && h.app.Root.Focused != before {
			t.Fatal("opening changes moved focus although focusOnOpen is off")
		}
		if focusOnOpen {
			h.pressRune('!')
			if got := h.app.EditorGroup.ActiveBuffer().Lines[0]; !strings.Contains(got, "!") {
				t.Fatalf("typing after open did not reach the diff buffer: %q", got)
			}
		}
		h.stop()
	}
}

func TestInlineDiffFindSurvivesRecompute(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	path := filepath.Join(h.dir, "code.txt")
	requireNoError(t, os.WriteFile(path, []byte("foo\nbar\n"), 0644))
	initializeHarnessRepository(t, h.dir)
	h.app.Repository.RefreshNow(app.RepositoryWorktree)
	requireNoError(t, os.WriteFile(path, []byte("foo\nbar\nbaz\n"), 0644))

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "code.txt", Status: "M"}), false)
	h.redraw()
	h.exec("editor.focus")
	h.app.OpenFind()
	h.redraw()
	for _, r := range "ba" {
		h.pressRune(r)
	}
	h.assertContains(" 1/3")

	h.app.EditorGroup.Editor.ExecCommand(&undo.InsertLineCommand{Idx: 3, Text: "bat"})
	h.flushOnChange()
	h.app.RequestGitGutterForActiveFile()
	h.redraw()

	h.assertContains(" 1/4")
	if dv := h.app.EditorGroup.ActiveInlineDiff(); dv == nil || len(dv.SearchMatchesRight) != 3 {
		t.Fatal("recomputed diff lost its search highlights")
	}
}

func openSplitDiffWithHeadFocused(t *testing.T, h *testHarness, beforeHead func()) {
	t.Helper()
	path := filepath.Join(h.dir, "keys.txt")
	requireNoError(t, os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0644))
	initializeHarnessRepository(t, h.dir)
	requireNoError(t, os.WriteFile(path, []byte("alpha\nBETA\ngamma\n"), 0644))

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "keys.txt", Status: "M"}), false)
	h.exec("diff.splitView")
	h.app.Root.SetFocus(h.app.EditorGroup)
	h.redraw()
	if beforeHead != nil {
		beforeHead()
	}
	for y := 0; y < 30; y++ {
		row := h.screenRow(y)
		if i := strings.Index(row, "alpha"); i >= 0 {
			h.click(len([]rune(row[:i]))+1, y)
			dv := h.app.EditorGroup.ActiveInlineDiff()
			if dv == nil || dv.KeyPane() == h.app.EditorGroup.Editor {
				t.Fatal("fixture: clicking the HEAD pane should give it the keys")
			}
			return
		}
	}
	t.Fatalf("HEAD pane text not on screen:\n%s", h.screenText())
}

func TestGlobalShortcutsWorkFromTheDiffHeadPane(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	openSplitDiffWithHeadFocused(t, h, nil)

	h.pressKey(tcell.KeyCtrlP, tcell.ModCtrl)
	if !h.app.Root.HasOverlay() {
		t.Fatal("ctrl+p from the HEAD pane did not open the command palette")
	}
	h.pressKey(tcell.KeyEscape, tcell.ModNone)

	before := h.app.Root.Focused
	h.pressKey(tcell.KeyF6, tcell.ModNone)
	if h.app.Root.Focused == before {
		t.Fatal("f6 from the HEAD pane did not move focus to the next group")
	}
}

func TestDiffHeadPaneKeysDoNotEditTheFile(t *testing.T) {
	clipboard.DisableSystem()
	clipboard.Set("pasted")
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	openSplitDiffWithHeadFocused(t, h, func() { h.pressRune('!') })
	want := strings.Join(h.app.EditorGroup.ActiveBuffer().Lines, "\n")
	if !strings.Contains(want, "!") {
		t.Fatalf("fixture: typing in the file side should edit it, got %q", want)
	}

	h.pressRune('x')
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	h.pressKey(tcell.KeyBackspace2, tcell.ModNone)
	h.pressKey(tcell.KeyCtrlZ, tcell.ModCtrl)
	h.pressKey(tcell.KeyCtrlV, tcell.ModCtrl)
	h.pressKey(tcell.KeyCtrlK, tcell.ModCtrl)
	h.pressRune('k')
	h.exec("editor.joinLines")
	if got := strings.Join(h.app.EditorGroup.ActiveBuffer().Lines, "\n"); got != want {
		t.Fatalf("keys pressed in the read-only HEAD pane edited the file:\n%q\nwant\n%q", got, want)
	}

	h.pressKey(tcell.KeyCtrlC, tcell.ModCtrl)
	if got := clipboard.Get(); got != "alpha\n" {
		t.Fatalf("ctrl+c in the HEAD pane copied %q, want the HEAD line", got)
	}

	h.app.EditorGroup.Editor.ExecCommand(&undo.InsertLineCommand{Idx: 0, Text: "lsp"})
	if got := h.app.EditorGroup.ActiveBuffer().Lines[0]; got != "lsp" {
		t.Fatalf("an edit not made from the HEAD pane's keys was refused, first line %q", got)
	}
}

func TestReadOnlyTabKeepsMultiCursorSelection(t *testing.T) {
	h := newTestHarness(t, 80, 30)
	defer h.stop()
	h.app.EditorGroup.OpenBufferReadOnly("readonly", "", []string{"foo bar", "foo baz"})
	h.app.Root.SetFocus(h.app.EditorGroup)
	h.redraw()

	h.pressKey(tcell.KeyCtrlD, tcell.ModCtrl)
	h.pressKey(tcell.KeyCtrlD, tcell.ModCtrl)
	if n := h.app.EditorGroup.MultiCursorCount(); n != 2 {
		t.Fatalf("ctrl+d in a read-only tab gave %d cursors, want 2", n)
	}
	h.pressRune('x')
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	h.pressKey(tcell.KeyBackspace2, tcell.ModNone)
	want := []string{"foo bar", "foo baz"}
	if got := h.app.EditorGroup.Editor.Buf.Lines; !slices.Equal(got, want) {
		t.Fatalf("typing with multiple cursors edited a read-only tab: %q", got)
	}
}

func TestInlineDiffWrapDownSkipsDeletedRows(t *testing.T) {
	h := newTestHarness(t, 100, 20)
	defer h.stop()
	path := filepath.Join(h.dir, "wrapmove.txt")
	requireNoError(t, os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0644))
	initializeHarnessRepository(t, h.dir)
	long := "beta " + strings.Repeat("wrapped ", 20)
	requireNoError(t, os.WriteFile(path, []byte("alpha\n"+long+"\ngamma\n"), 0644))

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "wrapmove.txt", Status: "M"}), false)
	h.exec("diff.unifiedView")
	editor := h.app.EditorGroup.Editor
	if !editor.WordWrap {
		h.exec("diff.toggleWrap")
	}
	h.app.EditorGroup.GoToLine(1)
	h.exec("editor.focus")
	h.redraw()
	if !editor.WordWrap {
		t.Fatal("diff did not wrap")
	}

	alphaY := editor.CursorY
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.redraw()
	if editor.Cursor.Line != 1 || editor.Cursor.Col != 0 {
		t.Fatalf("Down from alpha moved to (%d,%d), want (1,0)", editor.Cursor.Line, editor.Cursor.Col)
	}
	if editor.CursorY <= alphaY+1 {
		t.Fatalf("cursor on screen row %d, want it past the deleted row below alpha at %d:\n%s", editor.CursorY, alphaY, h.screenText())
	}
	if row := h.screenRow(editor.CursorY); !strings.Contains(row, "beta wrapped") {
		t.Fatalf("cursor row %q is not the edited line", row)
	}

	for editor.Cursor.Line == 1 {
		y := editor.CursorY
		h.pressKey(tcell.KeyDown, tcell.ModNone)
		h.redraw()
		if editor.Cursor.Line == 1 && editor.CursorY != y+1 {
			t.Fatalf("Down inside the wrapped line moved from row %d to %d", y, editor.CursorY)
		}
	}
	if editor.Cursor.Line != 2 {
		t.Fatalf("Down past the wrapped line moved to line %d, want 2", editor.Cursor.Line)
	}

	h.pressKey(tcell.KeyUp, tcell.ModNone)
	h.pressKey(tcell.KeyUp, tcell.ModNone)
	h.redraw()
	if editor.Cursor.Line != 1 || editor.Cursor.Col == 0 {
		t.Fatalf("Up twice from gamma moved to (%d,%d), want a wrapped row of line 1", editor.Cursor.Line, editor.Cursor.Col)
	}
}
