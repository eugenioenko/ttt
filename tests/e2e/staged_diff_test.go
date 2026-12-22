package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/git"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func harnessGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// setupPartiallyStagedFile commits a 30-line file, stages a change to line 3
// and leaves an unstaged change to line 25.
func setupPartiallyStagedFile(t *testing.T, h *testHarness) string {
	t.Helper()
	path := filepath.Join(h.dir, "staged.txt")
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("row %02d", i))
	}
	write := func() {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write()
	initializeHarnessRepository(t, h.dir)
	lines[2] = "STAGED 03"
	write()
	harnessGit(t, h.dir, "add", "staged.txt")
	lines[24] = "UNSTAGED 25"
	write()
	h.app.RefreshChanges()
	return path
}

func openFullFileDiff(h *testHarness) {
	if d := h.app.EditorGroup.ActiveDiffWidget(); d != nil {
		d.SetContextMode(ui.DiffContextFullFile)
	}
	h.redraw()
}

func TestUnstagedEntryDiffsIndexAgainstWorkingTree(t *testing.T) {
	h := newTestHarness(t, 100, 45)
	defer h.stop()
	path := setupPartiallyStagedFile(t, h)

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "staged.txt", Status: "M"}), false)
	d := h.app.EditorGroup.ActiveInlineDiff()
	if d == nil || !d.Editable() {
		t.Fatal("unstaged entry did not open an editable diff")
	}
	d.SetContextMode(ui.DiffContextFullFile)
	h.redraw()

	h.assertContains("staged.txt (diff)")
	h.assertContains("STAGED 03")
	h.assertContains("UNSTAGED 25")
	h.assertContains("row 25")
	if strings.Contains(h.screenText(), "row 03") {
		t.Fatalf("staged change shown in the unstaged diff:\n%s", h.screenText())
	}

	h.app.EditorGroup.GoToLine(1)
	h.exec("editor.focus")
	h.pressRune('X')
	if got := h.app.EditorGroup.ActiveBuffer().Lines[0]; got != "Xrow 01" {
		t.Fatalf("edit did not reach the buffer: %q", got)
	}
	data, _ := os.ReadFile(path)
	if strings.HasPrefix(string(data), "X") {
		t.Fatal("edit saved without a save command")
	}
}

func TestStagedEntryDiffsHeadAgainstIndex(t *testing.T) {
	h := newTestHarness(t, 100, 45)
	defer h.stop()
	setupPartiallyStagedFile(t, h)

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "staged.txt", Status: "M", Staged: true}), false)
	if h.app.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("staged entry did not open a diff")
	}
	h.redraw()
	h.assertContains("staged.txt (staged)")
	h.assertContains("row 03")
	h.assertContains("STAGED 03")
	h.assertNotContains("UNSTAGED")

	openFullFileDiff(h)
	h.assertContains("row 25")
	h.assertNotContains("UNSTAGED")
}

func TestStagedChangesWithoutLineEditsOpenADiff(t *testing.T) {
	h := newTestHarness(t, 100, 45)
	defer h.stop()
	if err := os.WriteFile(filepath.Join(h.dir, "old.txt"), []byte("kept line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initializeHarnessRepository(t, h.dir)
	harnessGit(t, h.dir, "mv", "old.txt", "new.txt")
	if err := os.WriteFile(filepath.Join(h.dir, "empty.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	harnessGit(t, h.dir, "add", "empty.txt")

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "new.txt", OldPath: "old.txt", Status: "R", Staged: true}), false)
	if h.app.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("staged rename without line edits did not open a diff")
	}
	h.redraw()
	h.assertContains("new.txt (staged)")
	h.assertContains("kept line")

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "empty.txt", Status: "A", Staged: true}), false)
	if h.app.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("staged empty file did not open a diff")
	}
	h.redraw()
	h.assertContains("empty.txt (staged)")
}

