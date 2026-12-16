package app

import (
	"github.com/eugenioenko/ttt/v2/internal/scm"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/git"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func runTreeGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func findTreeNode(nodes []*widgets.TreeNode, match func(*widgets.TreeNode) bool) *widgets.TreeNode {
	for _, node := range nodes {
		if match(node) {
			return node
		}
		if found := findTreeNode(node.Children, match); found != nil {
			return found
		}
	}
	return nil
}

func nodeWithLabel(nodes []*widgets.TreeNode, label string) *widgets.TreeNode {
	return findTreeNode(nodes, func(node *widgets.TreeNode) bool { return node.Label == label })
}

func nodeWithID(nodes []*widgets.TreeNode, id string) *widgets.TreeNode {
	return findTreeNode(nodes, func(node *widgets.TreeNode) bool { return node.ID == id })
}

func TestCompactFileTreeHandlesEmptySingleDeepAndDuplicateBasenames(t *testing.T) {
	makeLeaf := func(file scm.Change) *widgets.TreeNode {
		return &widgets.TreeNode{ID: file.Path, Label: file.Path}
	}
	if nodes := compactFileTree("test", nil, makeLeaf, nil); len(nodes) != 0 {
		t.Fatalf("empty tree = %+v", nodes)
	}

	files := []git.FileStatus{
		{Path: "README.md"},
		{Path: "one/shared.go"},
		{Path: "two/deep/nested/shared.go"},
	}
	nodes := compactFileTree("test", git.ToChanges(files), makeLeaf, nil)
	if nodeWithLabel(nodes, "README.md") == nil || nodeWithLabel(nodes, "two/deep/nested") == nil {
		t.Fatalf("tree lost root or compact deep path: %+v", nodes)
	}
	one := nodeWithID(nodes, "one/shared.go")
	two := nodeWithID(nodes, "two/deep/nested/shared.go")
	if one == nil || two == nil || one == two || one.Label != "shared.go" || two.Label != "shared.go" {
		t.Fatalf("duplicate basenames lost distinct identities: one=%+v two=%+v", one, two)
	}
}

func TestWorkingNodeIdentityIsInjectiveAndStable(t *testing.T) {
	repoA := "/workspace/a"
	repoB := "/workspace/a:b"
	ids := []string{
		workingNodeID(workNodeFile, repoA, "b:c", false),
		workingNodeID(workNodeFile, repoB, "c", false),
		workingNodeID(workNodeFile, repoA, "b:c", true),
		workingNodeID(workNodeFolder, repoA, "b:c", false),
	}
	seen := make(map[string]bool)
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("working identity collision in %q", ids)
		}
		seen[id] = true
	}
	if got := workingNodeID(workNodeFile, repoA, "b:c", false); got != ids[0] {
		t.Fatalf("working identity is unstable: %q != %q", got, ids[0])
	}
}

func TestGitFileViewSwitchPreservesFileSelection(t *testing.T) {
	cp := NewChangesPanel("/repo")
	cp.groups = []changesGroup{{
		Dir:     "/repo",
		Name:    "repo",
		Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{{Status: "M", Path: "deep/nested/file.go"}}),
	}}
	cp.SetFileView(config.GitFileViewTree)
	fileID := workingNodeID(workNodeFile, "/repo", "deep/nested/file.go", false)
	if !revealTreeSelection(cp.Tree, fileID) {
		t.Fatal("tree did not contain nested file")
	}

	cp.SetFileView(config.GitFileViewList)
	if got := cp.Tree.Selected(); got == nil || got.ID != fileID || got.Label != "deep/nested/file.go" {
		t.Fatalf("list switch did not preserve file: %+v", got)
	}
	cp.SetFileView(config.GitFileViewTree)
	if got := cp.Tree.Selected(); got == nil || got.ID != fileID || got.Label != "file.go" {
		t.Fatalf("tree switch did not preserve file: %+v", got)
	}
}

