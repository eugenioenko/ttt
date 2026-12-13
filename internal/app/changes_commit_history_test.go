package app

import (
	"fmt"
	"testing"

	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/scm"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func commitHistoryEntries(messages ...string) []scm.HistoryEntry {
	entries := make([]scm.HistoryEntry, 0, len(messages))
	for i, message := range messages {
		ref := fmt.Sprintf("%040x", i+1)
		entries = append(entries, scm.HistoryEntry{Ref: ref, Label: ref[:7], Message: message})
	}
	return entries
}

func commitHistoryPanel(dir string, messages ...string) *ChangesPanel {
	cp := NewChangesPanel(dir)
	cp.groups = []changesGroup{{Dir: dir, Changes: testSCMChanges(scm.Staged, []git.FileStatus{{Status: "M", Path: "f.txt"}})}}
	cp.logGen = 1
	cp.lastLogDir = dir
	cp.ApplyCommitLog(&CommitLogResult{Gen: 1, Dir: dir, Branch: "main", Entries: commitHistoryEntries(messages...)})
	cp.Input.SetFocused(true)
	return cp
}

func pressCommitHistoryKey(cp *ChangesPanel, key tcell.Key, mod tcell.ModMask) widgets.EventResult {
	return cp.Input.HandleEvent(tcell.NewEventKey(key, "", mod))
}

func typeIntoCommitBox(cp *ChangesPanel, text string) {
	for _, r := range text {
		cp.Input.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
}

func wantCommitBoxText(t *testing.T, cp *ChangesPanel, want string) {
	t.Helper()
	if got := cp.Input.Text(); got != want {
		t.Fatalf("commit box = %q, want %q", got, want)
	}
}

func TestCommitBoxCyclesEarlierMessagesFromEmpty(t *testing.T) {
	cp := commitHistoryPanel("/repo",
		"fix(changes): third\n\nbody text",
		"chore: update xyz",
		"chore: update xyz",
		"initial",
		"",
	)

	steps := []struct {
		key  tcell.Key
		want string
	}{
		{tcell.KeyDown, ""},
		{tcell.KeyUp, "fix(changes): third"},
		{tcell.KeyUp, "chore: update xyz"},
		{tcell.KeyUp, "initial"},
		{tcell.KeyUp, "initial"},
		{tcell.KeyDown, "chore: update xyz"},
		{tcell.KeyDown, "fix(changes): third"},
		{tcell.KeyDown, ""},
		{tcell.KeyDown, ""},
	}
	for _, step := range steps {
		if res := pressCommitHistoryKey(cp, step.key, tcell.ModNone); res != widgets.EventConsumed {
			t.Fatalf("key %v result = %v, want consumed at %q", step.key, res, step.want)
		}
		wantCommitBoxText(t, cp, step.want)
	}
}

func TestCommitBoxRestoresTypedDraftAfterCycling(t *testing.T) {
	cp := commitHistoryPanel("/repo", "newest message", "older message")
	typeIntoCommitBox(cp, "wip mess")

	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "newest message")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "older message")
	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	wantCommitBoxText(t, cp, "wip mess")
}

func TestCommitBoxEditingRecalledMessageEndsCycling(t *testing.T) {
	cp := commitHistoryPanel("/repo", "newest message", "older message")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	typeIntoCommitBox(cp, "!")

	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	wantCommitBoxText(t, cp, "newest message!")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "newest message")
	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	wantCommitBoxText(t, cp, "newest message!")
}

func TestCommitBoxModifiedArrowsAreLeftAlone(t *testing.T) {
	cp := commitHistoryPanel("/repo", "newest message")
	typeIntoCommitBox(cp, "draft")
	for _, mod := range []tcell.ModMask{tcell.ModCtrl, tcell.ModAlt, tcell.ModShift, tcell.ModCtrl | tcell.ModShift} {
		if res := pressCommitHistoryKey(cp, tcell.KeyUp, mod); res != widgets.EventIgnored {
			t.Errorf("Up with %v result = %v, want ignored", mod, res)
		}
	}
	wantCommitBoxText(t, cp, "draft")
}