func TestStagedEntryDiffsHeadAgainstIndexReadOnly(t *testing.T) {
	h := newTestHarness(t, 100, 45)
	defer h.stop()
	setupPartiallyStagedFile(t, h)

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "staged.txt", Status: "M"}), false)
	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "staged.txt", Status: "M", Staged: true}), false)
	d := h.app.EditorGroup.ActiveDiffWidget()
	if d == nil || d.Editable() {
		t.Fatal("staged entry did not open a read-only diff")
	}
	d.SetContextMode(ui.DiffContextFullFile)
	h.redraw()

	h.assertContains("staged.txt (staged)")
	h.assertContains("staged.txt (diff)")
	h.assertContains("row 03")
	h.assertContains("STAGED 03")
	h.assertContains("row 25")
	if strings.Contains(h.screenText(), "UNSTAGED") {
		t.Fatalf("unstaged change shown in the staged diff:\n%s", h.screenText())
	}
}

func TestStagingUpdatesOpenUnstagedDiff(t *testing.T) {
	h := newTestHarness(t, 100, 45)
	defer h.stop()
	setupPartiallyStagedFile(t, h)

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "staged.txt", Status: "M"}), false)
	h.app.EditorGroup.ActiveInlineDiff().SetContextMode(ui.DiffContextFullFile)
	h.redraw()
	h.assertContains("row 25")

	harnessGit(t, h.dir, "add", "staged.txt")
	h.app.RefreshChanges()
	h.redraw()

	h.assertContains("UNSTAGED 25")
	if strings.Contains(h.screenText(), "row 25") {
		t.Fatalf("staged line still diffed against the old index:\n%s", h.screenText())
	}
}

func createMergeConflict(t *testing.T, h *testHarness) string {
	t.Helper()
	return createMergeConflictWithContents(t, h, "base\n", "mine\n", "other\n")
}

func createMergeConflictWithContents(t *testing.T, h *testHarness, base, current, incoming string) string {
	t.Helper()
	path := filepath.Join(h.dir, "conflict.txt")
	if err := os.WriteFile(path, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	initializeHarnessRepository(t, h.dir)
	harnessGit(t, h.dir, "checkout", "-q", "-b", "other")
	requireNoError(t, os.WriteFile(path, []byte(incoming), 0o644))
	harnessGit(t, h.dir, "commit", "-qam", "other")
	harnessGit(t, h.dir, "checkout", "-q", "main")
	requireNoError(t, os.WriteFile(path, []byte(current), 0o644))
	harnessGit(t, h.dir, "commit", "-qam", "mine")
	if exec.Command("git", "-C", h.dir, "merge", "-q", "other").Run() == nil {
		t.Fatal("merge did not conflict")
	}

	return path
}

func TestConflictedFileOpensMergeEditorAndStagesOnlyOnCompletion(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	path := createMergeConflict(t, h)

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "U"}), false)
	h.redraw()
	if h.app.EditorGroup.ActiveDiffWidget() != nil {
		t.Fatal("conflicted file opened as a diff")
	}
	if got := h.app.EditorGroup.ActiveFilePath(); got != path {
		t.Fatalf("active file = %q, want %q", got, path)
	}
	h.assertContains("0/1 reviewed")
	x, y := textAt(t, h, "Finish")
	h.app.TrackMouseHover(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	h.redraw()
	h.assertContains("Save and stage the displayed result.")
	h.app.TrackMouseHover(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	h.assertContains("1/1 ▲ ▼")
	h.exec("merge.actions")
	menu := h.app.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
	if len(menu.Items) < 3 || menu.Items[0].Label != "Toolbar Position" || !menu.Items[1].IsSep {
		t.Fatalf("expected Toolbar Position followed by a divider, got %+v", menu.Items)
	}
	for _, item := range menu.Items {
		if item.Label == "View" {
			t.Fatal("merge actions menu duplicates the View button")
		}
		switch item.Command {
		case "merge.previous", "merge.next", "merge.focusNext":
			t.Fatalf("unexpected navigation command in merge dropdown: %s", item.Command)
		}
	}
	h.pressKey(tcell.KeyEscape, 0)
	h.exec("merge.dockBottomRight")
	h.exec("merge.showText")
	h.click(textAt(t, h, "View ⌄"))
	h.click(textAt(t, h, "Three Column"))
	h.assertContains("View ⌄")
	if m := h.app.EditorGroup.MergeEditor(); m == nil || m.View != config.MergeThree {
		t.Fatal("Three Column did not select the three-column layout")
	}
	for _, tc := range []struct{ style, gap string }{{"minimal", " "}, {"extended", "   "}} {
		h.app.SetGutterStyle(tc.style)
		h.redraw()
		screen := h.screenText()
		if !strings.Contains(screen, "1"+tc.gap+"other") || strings.Count(screen, "1"+tc.gap+"mine") != 2 {
			t.Fatalf("%s gutter did not reach all three merge panes:\n%s", tc.style, screen)
		}
	}
	h.exec("merge.incoming")
	h.exec("file.save")
	if !git.IsUnmergedContext(context.Background(), h.dir, "conflict.txt") {
		t.Fatal("ordinary Save staged the resolution")
	}
	h.click(textAt(t, h, "Finish"))
	if git.IsUnmergedContext(context.Background(), h.dir, "conflict.txt") {
		t.Fatal("Complete Merge left the index unmerged")
	}
	got, err := git.ShowIndexFileContext(context.Background(), h.dir, "conflict.txt")
	if err != nil || got != "other\n" {
		t.Fatalf("staged %q, %v", got, err)
	}
}

func TestMergeBulkActionsDropdown(t *testing.T) {
	h := newTestHarness(t, 140, 36)
	defer h.stop()
	createMergeConflict(t, h)
	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "U"}), false)
	g := h.app.EditorGroup
	h.redraw()
	_, toolbarY := textAt(t, h, "View ⌄")
	row := strings.Split(h.screenText(), "\n")[toolbarY]
	prefix, _, found := strings.Cut(row, icons.Active(icons.More))
	if !found {
		t.Fatal("missing merge actions button")
	}
	moreX := textwidth.String(prefix)
	for _, action := range []struct {
		label, line string
		remaining   int
	}{
		{"Accept All Incoming Changes", "other", 0}, {"Accept All Current Changes", "mine", 0}, {"Reset", "mine", 1},
	} {
		h.click(moreX, toolbarY)
		items := h.app.Root.TopOverlayWidget().(*ui.ContextMenuWidget).Items
		if len(items) < 7 {
			t.Fatal(items)
		}
		group := items[len(items)-6:]
		if !group[0].IsSep || group[1].Command != "merge.acceptAllIncoming" || group[2].Command != "merge.acceptAllCurrent" ||
			!group[3].IsSep || group[4].Command != "merge.reset" || group[5].Command != "merge.complete" {
			t.Fatalf("unexpected merge actions grouping: %+v", group)
		}
		h.click(textAt(t, h, action.label))
		if g.MergeEditor().Remaining() != action.remaining || g.SearchPane().Buf.Lines[0] != action.line {
			t.Fatalf("%s: %v, remaining %d", action.label, g.SearchPane().Buf.Lines, g.MergeEditor().Remaining())
		}
	}
	if !git.IsUnmergedContext(context.Background(), h.dir, "conflict.txt") {
		t.Fatal("choosing or resetting staged the file")
	}
}

