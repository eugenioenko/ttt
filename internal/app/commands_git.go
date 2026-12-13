package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/eugenioenko/ttt/internal/command"
	"github.com/eugenioenko/ttt/internal/core/clipboard"
	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/github"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/scm"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/eugenioenko/ttt/internal/workspace"
	"github.com/gdamore/tcell/v3"
)

func (a *App) DiscardSelected() {
	if _, _, _, isFolder := a.Changes.SelectedFolder(); isFolder {
		a.Changes.confirmDiscardFolder(a.Changes.Tree.Selected())
		return
	}
	dir, status, ok := a.Changes.SelectedFile()
	if !ok || status.Group == scm.Staged || (status.Kind == scm.Conflicted && !a.Changes.isJujutsu(dir)) {
		return
	}
	if a.Changes.isJujutsu(dir) {
		a.Changes.confirmDiscard(dir, status)
		return
	}
	msg := i18n.Format("git.discardChangesToThisIsIrreversible", i18n.Args{"path": status.Path})
	if status.Kind == scm.Untracked {
		msg = i18n.Format("git.deleteUntrackedFileThisIsIrreversible", i18n.Args{"path": status.Path})
	}
	a.ShowConfirmDialogEx(i18n.Text("dialog.discardChanges"), msg,
		[]string{i18n.Text("general.cancel"), i18n.Text("general.discard")},
		[]func(){
			func() {
				a.DismissDialog()
			},
			func() {
				a.DismissDialog()
				a.Changes.applied(a.Changes.discardChanges(dir, []scm.Change{status}))
			},
		},
	)
}

func (a *App) OpenFolder() {
	a.ShowFolderPicker(i18n.Text("general.openFolder"), i18n.Text("general.open"), "", func(path string) {
		abs, err := filepath.Abs(workspace.ExpandPath(path))
		if err != nil {
			a.StatusError(i18n.Format("status.error", i18n.Args{"error": err.Error()}))
			return
		}
		a.openFolderPath(abs)
	})
}

func (a *App) openFolderPath(abs string) {
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		a.StatusError(i18n.Format("status.notADirectory", i18n.Args{"abs": abs}))
		return
	}
	a.Workspace.Folders = nil
	a.Workspace.FilePath = ""
	a.Workspace.AddFolder(abs)
	a.refreshWorkspaceWidgets()
}

func (a *App) AddWorkspaceFolder() {
	a.ShowFolderPicker(i18n.Text("general.addFolder"), i18n.Text("general.add"), "", func(path string) {
		if path == "" {
			return
		}
		if err := a.addWorkspaceFolders([]string{path}); err != nil {
			a.StatusError(i18n.Format("status.error", i18n.Args{"error": err.Error()}))
		}
	})
}

func (a *App) addWorkspaceFolders(paths []string) error {
	var errs []error
	count := len(a.Workspace.Folders)
	for _, path := range paths {
		abs, err := filepath.Abs(workspace.ExpandPath(path))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			errs = append(errs, fmt.Errorf("not a directory: %s", abs))
			continue
		}
		a.Workspace.AddFolder(abs)
	}
	if len(a.Workspace.Folders) != count {
		a.refreshWorkspaceWidgets()
	}
	return errors.Join(errs...)
}

func (a *App) RemoveWorkspaceFolder() {
	paths := a.Workspace.Paths()
	if len(paths) == 0 {
		a.StatusWarn(i18n.Text("status.noFolderOpen"))
		return
	}
	items := make([]widgets.SelectItem, len(paths))
	for i, p := range paths {
		items[i] = widgets.SelectItem{ID: p, Label: filepath.Base(p)}
	}
	a.ShowSelectDialog(i18n.Text("git.removeFolder"), items, func(path string) {
		a.Workspace.RemoveFolder(path)
		a.refreshWorkspaceWidgets()
	}, nil)
}

func (a *App) CloseWorkspace() {
	if len(a.Workspace.Paths()) == 0 {
		return
	}
	a.Workspace.Folders = nil
	a.Workspace.FilePath = ""
	a.refreshWorkspaceWidgets()
}