func TestCommitBoxRecallIsUndoable(t *testing.T) {
	cp := commitHistoryPanel("/repo", "newest message", "older message")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "newest message")

	if !cp.Input.Undo() {
		t.Fatal("undo after recall reported nothing to undo")
	}
	wantCommitBoxText(t, cp, "")
	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	wantCommitBoxText(t, cp, "")
}

func TestCommitBoxCommitResetsNavigation(t *testing.T) {
	cp := commitHistoryPanel("/repo", "newest message", "older message")
	var committedDir, committedMessage string
	cp.OnCommit = func(dir, message string) {
		committedDir, committedMessage = dir, message
	}

	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	cp.commitFocusedGroup()
	if committedDir != "/repo" || committedMessage != "newest message" {
		t.Fatalf("committed %q to %q, want the recalled message to /repo", committedMessage, committedDir)
	}
	wantCommitBoxText(t, cp, "")

	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	wantCommitBoxText(t, cp, "")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "newest message")
}

func TestCommitBoxHistoryIsPerRepository(t *testing.T) {
	cp := NewChangesPanel("/a", "/b", "/c")
	cp.groups = []changesGroup{
		{Dir: "/a", Name: "a", Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{{Status: "M", Path: "a.txt"}})},
		{Dir: "/b", Name: "b", Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{{Status: "M", Path: "b.txt"}})},
		{Dir: "/c", Name: "c", Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{{Status: "M", Path: "c.txt"}})},
	}
	cp.multiRoot = true
	cp.buildTree()
	cp.Input.SetFocused(true)

	apply := func(dir, message string, start int) {
		cp.logGen++
		cp.lastLogDir = dir
		entries := commitHistoryEntries(message)
		entries[0].Ref = fmt.Sprintf("%040x", start)
		entries[0].Label = entries[0].Ref[:7]
		cp.ApplyCommitLog(&CommitLogResult{Gen: cp.logGen, Dir: dir, Branch: "main", Entries: entries})
	}
	apply("/a", "repo a newest", 101)
	apply("/b", "repo b newest", 201)

	selectFile := func(label string) {
		t.Helper()
		node := nodeWithLabel(cp.Tree.Config.Items, label)
		if node == nil || !revealTreeSelection(cp.Tree, node.ID) {
			t.Fatalf("file %q is not selectable", label)
		}
	}

	selectFile("b.txt")
	if dir := cp.selectedGroupDir(); dir != "/b" {
		t.Fatalf("selected group dir = %q, want /b", dir)
	}
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "repo b newest")

	selectFile("a.txt")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "repo a newest")

	selectFile("c.txt")
	cp.Input.Clear()
	if res := pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone); res != widgets.EventConsumed {
		t.Fatalf("Up with no history for the selected repo = %v, want consumed no-op", res)
	}
	wantCommitBoxText(t, cp, "")
}

func TestCommitBoxNoHistoryLeavesTextAlone(t *testing.T) {
	cp := commitHistoryPanel("/repo")
	typeIntoCommitBox(cp, "draft")
	if res := pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone); res != widgets.EventConsumed {
		t.Fatalf("Up result = %v, want consumed", res)
	}
	wantCommitBoxText(t, cp, "draft")
}

func TestCommitBoxCyclesIntoOlderPagesLoadedOnDemand(t *testing.T) {
	dir := testAppRepository(t)
	for index := 1; index <= 11; index++ {
		testAppGit(t, dir, "commit", "--allow-empty", "-qm", fmt.Sprintf("history %02d", index))
	}
	cp := NewChangesPanel(dir)
	cp.Refresh()
	if got := len(cp.commitMessages[dir]); got != commitLogInitialLimit {
		t.Fatalf("loaded messages after first page = %d, want %d", got, commitLogInitialLimit)
	}
	cp.Input.SetFocused(true)

	for press := 0; press < commitLogInitialLimit; press++ {
		pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	}
	wantCommitBoxText(t, cp, "history 02")

	// One more Up at the oldest loaded message loads the next page in place.
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "history 02")
	if got := len(cp.commitMessages[dir]); got != 12 {
		t.Fatalf("loaded messages after older page = %d, want 12", got)
	}

	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "history 01")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "initial")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "initial")
}

