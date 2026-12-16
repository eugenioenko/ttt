package app

import (
	"context"
	"os/exec"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/git"
)

func TestChangesPanelUnmergedActions(t *testing.T) {
	for _, resolve := range []bool{true, false} {
		dir := t.TempDir()
		runTreeGit(t, dir, "init", "-qb", "main")
		runTreeGit(t, dir, "config", "user.email", "test@example.com")
		runTreeGit(t, dir, "config", "user.name", "test")
		const path = "file [1].txt"
		writeFolderRepoFile(t, dir, ".gitattributes", "*.txt -diff conflict-marker-size=3\n")
		writeFolderRepoFile(t, dir, path, "base\n")
		writeFolderRepoFile(t, dir, "ordinary", "original\n")
		runTreeGit(t, dir, "add", ".")
		runTreeGit(t, dir, "commit", "-qm", "base")
		runTreeGit(t, dir, "switch", "-qc", "topic")
		writeFolderRepoFile(t, dir, path, "incoming\n")
		runTreeGit(t, dir, "commit", "-qam", "incoming")
		runTreeGit(t, dir, "switch", "-q", "main")
		writeFolderRepoFile(t, dir, path, "current\n")
		runTreeGit(t, dir, "commit", "-qam", "current")
		if err := exec.Command("git", "-C", dir, "merge", "topic").Run(); err == nil {
			t.Fatal("expected conflict")
		}
		cp := NewChangesPanel(dir)
		cp.OnError = func(msg string) { t.Fatal(msg) }
		cp.Refresh()
		ensureUnmerged := func() {
			t.Helper()
			if !git.IsUnmergedContext(context.Background(), dir, path) {
				t.Fatal("lost index stages")
			}
		}
		cp.unstageAll()
		ensureUnmerged()
		cp.OnConfirmDiscard = func(string, func()) { t.Fatal("offered to discard a conflict") }
		cp.confirmDiscardAll(0)
		writeFolderRepoFile(t, dir, "ordinary", "changed\n")
		cp.Refresh()
		cp.OnConfirmDiscard = func(msg string, apply func()) {
			if msg != "Discard all 1 changes? This is irreversible." {
				t.Fatalf("discard count: %q", msg)
			}
			apply()
		}
		cp.confirmDiscardAll(0)
		if got := runTreeGit(t, dir, "diff", "--", "ordinary"); got != "" {
			t.Fatal(got)
		}
		ensureUnmerged()
		writeFolderRepoFile(t, dir, "ordinary", "stage me\n")
		cp.Refresh()
		var confirm func()
		cp.OnConfirmStage = func(name string, apply func()) {
			if name != path {
				t.Fatal(name)
			}
			confirm = apply
		}
		cp.stageAll()
		ensureUnmerged()
		if confirm == nil || runTreeGit(t, dir, "show", ":ordinary") != "original\n" {
			t.Fatal("Stage All did not wait for confirmation")
		}
		if resolve {
			writeFolderRepoFile(t, dir, path, "resolved\n")
			cp.OnConfirmStage = func(string, func()) { t.Fatal("prompt on resolved text") }
			cp.stageAll()
		} else {
			confirm()
		}
		if git.IsUnmergedContext(context.Background(), dir, path) || runTreeGit(t, dir, "show", ":ordinary") != "stage me\n" {
			t.Fatal("stage did not finish")
		}
	}
}