func (a *App) OpenWorkspace() {
	a.ShowInputDialogEx(i18n.Text("general.openWorkspace"), i18n.Text("git.pathToTttFile"), "", i18n.Text("general.open"), func(path string) {
		abs, err := filepath.Abs(workspace.ExpandPath(path))
		if err != nil {
			a.StatusError(i18n.Format("status.error", i18n.Args{"error": err.Error()}))
			return
		}
		ws, err := workspace.LoadFile(abs)
		if err != nil {
			a.StatusError(i18n.Format("status.error", i18n.Args{"error": err.Error()}))
			return
		}
		a.Workspace.Folders = ws.Folders
		a.Workspace.FilePath = ws.FilePath
		a.refreshWorkspaceWidgets()
	})
}

func (a *App) SaveWorkspace() {
	initial := "workspace.ttt"
	if a.Workspace.FilePath != "" {
		initial = a.Workspace.FilePath
	}
	a.ShowInputDialog(i18n.Text("general.saveWorkspace"), i18n.Text("general.filename"), initial, func(path string) {
		if path == "" {
			return
		}
		abs, err := filepath.Abs(workspace.ExpandPath(path))
		if err != nil {
			a.StatusError(i18n.Format("status.error", i18n.Args{"error": err.Error()}))
			return
		}
		if err := a.Workspace.SaveFile(abs); err != nil {
			a.StatusError(i18n.Format("status.error", i18n.Args{"error": err.Error()}))
		} else {
			a.Workspace.FilePath = abs
			a.updateEditorSessionWorkspace()
			a.invalidateRepositoryPath(abs, RepositoryWorktree)
			a.StatusNotify(i18n.Format("status.workspaceSaved", i18n.Args{"abs": abs}))
		}
	})
}

func (a *App) OpenPullRequestDialog() {
	if !github.IsGHInstalled() {
		a.StatusError(i18n.Text("status.gitHubCLIGhIsRequiredInstallFromHttpsCliGithubCom"))
		return
	}
	a.ShowInputDialogEx(i18n.Text("git.openPRDiff"), "https://github.com/owner/repo/pull/123", "", i18n.Text("general.open"), func(url string) {
		a.FetchAndOpenPR(url)
	})
}

