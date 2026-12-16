package e2e

import (
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/core/diff"
)

func TestCopyAbsolutePathFromEditor(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	clipboard.DisableSystem()

	h.openFile(filepath.Join(h.dir, "alpha.txt"))
	h.redraw()

	h.exec("file.copyAbsolutePath")

	got := clipboard.Get()
	want := filepath.Join(h.dir, "alpha.txt")
	if got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
}

func TestCopyRelativePathFromEditor(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	clipboard.DisableSystem()

	h.openFile(filepath.Join(h.dir, "subdir", "nested.txt"))
	h.redraw()

	h.exec("file.copyRelativePath")

	got := clipboard.Get()
	want := filepath.Join("subdir", "nested.txt")
	if got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
}

func TestCopyPathsFromFileDiffTabMenu(t *testing.T) {
	h := newTestHarness(t, 100, 28)
	defer h.stop()
	clipboard.DisableSystem()

	relative := filepath.Join("subdir", "nested.txt")
	absolute := filepath.Join(h.dir, relative)
	group := h.app.EditorGroup
	group.OpenDiffTab(relative+" (staged)", "Staged diff", absolute, diff.FileDiff{}, nil, nil, false)
	h.redraw()

	for _, tc := range []struct{ command, want string }{
		{"file.copyAbsolutePath", absolute},
		{"file.copyRelativePath", relative},
	} {
		tab := group.TabBar.GetRect()
		group.TabBar.OnTabRightClick(group.ActiveTabIndex(), tab.X+1, tab.Y)
		menu := focusedContextMenu(t, h)
		if _, ok := findMenuCommand(menu.Items, "explorer.revealActiveFile"); ok {
			t.Fatal("file diff tab menu offers Reveal in Explorer")
		}
		if _, ok := findMenuCommand(menu.Items, tc.command); !ok {
			t.Fatalf("file diff tab menu missing %s", tc.command)
		}
		menu.OnExec(tc.command)
		if got := clipboard.Get(); got != tc.want {
			t.Errorf("%s copied %q, want %q", tc.command, got, tc.want)
		}
	}
}

func TestCopyAbsolutePathFromExplorer(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	clipboard.DisableSystem()

	h.exec("sidebar.explorer")

	var fileIdx int
	for i, node := range h.app.Explorer.Tree.FlatList() {
		if !node.Expandable {
			fileIdx = i
			break
		}
	}
	h.app.Explorer.Tree.SetSelectedIndex(fileIdx)
	h.app.ExplorerContextNode = h.app.Explorer.Tree.FlatList()[fileIdx]
	h.redraw()

	h.exec("explorer.copyAbsolutePath")

	got := clipboard.Get()
	want := h.app.Explorer.Tree.FlatList()[fileIdx].ID
	if got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
}

func TestCopyPathNoFileOpen(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	clipboard.DisableSystem()
	clipboard.Set("")

	h.exec("file.copyAbsolutePath")

	got := clipboard.Get()
	if got != "" {
		t.Errorf("expected empty clipboard when no file open, got %q", got)
	}
}