func TestFinishStagesDisplayedMergeResult(t *testing.T) {
	for _, layout := range []string{config.MergeTwo, config.MergeThree} {
		t.Run(layout, func(t *testing.T) {
			h := newTestHarness(t, 160, 30)
			defer h.stop()
			const contextLines = "\n1\n2\n3\n4\n5\n6\n7\n"
			path := createMergeConflictWithContents(t, h, "base"+contextLines+"base\n",
				"first"+contextLines+"untouched\n", "other"+contextLines+"incoming\n")
			h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "U"}), false)
			g := h.app.EditorGroup
			g.SwitchMergeView(layout)
			g.ActiveBuffer().TrimTrailingWhitespace = true
			g.SearchPane().Cursor.Col = len("first")
			g.PasteText(" manual  ")
			h.redraw()
			h.assertContains("0/2 reviewed")
			want := strings.Join(g.SearchPane().Buf.Lines, "\n")
			if want != "first manual  "+contextLines+"untouched\n" {
				t.Fatalf("unexpected Results before finishing: %q", want)
			}
			h.click(textAt(t, h, "Finish"))
			if g.MergeEditor() != nil || git.IsUnmergedContext(context.Background(), h.dir, "conflict.txt") {
				t.Fatal("Finish did not complete the file")
			}
			disk, err := os.ReadFile(path)
			requireNoError(t, err)
			index, err := git.ShowIndexFileContext(context.Background(), h.dir, "conflict.txt")
			requireNoError(t, err)
			if string(disk) != want || index != want {
				t.Fatalf("Results %q, saved %q, staged %q", want, disk, index)
			}
			h.pressKey(tcell.KeyCtrlZ, tcell.ModCtrl)
			h.assertContains("Accept Current")
			h.assertContains("Accept Incoming")
			h.assertNotContains("View ⌄")
		})
	}
}