// changedFilePaths returns the ordered, de-duplicated list of absolute paths for
// every file that currently appears in the Changes panel (staged and unstaged).
func (a *App) changedFilePaths() []string {
	var paths []string
	seen := make(map[string]bool)
	add := func(dir, rel string) {
		p := filepath.Join(dir, rel)
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for _, g := range a.Changes.Groups() {
		for _, s := range g.Staged {
			add(g.Dir, s.Path)
		}
		for _, s := range g.Unstaged {
			add(g.Dir, s.Path)
		}
	}
	return paths
}

func (a *App) changesNavFile(dir int) {
	paths := a.changedFilePaths()
	if len(paths) == 0 {
		a.StatusNotify(i18n.Text("status.noChangedFiles"))
		return
	}
	current := a.EditorGroup.ActiveFilePath()
	idx := -1
	for i, p := range paths {
		if p == current {
			idx = i
			break
		}
	}
	target := paths[0]
	if idx >= 0 {
		n := (idx + dir) % len(paths)
		if n < 0 {
			n += len(paths)
		}
		target = paths[n]
	}
	if err := a.EditorGroup.OpenFile(target); err != nil {
		return
	}
	a.FocusEditorIfEnabled()
}

// ChangesNextFile opens the next changed file relative to the active file,
// wrapping around at the end of the list.
func (a *App) ChangesNextFile() { a.changesNavFile(1) }

// ChangesPrevFile opens the previous changed file relative to the active file,
// wrapping around at the start of the list.
func (a *App) ChangesPrevFile() { a.changesNavFile(-1) }

func (a *App) RefreshChanges() {
	if a.Repository != nil {
		a.Repository.RefreshNow(RepositoryWorktree | RepositoryHistory)
		return
	}
	a.Changes.Refresh()
}

func (a *App) gitRepoDirs() []string {
	groups := a.Changes.Groups()
	dirs := make([]string, 0, len(groups))
	seen := make(map[string]bool)
	for _, group := range groups {
		if group.IsPR || a.isJJDir(group.Dir) {
			continue
		}
		dir := git.RepoRoot(group.Dir)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	return dirs
}

func (a *App) NewBranchDialog() {
	dirs := a.gitRepoDirs()
	if len(dirs) == 0 {
		a.StatusWarn(i18n.Text("status.noGitRepositoriesInChangesPanel"))
		return
	}

	a.ShowInputDialogEx(i18n.Text("git.newBranch"), i18n.Text("git.branchName"), "", i18n.Text("general.create"), func(name string) {
		a.RunRepoTask(RepoTask{
			Progress: i18n.Text("git.creatingBranch"),
			Done:     i18n.Format("git.createdBranch", i18n.Args{"name": name}),
			Dirs:     dirs,
			Ops:      []RepoOp{OpCreateBranch(name)},
		})
	})
}

func (a *App) CheckoutBranchDialog() {
	if a.Root != nil && a.Root.HasModalOverlay() {
		return
	}
	root := a.SyncRepositoryBranch()
	if a.Repository != nil {
		root, _ = a.Repository.ActiveRepository()
	}
	noActiveFile := a.EditorGroup == nil || a.EditorGroup.ActiveFilePath() == "" || a.EditorGroup.IsActiveVirtual()
	if root == "" && noActiveFile {
		if dirs := a.gitRepoDirs(); len(dirs) == 1 {
			root = dirs[0]
		}
	}
	if root == "" {
		a.StatusWarn(i18n.Text("status.notAGitRepository"))
		return
	}
	if a.isJJDir(root) {
		a.StatusWarn(i18n.Text("status.notAvailableInJJRepositories"))
		return
	}
	branches, err := git.Branches(root)
	if err != nil {
		a.StatusError(i18n.Format("status.error", i18n.Args{"error": err.Error()}))
		return
	}
	if len(branches) == 0 {
		a.StatusWarn(i18n.Text("git.noBranches"))
		return
	}
	var picker *branchPickerWidget
	clearPicker := func() {
		if picker != nil && picker.cancel != nil {
			picker.cancel()
		}
		if a.branchPicker == picker {
			a.branchPicker = nil
		}
	}
	sel := widgets.NewSelectWidget(widgets.SelectConfig{
		Items:           branchItems(sortedBranches(branches, branchSortDate, false), false),
		Placeholder:     i18n.Text("git.filterBranches"),
		MaxVisibleItems: 30,
		ShowDivider:     true,
		OnSelect: func(name string) {
			a.DismissDialog()
			clearPicker()
			if name == "" || name == git.BranchName(root) {
				return
			}
			a.RunRepoTask(RepoTask{
				Progress: i18n.Format("git.checkingOutBranch", i18n.Args{"name": name}),
				Done:     i18n.Format("git.checkedOutBranch", i18n.Args{"name": name}),
				Dirs:     []string{root},
				Ops:      []RepoOp{OpCheckoutBranch(name)},
			})
		},
		OnDismiss: func() { a.DismissDialog() },
		OnChange: func(id string) {
			if picker != nil {
				picker.highlightID = id
			}
		},
		OnFilterTextChanged: func() {
			if picker != nil {
				picker.applyTypePrefix()
			}
		},
	})
	picker = &branchPickerWidget{sel: sel, branches: branches, mode: branchSortDate, typeFilter: branchTypeAll}

	dialog := widgets.NewDialogWidget(110)
	dialog.Title = i18n.Text("git.checkoutBranch")
	dialog.Borders = *a.Borders
	dialog.SetContent(picker)
	dialog.OnDismiss = func() {
		a.DismissDialog()
		clearPicker()
	}
	dialog.Build()
	a.ShowDialog(ui.NewWidgetAdapter(dialog))

	a.branchPicker = picker
	if a.Screen != nil {
		ctx, cancel := context.WithCancel(context.Background())
		picker.cancel = cancel
		go func() {
			loaded := append([]git.BranchInfo{}, branches...)
			git.FillBranchDetailsContext(ctx, root, loaded)
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&branchSizesResult{branches: loaded, picker: picker}))
		}()
	}
}