func TestWorkingTreeSelectionAndFolderStateSurviveStageMove(t *testing.T) {
	cp := NewChangesPanel("/repo")
	cp.SetFileView(config.GitFileViewTree)
	file := git.FileStatus{Status: "M", Path: "src/nested/file.go"}
	cp.groups = []changesGroup{{Dir: "/repo", Name: "repo", Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{file})}}
	cp.buildTree()
	folder := nodeWithLabel(cp.Tree.Config.Items, "src/nested")
	leaf := nodeWithLabel(cp.Tree.Config.Items, "file.go")
	if folder == nil || leaf == nil || !revealTreeSelection(cp.Tree, leaf.ID) {
		t.Fatal("test setup did not build working tree")
	}
	file.Staged = true
	cp.groups = []changesGroup{{Dir: "/repo", Name: "repo", Changes: testSCMChanges(scm.Staged, []git.FileStatus{file})}}
	cp.buildTree()
	folder = nodeWithLabel(cp.Tree.Config.Items, "src/nested")
	if got := cp.Tree.Selected(); got == nil || got.Label != "file.go" {
		t.Fatalf("file selection did not survive staged-group move: %+v", got)
	}
	if folder == nil || !folder.Expanded {
		t.Fatalf("selected file was not revealed after staged-group move: %+v", folder)
	}

	folder.Expanded = false
	cp.Tree.SetItems(cp.Tree.Config.Items)
	cp.Tree.SelectByID(cp.Tree.Config.Items[0].ID)
	cp.saveExpanded()
	file.Staged = false
	cp.groups = []changesGroup{{Dir: "/repo", Name: "repo", Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{file})}}
	cp.buildTree()
	folder = nodeWithLabel(cp.Tree.Config.Items, "src/nested")
	if folder == nil || folder.Expanded {
		t.Fatalf("folder state did not survive staged-group move: %+v", folder)
	}
}

func TestWorkingFileSelectionNeverCrossesIntoPRFileOnStageMove(t *testing.T) {
	for _, view := range []string{config.GitFileViewList, config.GitFileViewTree} {
		t.Run(view, func(t *testing.T) {
			cp := NewChangesPanel("/repo")
			cp.fileView = view
			file := git.FileStatus{Status: "M", Path: "same/path.go"}

			for i := 0; i < 128; i++ {
				file.Staged = false
				cp.PRGroups = nil
				cp.groups = []changesGroup{{Dir: "/repo", Name: "repo", Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{file})}}
				cp.buildTree()
				workingID := workingNodeID(workNodeFile, "/repo", file.Path, false)
				if !revealTreeSelection(cp.Tree, workingID) {
					t.Fatalf("iteration %d: working file is not selectable", i)
				}

				file.Staged = true
				cp.groups = []changesGroup{{Dir: "/repo", Name: "repo", Changes: testSCMChanges(scm.Staged, []git.FileStatus{file})}}
				cp.PRGroups = []prGroup{{Dir: "/repo", Name: "pull request", Files: []git.FileStatus{file}}}
				cp.buildTree()
				wantID := workingNodeID(workNodeFile, "/repo", file.Path, true)
				if got := cp.Tree.Selected(); got == nil || got.ID != wantID {
					t.Fatalf("iteration %d: selection = %+v, want %q", i, got, wantID)
				}
				otherView := config.GitFileViewTree
				if view == config.GitFileViewTree {
					otherView = config.GitFileViewList
				}
				cp.SetFileView(otherView)
				cp.SetFileView(view)
				if got := cp.Tree.Selected(); got == nil || got.ID != wantID {
					t.Fatalf("iteration %d: selection after mode rebuild = %+v, want %q", i, got, wantID)
				}
				if cp.selectedInPR() {
					t.Fatalf("iteration %d: working selection acquired PR context", i)
				}
				dir, status, ok := cp.SelectedFile()
				if !ok || dir != "/repo" || status.Path != file.Path || status.Group != scm.Staged {
					t.Fatalf("iteration %d: selected file = dir %q status %+v ok %v", i, dir, status, ok)
				}
				group := cp.SelectedGroup()
				if group == nil || group.IsPR || group.Dir != "/repo" {
					t.Fatalf("iteration %d: selected group = %+v, want working repo", i, group)
				}
				var commitDir string
				cp.OnCommit = func(dir, _ string) { commitDir = dir }
				cp.Input.SetText("working commit")
				cp.commitFocusedGroup()
				if commitDir != "/repo" {
					t.Fatalf("iteration %d: commit targeted %q, want /repo", i, commitDir)
				}
			}
		})
	}
}