func TestCommitBoxRefreshPreservesActiveRecallPosition(t *testing.T) {
	cp := commitHistoryPanel("/repo", "newest A", "middle B", "oldest C")
	typeIntoCommitBox(cp, "draft")

	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "newest A")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "middle B")

	// An external commit prepends a message and the refreshed list replaces
	// the old one; the box still shows B, so Down must reach A, not the new
	// newest message, and Down past A must restore the draft.
	cp.storeCommitMessages("/repo", commitHistoryEntries("external X", "newest A", "middle B", "oldest C"))
	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	wantCommitBoxText(t, cp, "newest A")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "middle B")
	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	wantCommitBoxText(t, cp, "draft")
}

func TestCommitBoxRecallAndCommitUseDisplayedLogRepository(t *testing.T) {
	cp := NewChangesPanel("/a", "/b")
	cp.groups = []changesGroup{
		{Dir: "/a", Name: "a"},
		{Dir: "/b", Name: "b", Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{{Status: "M", Path: "b.txt"}})},
	}
	cp.multiRoot = true
	// The displayed log is the first, clean group and nothing in the working
	// tree is selected, as when the selection is the PR root.
	cp.logDir = "/a"
	cp.storeCommitMessages("/a", commitHistoryEntries("repo a newest"))
	cp.storeCommitMessages("/b", commitHistoryEntries("repo b newest"))
	cp.Input.SetFocused(true)

	if dir := cp.selectedGroupDir(); dir != "" {
		t.Fatalf("selected group dir = %q, want none", dir)
	}
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "repo a newest")

	var committedDir, committedMessage string
	cp.OnCommit = func(dir, message string) {
		committedDir, committedMessage = dir, message
	}
	cp.commitFocusedGroup()
	if committedDir != "/a" || committedMessage != "repo a newest" {
		t.Fatalf("committed %q to %q, want the recalled message to the displayed log repository /a", committedMessage, committedDir)
	}
}

func TestCommitBoxPagingAfterRefreshContinuesSnapshotWithoutOverlap(t *testing.T) {
	dir := testAppRepository(t)
	// Create 12 commits total (on top of initial => 13 commits) so the first
	// page holds 10 and older paging yields the remaining commits.
	for index := 1; index <= 12; index++ {
		msg := fmt.Sprintf("commit %02d", index)
		if index == 2 || index == 12 {
			// Repeated non-adjacent subject across the refresh boundary.
			msg = "repeated subject"
		}
		testAppGit(t, dir, "commit", "--allow-empty", "-qm", msg)
	}
	cp := NewChangesPanel(dir)
	cp.Refresh()
	cp.Input.SetFocused(true)
	typeIntoCommitBox(cp, "draft")

	// Recall down to the oldest commit in the initial 10-commit snapshot
	// ("commit 03", since commits are 12..1 + initial).
	for press := 0; press < commitLogInitialLimit; press++ {
		pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	}
	wantCommitBoxText(t, cp, "commit 03")

	// Two new commits land and refresh the displayed log while recall is active.
	testAppGit(t, dir, "commit", "--allow-empty", "-qm", "external X")
	testAppGit(t, dir, "commit", "--allow-empty", "-qm", "external Y")
	cp.Refresh()
	wantCommitBoxText(t, cp, "commit 03")

	// Paging beyond the oldest recalled entry ("commit 03") must continue from
	// the recall snapshot to "repeated subject" (commit 02), "commit 01", and
	// "initial" without reintroducing entries from the refreshed page.
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "commit 03")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "repeated subject")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "commit 01")
	pressCommitHistoryKey(cp, tcell.KeyUp, tcell.ModNone)
	wantCommitBoxText(t, cp, "initial")

	// Navigating all the way back past the newest recalled entry ("repeated subject"
	// from commit 12) must restore the original draft without external X/Y.
	for step := 0; step < len(cp.commitHistoryMessages); step++ {
		pressCommitHistoryKey(cp, tcell.KeyDown, tcell.ModNone)
	}
	wantCommitBoxText(t, cp, "draft")
}