func registerGitCommands(app *App) {
	reg := app.Reg

	reg.Register(command.Command{
		ID: "changes.nextFile", Title: i18n.Text("command.gitNextChangedFile"),
		Keywords: []string{"git", "changes", "file", "navigate", "next"},
		Handler:  app.ChangesNextFile,
	})

	reg.Register(command.Command{
		ID: "changes.prevFile", Title: i18n.Text("command.gitPreviousChangedFile"),
		Keywords: []string{"git", "changes", "file", "navigate", "previous"},
		Handler:  app.ChangesPrevFile,
	})

	reg.Register(command.Command{
		ID: "changes.openDiff", Title: i18n.Text("command.gitOpenChanges"),
		Keywords: []string{"git", "changes", "diff", "compare"},
		Handler: func() {
			app.openSelectedDiff(false)
		},
	})

	reg.Register(command.Command{
		ID: "changes.openExtendedDiff", Title: i18n.Text("command.gitOpenFullDiff"),
		Keywords: []string{"git", "changes", "diff", "compare"},
		Handler: func() {
			app.openSelectedDiff(true)
		},
	})

	reg.Register(command.Command{
		ID: "changes.openFile", Title: i18n.Text("command.gitOpenFile"),
		Keywords: []string{"git", "changes"},
		Handler: func() {
			app.Changes.ActivateSelected()
		},
	})

	reg.Register(command.Command{
		ID:       "changes.viewAll",
		Title:    i18n.Text("command.gitOpenCurrentChanges"),
		Keywords: []string{"git", "changes", "diff", "all", "working tree"},
		Handler:  app.OpenCurrentChanges,
	})

	reg.Register(command.Command{
		ID: "changes.refresh", Title: i18n.Text("command.gitRefreshChanges"),
		Keywords: []string{"git", "changes", "reload"},
		Handler:  app.RefreshChanges,
	})

	reg.Register(command.Command{
		ID: "changes.expandAll", Title: i18n.Text("command.gitExpandAllFileTrees"),
		Keywords: []string{"git", "changes", "history", "detail", "tree", "folder", "expand"},
		Handler:  app.ExpandAllGitFiles,
	})

	reg.Register(command.Command{
		ID: "changes.collapseAll", Title: i18n.Text("command.gitCollapseAllFileTrees"),
		Keywords: []string{"git", "changes", "history", "detail", "tree", "folder", "collapse"},
		Handler:  app.CollapseAllGitFiles,
	})

	reg.Register(command.Command{
		ID: "changes.expandAllWorkingTree", Title: i18n.Text("command.gitExpandAllChangesFiles"),
		Keywords: []string{"git", "changes", "working", "tree", "folder", "expand"},
		Handler:  app.ExpandAllChangesFiles,
	})

	reg.Register(command.Command{
		ID: "changes.collapseAllWorkingTree", Title: i18n.Text("command.gitCollapseAllChangesFiles"),
		Keywords: []string{"git", "changes", "working", "tree", "folder", "collapse"},
		Handler:  app.CollapseAllChangesFiles,
	})

	reg.Register(command.Command{
		ID: "changes.expandAllCommitDetail", Title: i18n.Text("command.gitExpandAllCommitDetailFiles"),
		Keywords: []string{"git", "commit", "detail", "file", "expand"},
		Handler:  app.ExpandAllCommitDetailFiles,
	})

	reg.Register(command.Command{
		ID: "changes.collapseAllCommitDetail", Title: i18n.Text("command.gitCollapseAllCommitDetailFiles"),
		Keywords: []string{"git", "commit", "detail", "file", "collapse"},
		Handler:  app.CollapseAllCommitDetailFiles,
	})

	reg.Register(command.Command{
		ID: "changes.stage", Title: i18n.Text("command.gitStageFile"),
		Keywords: []string{"git", "changes", "add"},
		Handler: func() {
			dir, status, ok := app.Changes.SelectedFile()
			if ok && status.Group != scm.Staged {
				app.Changes.stageChanges(dir, []scm.Change{status})
			}
		},
	})

	reg.Register(command.Command{
		ID: "changes.unstage", Title: i18n.Text("command.gitUnstageFile"),
		Keywords: []string{"git", "changes", "remove"},
		Handler: func() {
			dir, status, ok := app.Changes.SelectedFile()
			if ok && status.Group == scm.Staged {
				app.Changes.applied(app.Changes.stagePaths(dir, true, unstagePaths(status)...))
			}
		},
	})

	reg.Register(command.Command{
		ID: "changes.discard", Title: i18n.Text("command.gitDiscardChanges"),
		Keywords: []string{"git", "changes", "revert", "undo"},
		Handler:  app.DiscardSelected,
	})

	reg.Register(command.Command{
		ID: "changes.stageFolder", Title: i18n.Text("command.gitStageFolder"),
		Keywords: []string{"git", "changes", "add", "folder", "directory"},
		Handler: func() {
			app.Changes.stageFolder(app.Changes.Tree.Selected())
		},
	})

	reg.Register(command.Command{
		ID: "changes.unstageFolder", Title: i18n.Text("command.gitUnstageFolder"),
		Keywords: []string{"git", "changes", "remove", "folder", "directory"},
		Handler: func() {
			app.Changes.unstageFolder(app.Changes.Tree.Selected())
		},
	})

	reg.Register(command.Command{
		ID: "changes.discardFolder", Title: i18n.Text("command.gitDiscardFolderChanges"),
		Keywords: []string{"git", "changes", "revert", "undo", "folder", "directory"},
		Handler: func() {
			app.Changes.confirmDiscardFolder(app.Changes.Tree.Selected())
		},
	})

	registerGitCmd := func(id, title string, keywords []string, ops []RepoOp, progress, done string) {
		reg.Register(command.Command{
			ID: id, Title: title,
			Keywords: keywords,
			Handler: func() {
				app.RunRepoTask(RepoTask{
					Progress: progress, Done: done,
					Dirs: app.Changes.Dirs, Ops: ops,
				})
			},
		})
	}
	registerGitCmd("git.pull", i18n.Text("command.gitPull"), []string{"git", "fetch", "download"}, []RepoOp{OpPull}, i18n.Text("git.pulling"), i18n.Text("git.pulledSuccessfully"))
	registerGitCmd("git.push", i18n.Text("command.gitPush"), []string{"git", "upload", "publish"}, []RepoOp{OpPush}, i18n.Text("git.pushing"), i18n.Text("git.pushedSuccessfully"))
	registerGitCmd("git.sync", i18n.Text("command.gitSync"), []string{"git", "fetch", "upload"}, []RepoOp{OpPull, OpPush}, i18n.Text("git.syncing"), i18n.Text("git.syncedSuccessfully"))
	reg.Register(command.Command{
		ID:       "git.newBranch",
		Title:    i18n.Text("command.gitNewBranch"),
		Keywords: []string{"git", "branch", "create"},
		Handler:  app.NewBranchDialog,
	})
	reg.Register(command.Command{
		ID:       "git.checkoutBranch",
		Title:    i18n.Text("command.gitCheckoutBranch"),
		Keywords: []string{"git", "branch", "switch", "checkout"},
		Handler:  app.CheckoutBranchDialog,
	})

	reg.Register(command.Command{
		ID: "git.copyPermalink", Title: i18n.Text("command.gitCopyGitHubPermalink"),
		Keywords: []string{"git", "github", "link", "url", "permalink", "copy"},
		Handler: func() {
			filePath := app.EditorGroup.ActiveFilePath()
			if filePath == "" || app.EditorGroup.IsActiveVirtual() {
				app.StatusWarn(i18n.Text("status.noFileOpen"))
				return
			}
			repoDir := git.RepoRoot(filepath.Dir(filePath))
			if repoDir == "" {
				app.StatusWarn(i18n.Text("status.notAGitRepository"))
				return
			}
			line, _ := app.EditorGroup.ActiveCursor()
			link := git.Permalink(repoDir, filePath, line)
			if link == "" {
				app.StatusWarn(i18n.Text("status.couldNotGeneratePermalinkNoRemoteFound"))
				return
			}
			clipboard.Set(link)
			app.StatusNotify(i18n.Text("status.permalinkCopiedToClipboard"))
		},
	})
}