func TestFolderNodesNeverResolveAsFilesOrExecuteFileActions(t *testing.T) {
	cp := NewChangesPanel("/repo")
	cp.SetFileView(config.GitFileViewTree)
	cp.groups = []changesGroup{{Dir: "/repo", Name: "repo", Changes: testSCMChanges(scm.WorkingTree, []git.FileStatus{{Status: "R", Path: "src/file:name.go", OldPath: "old/file:name.go"}})}}
	cp.buildTree()
	folder := nodeWithLabel(cp.Tree.Config.Items, "src")
	if folder == nil {
		t.Fatal("missing folder")
	}
	if _, _, _, ok := cp.parseFileNode(folder); ok {
		t.Fatal("folder resolved as a file")
	}
	leaf := nodeWithLabel(cp.Tree.Config.Items, "file:name.go")
	_, status, _, ok := cp.parseFileNode(leaf)
	if !ok || status.Path != "src/file:name.go" || status.OldPath != "old/file:name.go" {
		t.Fatalf("rename/colon path identity was not preserved: status=%+v ok=%v", status, ok)
	}
	opened := false
	cp.OnOpenDiff = func(string, scm.Change, bool) { opened = true }
	cp.handleCommand("activate", folder)
	if opened {
		t.Fatal("folder activation executed a file action")
	}
}

func TestWorkingFileIdentitySeparatesColonAmbiguousRoots(t *testing.T) {
	// Working groups are keyed by git's repository root, which resolves symlinks such as macOS /var.
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repoA := filepath.Join(base, "a")
	repoB := filepath.Join(base, "a:b")
	for _, dir := range []string{repoA, repoB} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		runTreeGit(t, dir, "init", "-q")
	}
	if err := os.WriteFile(filepath.Join(repoA, "b:c"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoB, "c"), []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cp := NewChangesPanel(repoA, repoB)
	cp.Refresh()
	cp.PRGroups = []prGroup{{Dir: repoA, Name: "pull request", Files: []git.FileStatus{{Status: "M", Path: "b:c"}}}}
	cp.multiRoot = true
	cp.buildTree()
	fileA := nodeWithLabel(cp.Tree.Config.Items, "b:c")
	if fileA == nil || !revealTreeSelection(cp.Tree, fileA.ID) {
		t.Fatal("repo A file is not selectable")
	}

	cp.ToggleStageSelected()
	if got := runTreeGit(t, repoA, "diff", "--cached", "--name-only", "-z"); got != "b:c\x00" {
		t.Fatalf("repo A staged paths = %q", got)
	}
	if got := runTreeGit(t, repoB, "diff", "--cached", "--name-only", "-z"); got != "" {
		t.Fatalf("repo B was staged by repo A selection: %q", got)
	}
	wantID := workingNodeID(workNodeFile, repoA, "b:c", true)
	if got := cp.Tree.Selected(); got == nil || got.ID != wantID || cp.selectedInPR() {
		t.Fatalf("staged working selection = %+v, want %q outside PR context", got, wantID)
	}
	var commitDir string
	cp.OnCommit = func(dir, _ string) { commitDir = dir }
	cp.Input.SetText("repo A commit")
	cp.commitFocusedGroup()
	if commitDir != repoA {
		t.Fatalf("repo A selection committed to %q", commitDir)
	}
}

func TestCommitFileTreeFoldersToggleAndBulkStatePersists(t *testing.T) {
	cp := NewChangesPanel("/repo")
	cp.SetFileView(config.GitFileViewTree)
	const ref = "0123456789012345678901234567890123456789"
	commitID := "commit:" + ref
	files := []scm.Change{{Kind: scm.Modified, Path: "pkg/history/one.go"}, {Kind: scm.Added, Path: "pkg/history/two.go"}}
	cp.commitFiles["/repo\x00"+ref] = files
	cp.logCommits[commitID] = commitFileRef{Dir: "/repo", Ref: ref, Short: ref[:7]}
	commit := &widgets.TreeNode{ID: commitID, Label: "files", Expanded: true, Children: cp.commitFileNodes("/repo", ref, ref[:7], commitID, files)}
	cp.CommitLog.SetItems([]*widgets.TreeNode{commit})
	folder := nodeWithLabel(commit.Children, "pkg/history")
	if folder == nil || !revealTreeSelection(cp.CommitLog, folder.ID) {
		t.Fatal("missing commit folder")
	}
	cp.CommitLog.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if folder.Expanded {
		t.Fatal("folder label activation did not collapse")
	}
	cp.ExpandAll()
	if !folder.Expanded || !commit.Expanded {
		t.Fatal("expand all did not open loaded commit folder")
	}
	cp.CollapseAll()
	if folder.Expanded || !commit.Expanded {
		t.Fatal("collapse all changed commit-row disclosure or left folder open")
	}
}
