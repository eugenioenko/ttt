package app

import (
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/scm"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func (a *App) BuildChangesPanelMenu() []ui.ContextMenuItem {
	return []ui.ContextMenuItem{
		{Label: i18n.Text("menu.openCurrentChanges"), Command: "changes.viewAll"},
		ui.MenuSep(),
		{Label: i18n.Text("general.refresh"), Command: "changes.refresh"},
		ui.MenuSep(),
		{Label: i18n.Text("general.expandAll"), Command: "changes.expandAllWorkingTree"},
		{Label: i18n.Text("general.collapseAll"), Command: "changes.collapseAllWorkingTree"},
		ui.MenuSep(),
		{Label: i18n.Text("menu.pull"), Command: "git.pull"},
		{Label: i18n.Text("menu.push"), Command: "git.push"},
		{Label: i18n.Text("menu.sync"), Command: "git.sync"},
		{Label: i18n.Text("menu.newBranch"), Command: "git.newBranch"},
		{Label: i18n.Text("menu.checkoutBranch"), Command: "git.checkoutBranch"},
		ui.MenuSep(),
		{Label: i18n.Text("menu.openPRDiff"), Command: "pr.openDiff"},
	}
}

func (a *App) BuildChangesContextMenu() []ui.ContextMenuItem {
	return []ui.ContextMenuItem{
		{Label: i18n.Text("menu.openCurrentChanges"), Command: "changes.viewAll"},
		ui.MenuSep(),
		{Label: i18n.Text("general.refresh"), Command: "changes.refresh"},
		ui.MenuSep(),
		{Label: i18n.Text("general.expandAll"), Command: "changes.expandAllWorkingTree"},
		{Label: i18n.Text("general.collapseAll"), Command: "changes.collapseAllWorkingTree"},
	}
}

func (a *App) ShowChangesContextMenu(sx, sy int) {
	openContextMenu(a, a.BuildChangesContextMenu(), sx, sy)
}

func (a *App) ShowChangesFileContextMenu(dir string, status scm.Change, sx, sy int) {
	var items []ui.ContextMenuItem
	if status.Group == scm.Staged {
		items = append(items, changesContextMenuStaged...)
	} else {
		items = append(items, changesContextMenuUnstaged...)
	}
	if status.Kind == scm.Conflicted && !a.Changes.isJujutsu(dir) {
		items = slices.DeleteFunc(items, func(item ui.ContextMenuItem) bool { return item.Command == "changes.discard" })
		items = append([]ui.ContextMenuItem{{Label: i18n.Text("merge.open"), Command: "changes.openMergeEditor"}}, items...)
	}
	if !a.Changes.supportsStaging(dir) {
		filtered := items[:0]
		for _, item := range items {
			if item.Command != "changes.stage" && item.Command != "changes.unstage" {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	items = append(items, ui.MenuSep())
	items = append(items, a.BuildChangesContextMenu()...)
	openContextMenu(a, items, sx, sy)
}

func (a *App) ShowChangesFolderContextMenu(dir, _ string, staged bool, sx, sy int) {
	var items []ui.ContextMenuItem
	if staged {
		items = append(items, changesFolderContextMenuStaged...)
	} else {
		items = append(items, changesFolderContextMenuUnstaged...)
	}
	if !a.Changes.supportsStaging(dir) {
		filtered := items[:0]
		for _, item := range items {
			if item.Command != "changes.stageFolder" && item.Command != "changes.unstageFolder" {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	if len(items) > 0 {
		items = append(items, ui.MenuSep())
	}
	items = append(items, a.BuildChangesContextMenu()...)
	openContextMenu(a, items, sx, sy)
}

func (a *App) ShowGroupMenu(dir string, sx, sy int) {
	reg := a.Reg
	items := []ui.ContextMenuItem{
		{Label: i18n.Text("menu.pull"), Command: "git.pull." + dir},
		{Label: i18n.Text("menu.push"), Command: "git.push." + dir},
		{Label: i18n.Text("menu.sync"), Command: "git.sync." + dir},
	}
	registerDirGitCmd := func(id, eventID, title string, ops []RepoOp, progress, done string) {
		reg.Register(command.Command{
			ID: id, EventID: eventID, Title: title,
			Handler: func() {
				a.RunRepoTask(RepoTask{
					Progress: progress, Done: done,
					Dirs: []string{dir}, Ops: ops,
				})
			},
		})
	}
	registerDirGitCmd("git.pull."+dir, "git.pull", i18n.Text("git.pull"), []RepoOp{OpPull}, i18n.Text("git.pulling"), i18n.Text("git.pulledSuccessfully"))
	registerDirGitCmd("git.push."+dir, "git.push", i18n.Text("git.push"), []RepoOp{OpPush}, i18n.Text("git.pushing"), i18n.Text("git.pushedSuccessfully"))
	registerDirGitCmd("git.sync."+dir, "git.sync", i18n.Text("git.sync"), []RepoOp{OpPull, OpPush}, i18n.Text("git.syncing"), i18n.Text("git.syncedSuccessfully"))
	openContextMenu(a, items, sx, sy)
}