func registerWorkspaceCommands(app *App) {
	reg := app.Reg

	reg.Register(command.Command{
		ID: "workspace.openFolder", Title: i18n.Text("general.openFolder"),
		Keywords: []string{"file", "directory", "project"},
		Handler:  app.OpenFolder,
	})

	reg.Register(command.Command{
		ID: "workspace.addFolder", Title: i18n.Text("general.addFolder"),
		Keywords: []string{"file", "directory", "project"},
		Handler:  app.AddWorkspaceFolder,
	})

	reg.Register(command.Command{
		ID: "workspace.removeFolder", Title: i18n.Text("command.removeFolder"),
		Keywords: []string{"file", "directory", "project"},
		Handler:  app.RemoveWorkspaceFolder,
	})

	reg.Register(command.Command{
		ID: "workspace.close", Title: i18n.Text("general.closeWorkspace"),
		Keywords: []string{"workspace", "folder", "close", "project"},
		Handler:  app.CloseWorkspace,
	})

	reg.Register(command.Command{
		ID: "welcome.addFavorite", Title: i18n.Text("command.welcomeAddFolderToFavorites"),
		Keywords: []string{"welcome", "favorite", "bookmark", "folder", "project"},
		Handler:  app.AddFavorite,
	})

	reg.Register(command.Command{
		ID: "welcome.removeFavorite", Title: i18n.Text("command.welcomeRemoveFolderFromFavorites"),
		Keywords: []string{"welcome", "favorite", "bookmark", "folder", "project"},
		Handler:  app.RemoveFavorite,
	})

	reg.Register(command.Command{
		ID: "workspace.clone", Title: i18n.Text("command.gitCloneRepository"),
		Keywords: []string{"git", "github", "clone", "repository", "repo", "download"},
		Handler:  app.CloneRepository,
	})

	reg.Register(command.Command{
		ID: "help.welcome", Title: i18n.Text("command.helpWelcome"),
		Keywords: []string{"welcome", "start", "getting started", "home"},
		Handler:  app.ShowWelcome,
	})

	reg.Register(command.Command{
		ID: "workspace.open", Title: i18n.Text("general.openWorkspace"),
		Keywords: []string{"file", "project"},
		Handler:  app.OpenWorkspace,
	})

	reg.Register(command.Command{
		ID: "workspace.save", Title: i18n.Text("general.saveWorkspace"),
		Keywords: []string{"file", "project"},
		Handler:  app.SaveWorkspace,
	})
}

