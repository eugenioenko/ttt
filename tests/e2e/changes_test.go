package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestChangesKeyNavigation(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	h.exec("sidebar.changes")

	if h.app.Changes.TotalChanges() == 0 {
		t.Skip("no changed files in working directory")
	}

	h.app.Changes.Tree.SetSelectedIndex(0)
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyUp, tcell.ModNone)
	if h.app.Changes.Tree.SelectedIndex() != 0 {
		t.Errorf("expected Selected 0 after Up, got %d", h.app.Changes.Tree.SelectedIndex())
	}
}

func TestChangesRefreshKey(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	h.exec("sidebar.changes")

	h.pressRune('r')
}

func TestCommitBoxCyclesEarlierMessagesWithUpDown(t *testing.T) {
	h := newTestHarness(t, 100, 28)
	defer h.stop()
	runHistoryGit(t, h.dir, "init", "-q", "-b", "main")
	runHistoryGit(t, h.dir, "config", "user.email", "test@test.com")
	runHistoryGit(t, h.dir, "config", "user.name", "Test User")
	runHistoryGit(t, h.dir, "config", "commit.gpgsign", "false")
	runHistoryGit(t, h.dir, "add", "-A")
	runHistoryGit(t, h.dir, "commit", "-qm", "initial commit")
	runHistoryGit(t, h.dir, "commit", "--allow-empty", "-qm", "chore: update xyz")
	runHistoryGit(t, h.dir, "commit", "--allow-empty", "-qm", "fix(changes): stage selected file")
	if err := os.WriteFile(filepath.Join(h.dir, "alpha.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h.app.Changes.Screen = nil
	h.app.Changes.Refresh()
	h.exec("sidebar.changes")
	cp := h.app.Changes

	cp.Adapter.SetFocused(true)
	cp.Adapter.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if cp.Adapter.FocusedWidget() != cp.Input {
		t.Fatalf("keyboard focus = %T, want commit message input", cp.Adapter.FocusedWidget())
	}

	steps := []struct {
		key  tcell.Key
		want string
	}{
		{tcell.KeyUp, "fix(changes): stage selected file"},
		{tcell.KeyUp, "chore: update xyz"},
		{tcell.KeyDown, "fix(changes): stage selected file"},
		{tcell.KeyDown, ""},
	}
	for _, step := range steps {
		h.pressKey(step.key, tcell.ModNone)
		if got := cp.Input.Text(); got != step.want {
			t.Fatalf("after %v commit box = %q, want %q", step.key, got, step.want)
		}
	}
}
