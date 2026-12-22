package app

import (
	"github.com/eugenioenko/ttt/v2/internal/scm"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/fileicons"
	"github.com/eugenioenko/ttt/v2/internal/git"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func changesIconFixture(view string) *ChangesPanel {
	cp := NewChangesPanel("/repo")
	cp.groups = []changesGroup{{
		Dir:     "/repo",
		Name:    "repo",
		Changes: append(testSCMChanges(scm.Staged, []git.FileStatus{{Status: "A", Path: "web/app.ts"}}), testSCMChanges(scm.WorkingTree, []git.FileStatus{{Status: "M", Path: "cmd/main.go"}})...),
	}}
	cp.SetFileView(view)
	return cp
}

func TestChangesIconsKeepStatusLetterAndAddFileIcon(t *testing.T) {
	for _, view := range []string{config.GitFileViewList, config.GitFileViewTree} {
		cp := changesIconFixture(view)
		cp.SetIcons(config.IconsNerdFont)

		mainGo := nodeWithID(cp.Tree.Config.Items, workingNodeID(workNodeFile, "/repo", "cmd/main.go", false))
		if mainGo == nil {
			t.Fatalf("%s view: cmd/main.go missing", view)
		}
		want := fileicons.ForFile("main.go")
		if mainGo.Icon != "M" || mainGo.IconStyle != ui.StatusStyle("M") {
			t.Errorf("%s view: status letter replaced: icon %q style %v", view, mainGo.Icon, mainGo.IconStyle)
		}
		if mainGo.LabelIcon != want.Glyph || mainGo.LabelIconStyle != fileIconStyle(want.Color) {
			t.Errorf("%s view: file icon = %q style %v, want %q", view, mainGo.LabelIcon, mainGo.LabelIconStyle, want.Glyph)
		}
	}

	cp := changesIconFixture(config.GitFileViewTree)
	cp.SetIcons(config.IconsNerdFont)
	folder := nodeWithID(cp.Tree.Config.Items, workingNodeID(workNodeFolder, "/repo", "cmd", false))
	if folder == nil || folder.Icon != "" || folder.LabelIcon != "" {
		t.Fatalf("tree view folder should carry no icon: %+v", folder)
	}
}

func TestChangesIconsNoneLeavesRowsUndecorated(t *testing.T) {
	cp := changesIconFixture(config.GitFileViewTree)
	cp.SetIcons(config.IconsNerdFont)
	cp.SetIcons(config.IconsNone)
	for _, node := range []string{
		workingNodeID(workNodeFile, "/repo", "cmd/main.go", false),
		workingNodeID(workNodeFolder, "/repo", "cmd", false),
	} {
		got := nodeWithID(cp.Tree.Config.Items, node)
		if got == nil || got.LabelIcon != "" {
			t.Errorf("icons none left %q decorated: %+v", node, got)
		}
	}
}

func TestChangesIconSwitchPreservesSelection(t *testing.T) {
	cp := changesIconFixture(config.GitFileViewTree)
	fileID := workingNodeID(workNodeFile, "/repo", "cmd/main.go", false)
	if !revealTreeSelection(cp.Tree, fileID) {
		t.Fatal("tree did not contain cmd/main.go")
	}
	cp.SetIcons(config.IconsNerdFont)
	if got := cp.Tree.Selected(); got == nil || got.ID != fileID {
		t.Fatalf("icon switch lost the selection: %+v", got)
	}
}

func TestCommitFileNodesCarryFileIcons(t *testing.T) {
	cp := NewChangesPanel("/repo")
	cp.SetIcons(config.IconsNerdFont)
	nodes := cp.commitFileNodes("/repo", "abc", "abc", "commit:abc", []scm.Change{{Kind: scm.Deleted, Path: "docs/guide.md"}})
	if len(nodes) != 1 || nodes[0].Icon != "D" || nodes[0].LabelIcon != fileicons.ForFile("guide.md").Glyph {
		t.Fatalf("commit file row = %+v, want status D with the markdown icon", nodes)
	}
}

func TestCommitHistoryIconsFollowIconMode(t *testing.T) {
	cp := NewChangesPanel("/repo")
	cp.logCommits = make(map[string]commitFileRef)
	cp.CommitLog.SetItems([]*widgets.TreeNode{
		{ID: "branch", Icon: icons.Get(cp.icons, icons.Branch)},
		cp.commitLogNode("/repo", scm.HistoryEntry{Ref: "abc", Label: "abc", Message: "msg"}),
	})

	cp.SetIcons(config.IconsNerdFont)
	items := cp.CommitLog.Config.Items
	if items[0].Icon != "\ue702" || items[1].Icon != "\ueafc" {
		t.Errorf("nerd font icons = %q, %q", items[0].Icon, items[1].Icon)
	}
	if got := cp.commitLogNode("/repo", scm.HistoryEntry{Ref: "def", Label: "def"}).Icon; got != "\ueafc" {
		t.Errorf("new commit row icon = %q, want nerd font glyph", got)
	}

	cp.SetIcons(config.IconsNone)
	items = cp.CommitLog.Config.Items
	if items[0].Icon != "⎇" || items[1].Icon != "●" {
		t.Errorf("none icons = %q, %q", items[0].Icon, items[1].Icon)
	}
}