func TestCancelFinishAfterExternalChangeKeepsPendingConflict(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()
	path := createMergeConflict(t, h)
	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "U"}), false)
	g := h.app.EditorGroup
	before := strings.Join(g.ActiveBuffer().Lines, "\n")
	const external = "changed on disk\n"
	requireNoError(t, os.WriteFile(path, []byte(external), 0o644))
	h.exec("merge.complete")
	h.assertContains("modified on disk")
	h.pressKey(tcell.KeyEscape, 0)
	if g.MergeEditor().Remaining() != 1 || strings.Join(g.ActiveBuffer().Lines, "\n") != before {
		t.Fatal("cancelling Finish changed the pending conflict")
	}
	disk, err := os.ReadFile(path)
	requireNoError(t, err)
	if string(disk) != external || !git.IsUnmergedContext(context.Background(), h.dir, "conflict.txt") {
		t.Fatal("cancelling Finish overwrote or staged the file")
	}
}

func TestF6TraversesMergePanesAndEditorGroups(t *testing.T) {
	h := newTestHarness(t, 120, 35)
	defer h.stop()
	createMergeConflict(t, h)
	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "U"}), false)
	merge := h.app.EditorGroup
	h.app.Sidebar.Visible = false
	h.app.ContentSplit.ShowBottom = false
	h.app.SplitEditor()
	peer := h.app.EditorGroup
	for _, layout := range []string{config.MergeTwo, config.MergeThree} {
		merge.SwitchMergeView(layout)
		h.app.Root.SetFocus(peer)
		type pane struct {
			text     string
			readOnly bool
		}
		incoming, current, result := pane{"other", true}, pane{"mine", true}, pane{"mine", false}
		order := []pane{incoming, current, result}
		if layout == config.MergeThree {
			order = []pane{incoming, result, current}
		}
		for _, mod := range []tcell.ModMask{tcell.ModNone, tcell.ModShift} {
			for i := range order {
				want := order[i]
				if mod == tcell.ModShift {
					want = order[len(order)-1-i]
				}
				h.pressKey(tcell.KeyF6, mod)
				p := merge.SearchPane()
				if h.app.Root.Focused != merge || p.Buf.Lines[0] != want.text || p.ReadOnly != want.readOnly {
					t.Fatalf("%s step %d (mod %v): expected pane %+v", layout, i, mod, want)
				}
			}
			h.pressKey(tcell.KeyF6, mod)
			if h.app.Root.Focused != peer {
				t.Fatalf("%s (mod %v): focus did not leave the merge editor", layout, mod)
			}
		}
	}
}

func TestConflictDuringAnOpenDiffClosesIt(t *testing.T) {
	h := newTestHarness(t, 100, 45)
	defer h.stop()
	path := filepath.Join(h.dir, "conflict.txt")
	requireNoError(t, os.WriteFile(path, []byte("base\n"), 0644))
	initializeHarnessRepository(t, h.dir)
	harnessGit(t, h.dir, "checkout", "-q", "-b", "other")
	requireNoError(t, os.WriteFile(path, []byte("other side\n"), 0644))
	harnessGit(t, h.dir, "commit", "-qam", "other")
	harnessGit(t, h.dir, "checkout", "-q", "main")
	requireNoError(t, os.WriteFile(path, []byte("main side\n"), 0644))
	harnessGit(t, h.dir, "commit", "-qam", "main")
	requireNoError(t, os.WriteFile(path, []byte("main side\nedited\n"), 0644))
	h.app.RefreshChanges()

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "M"}), false)
	h.redraw()
	if h.app.EditorGroup.ActiveInlineDiff() == nil {
		t.Fatal("modified file did not open as a diff")
	}

	harnessGit(t, h.dir, "checkout", "-q", "--", "conflict.txt")
	cmd := exec.Command("git", "merge", "-q", "other")
	cmd.Dir = h.dir
	if err := cmd.Run(); err == nil {
		t.Fatal("merge did not conflict")
	}
	h.app.RequestGitGutterForActiveFile()
	h.redraw()

	if h.app.EditorGroup.ActiveInlineDiff() != nil {
		t.Fatal("diff against the index stayed open after the file got merge conflicts")
	}
	if h.app.EditorGroup.ActiveFilePath() != path {
		t.Fatalf("active file %q, want the conflicted file", h.app.EditorGroup.ActiveFilePath())
	}
	h.assertContains("merge conflicts")
}

