package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/git"
	"github.com/gdamore/tcell/v3"
)

func TestCheckoutBranchCommandSwitchesBranch(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()

	repo := filepath.Join(h.dir, "repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	requireNoError(t, os.WriteFile(filepath.Join(repo, "file.txt"), []byte("hello\n"), 0644))
	gitIn(t, repo, "add", "file.txt")
	gitIn(t, repo, "commit", "-q", "-m", "initial")
	initial := git.BranchName(repo)
	gitIn(t, repo, "branch", "feature/topic")

	h.openFile(filepath.Join(repo, "file.txt"))
	h.redraw()

	// The branch segment in the status bar opens the same picker as the
	// Git: Checkout Branch command.
	h.app.SyncRepositoryBranch()
	var segmentOnClick func()
	for _, segment := range h.app.Status.LeftSegments() {
		if segment.ID == "branch" {
			segmentOnClick = segment.OnClick
		}
	}
	if segmentOnClick == nil {
		t.Fatal("branch status segment has no click handler")
	}
	segmentOnClick()
	h.redraw()
	h.assertContains("Checkout Branch")
	h.assertContains("Filter branches")
	h.assertContains("feature/topic")
	h.assertContains(initial + " (current)")
	h.assertContains("local")
	h.assertContains("Sort: date descending · all")

	clickText := func(text string) {
		h.t.Helper()
		for y, line := range strings.Split(h.screenText(), "\n") {
			if i := strings.Index(line, text); i >= 0 {
				h.click(len([]rune(line[:i]))+1, y)
				return
			}
		}
		h.t.Fatalf("text %q not found on screen:\n%s", text, h.screenText())
	}
	clickText("Filter branches")
	for _, r := range "remote:" {
		h.pressRune(r)
	}
	h.assertContains("descending · remote")
	h.assertNotContains("feature/topic")
	for _, r := range "all:" {
		h.pressRune(r)
	}
	h.assertContains("feature/topic")

	h.app.PasteText("remote:topic")
	h.redraw()
	h.assertContains("descending · remote")
	h.assertNotContains("feature/topic")

	clickText("Remote")
	h.assertContains("descending · remote")
	clickText("D date")
	h.assertContains("ascending · remote")

	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	h.assertNotContains("Checkout Branch")
	if got := git.BranchName(repo); got != initial {
		t.Fatalf("Escape switched branch to %q, want %q", got, initial)
	}

	h.exec("git.checkoutBranch")
	h.assertContains("Checkout Branch")
	for _, r := range "local:" {
		h.pressRune(r)
	}
	h.assertContains("descending · local")
	for _, r := range "topic" {
		h.pressRune(r)
	}
	h.assertNotContains("(current)")
	h.pressKey(tcell.KeyEnter, tcell.ModNone)

	result := h.awaitRepoOp()
	if result.Err != nil {
		t.Fatalf("checking out branch: %v", result.Err)
	}
	if got := git.BranchName(repo); got != "feature/topic" {
		t.Errorf("current branch = %q, want %q", got, "feature/topic")
	}
	h.assertContains("Checked out feature/topic")
}

func TestBranchPickerManyBranchesDoesNotOverlapHintAndButtons(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()

	repo := filepath.Join(h.dir, "repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	requireNoError(t, os.WriteFile(filepath.Join(repo, "file.txt"), []byte("hello\n"), 0644))
	gitIn(t, repo, "add", "file.txt")
	gitIn(t, repo, "commit", "-q", "-m", "initial")
	for i := range 40 {
		gitIn(t, repo, "branch", fmt.Sprintf("b%02d", i))
	}

	h.openFile(filepath.Join(repo, "file.txt"))
	h.exec("git.checkoutBranch")
	h.assertContains("Checkout Branch")
	h.assertContains("b00")

	for _, line := range strings.Split(h.screenText(), "\n") {
		if strings.Contains(line, "Sort:") {
			if strings.Contains(line, "local") {
				t.Fatalf("branch rows overlap the hint row: %q", line)
			}
			return
		}
	}
	t.Fatal("hint row not found on screen")
}