func registerPRCommands(app *App) {
	reg := app.Reg

	reg.Register(command.Command{
		ID: "pr.openDiff", Title: i18n.Text("command.gitOpenPRDiff"),
		Keywords: []string{"git", "pull request", "github"},
		Handler:  app.OpenPullRequestDialog,
	})
	reg.Register(command.Command{
		ID: "pr.close", Title: i18n.Text("command.gitClosePR"),
		Keywords: []string{"git", "pull request", "github"},
		Handler: func() {
			app.Changes.RemovePRGroups()
		},
	})
}

func (a *App) openSelectedDiff(extended bool) { a.Changes.OpenSelectedDiff(extended) }

func (a *App) CommitChanges(dir string, message string) {
	a.RunRepoTask(RepoTask{
		Progress: i18n.Text("git.committing"),
		Done:     i18n.Format("git.committed", i18n.Args{"message": message}),
		Dirs:     []string{dir},
		Ops:      []RepoOp{a.Changes.commitOp(dir, message)},
		OnDone:   func() { a.Changes.ClearInput(dir) },
	})
}

func (a *App) confirmStageMarkers(path string, apply func()) {
	message := i18n.Format("changes.stageMarkers", i18n.Args{"path": path})
	a.ShowConfirmDialogEx(i18n.Text("menu.stage"), message,
		[]string{i18n.Text("general.cancel"), i18n.Text("menu.stage")},
		[]func(){a.DismissDialog, func() {
			a.DismissDialog()
			apply()
		}})
}

func (a *App) ConfirmDiscard(message string, onConfirm func()) {
	a.ShowConfirmDialogEx(i18n.Text("dialog.discardChanges"), message,
		[]string{i18n.Text("general.cancel"), i18n.Text("general.discard")},
		[]func(){
			func() { a.DismissDialog() },
			func() {
				a.DismissDialog()
				onConfirm()
			},
		},
	)
}