func TestOpenChangesExtendedOpensTheFullFile(t *testing.T) {
	h := newTestHarness(t, 100, 45)
	defer h.stop()
	setupPartiallyStagedFile(t, h)

	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "staged.txt", Status: "M"}), true)
	d := h.app.EditorGroup.ActiveInlineDiff()
	if d == nil {
		t.Fatal("open changes did not open a diff")
	}
	if d.ContextMode() != ui.DiffContextFullFile {
		t.Fatalf("extended open changes context = %v, want the full file", d.ContextMode())
	}
}

func TestMergeToolbarInDirectlyOpenedTextFile(t *testing.T) {
	h := newTestHarness(t, 120, 35)
	defer h.stop()
	const between = "\n1\n2\n3\n4\n5\n6\n7\n"
	path := createMergeConflictWithContents(t, h, "base"+between+"base\n",
		"current"+between+"current\n", "incoming"+between+"incoming\n")
	requireNoError(t, h.app.EditorGroup.OpenFile(path))
	h.redraw()
	h.assertContains("1/2 ▲ ▼")
	h.click(textAt(t, h, "▼"))
	h.assertContains("2/2 ▲ ▼")
	h.click(textAt(t, h, "▲"))
	h.assertContains("1/2 ▲ ▼")
	x, y := textAt(t, h, "View ⌄")
	h.click(x, y)
	menu := h.app.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
	want := []string{"Text", "Two Column", "Three Column"}
	if len(menu.Items) != len(want) {
		t.Fatalf("layout menu has %d items", len(menu.Items))
	}
	for i, label := range want {
		if menu.Items[i].Label != label {
			t.Fatalf("layout item %d = %q, want %q", i, menu.Items[i].Label, label)
		}
	}
	h.pressKey(tcell.KeyEscape, 0)
	for _, tc := range []struct {
		cmd, setting string
		left, bottom bool
	}{
		{"merge.dockBottomLeft", "bottom-left", true, true}, {"merge.dockTopLeft", "top-left", true, false}, {"merge.dockBottomRight", "bottom-right", false, true}, {"merge.dockTopRight", "top-right", false, false},
	} {
		h.exec(tc.cmd)
		ax, ay := textAt(t, h, "View ⌄")
		if (ax < x) != tc.left || (ay > y) != tc.bottom || config.LoadSettings().Editor.MergeToolbarPosition != tc.setting {
			t.Fatalf("%s at %d,%d", tc.setting, ax, ay)
		}
	}
	x, y = textAt(t, h, "▲")
	h.app.TrackMouseHover(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	h.redraw()
	h.assertContains("Previous Merge Conflict")
	h.app.TrackMouseHover(tcell.NewEventMouse(x+1, y+3, tcell.ButtonNone, 0))
	h.redraw()
	h.assertNotContains("Previous Merge Conflict")
	h.exec("search.find")
	h.assertNotContains("View ⌄")
	h.pressKey(tcell.KeyEscape, 0)
	h.assertContains("View ⌄")
	h.click(textAt(t, h, "View ⌄"))
	h.click(textAt(t, h, "Three Column"))
	if m := h.app.EditorGroup.MergeEditor(); m == nil || m.View != config.MergeThree {
		t.Fatal("View did not open the directly opened conflict in three columns")
	}
}

func TestStandaloneMarkersOnlyOfferInlineResolution(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()
	path := filepath.Join(h.dir, "markers.txt")
	requireNoError(t, os.WriteFile(path, []byte("<<<<<<< HEAD\ncurrent\n=======\nincoming\n>>>>>>> topic\n"), 0o600))
	requireNoError(t, h.app.EditorGroup.OpenFile(path))
	h.redraw()
	h.assertNotContains("View ⌄")
	h.click(textAt(t, h, "Accept Incoming"))
	h.assertNotContains("Accept Incoming")
	if h.app.EditorGroup.ActiveBuffer().Lines[0] != "incoming" {
		t.Fatal("inline resolution failed")
	}
}

func TestCompleteDirectTextMergeWithGitGutterDisabled(t *testing.T) {
	h := newTestHarness(t, 130, 32)
	defer h.stop()
	disabled := false
	h.app.Settings.Editor.GitGutter = &disabled
	path := createMergeConflict(t, h)
	requireNoError(t, h.app.EditorGroup.OpenFile(path))
	h.redraw()
	h.assertContains("View ⌄")
	h.click(textAt(t, h, "Accept Incoming"))
	h.assertContains("Finish")
	h.assertContains("View ⌄")
	h.click(textAt(t, h, "Finish"))
	if git.IsUnmergedContext(context.Background(), h.dir, "conflict.txt") {
		t.Fatal("direct text resolution was not staged")
	}
	h.assertNotContains("Finish")
}

func TestMergeSourceReplaceOpensFindOnly(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()
	createMergeConflict(t, h)
	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "U"}), false)
	g := h.app.EditorGroup
	g.MergeEditor().ApplyAction("focusNext")
	h.exec("search.replace")
	find, ok := h.app.Root.TopOverlayWidget().(*ui.FindBarWidget)
	if !ok || find.CanReplace() {
		t.Fatal("read-only source exposed Replace")
	}
	find.Input.SetText("other")
	find.Refresh()
	if len(find.Matches) != 1 {
		t.Fatal("source Find missed incoming text")
	}
	h.exec("search.replace")
	if h.app.Root.TopOverlayWidget() != find {
		t.Fatal("Replace opened on source")
	}
	g.MergeEditor().ApplyAction("focusNext")
	g.MergeEditor().ApplyAction("focusNext")
	h.exec("search.replace")
	if _, ok := h.app.Root.TopOverlayWidget().(*ui.ReplaceBarWidget); !ok {
		t.Fatal("Results lost Replace")
	}
}

func TestMergeNoFinalNewline(t *testing.T) {
	for _, action := range []string{"Save", "Finish"} {
		t.Run(action, func(t *testing.T) {
			h := newTestHarness(t, 120, 30)
			defer h.stop()
			path := createMergeConflictWithContents(t, h, "base", "mine", "other")
			g := h.app.EditorGroup
			g.InsertFinalNewline = false
			g.ShowTrailingNewline = true
			h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "U"}), false)
			g.MergeEditor().ApplyAction("incoming")
			h.redraw()
			if action == "Save" {
				if !g.Save() || !g.MergeEditor().CanComplete() {
					t.Fatal("saving invalidated the merge")
				}
			} else {
				h.click(textAt(t, h, "Finish"))
			}
			data, err := os.ReadFile(path)
			requireNoError(t, err)
			if string(data) != "other" {
				t.Fatalf("%s wrote %q", action, data)
			}
		})
	}
}

func TestMergeFinishKeepsNewlineTypedAfterPartialSave(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()
	path := createMergeConflictWithContents(t, h, "base\ncontext", "mine\ncontext", "other\ncontext")
	g := h.app.EditorGroup
	g.InsertFinalNewline = false
	g.ShowTrailingNewline = true
	h.app.OpenChangeDiff(h.dir, git.ToChange(git.FileStatus{Path: "conflict.txt", Status: "U"}), false)
	if !g.Save() {
		t.Fatal("partial save")
	}
	g.Undo()
	h.redraw()
	if got := strings.Join(g.SearchPane().Buf.Lines, "\n"); got != "mine\ncontext" {
		t.Fatalf("undo added a newline: %q", got)
	}
	g.Redo()
	h.redraw()
	g.MoveToFileEdge(true, false)
	h.pressKey(tcell.KeyEnter, 0)
	h.redraw()
	want := "mine\ncontext\n"
	if got := strings.Join(g.SearchPane().Buf.Lines, "\n"); got != want {
		t.Fatalf("Results = %q", got)
	}
	h.click(textAt(t, h, "Finish"))
	data, err := os.ReadFile(path)
	requireNoError(t, err)
	if string(data) != want {
		t.Fatalf("disk = %q", data)
	}
}
