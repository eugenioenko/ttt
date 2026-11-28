package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/command"
	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/scm"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"
)

var mergeLayoutCommand = map[string]string{config.MergeTwo: "merge.showTwoColumns", config.MergeThree: "merge.showThreeColumns", config.MergeText: "merge.showText"}

func mergeViewItems() []widgets.SelectItem {
	return []widgets.SelectItem{{ID: config.MergeTwo, Label: i18n.Text("merge.two")}, {ID: config.MergeThree, Label: i18n.Text("merge.three")}, {ID: config.MergeText, Label: i18n.Text("merge.text")}}
}

func (a *App) OpenMergeEditor() {
	view := a.Settings.Editor.MergeConflictView
	if view != config.MergeThree {
		view = config.MergeTwo
	}
	a.openMergeView(view, false)
}

func (a *App) openMergeView(view string, complete bool) {
	g := a.EditorGroup
	path := g.ActiveFilePath()
	if g.ActiveBuffer() == nil || !filepath.IsAbs(path) {
		return
	}
	buf := g.ActiveBuffer()
	version := buf.Version()
	root, _ := a.Repository.RepositoryForPath(path)
	if root == "" {
		root = filepath.Dir(path)
	}
	source := a.Repository.repositorySource(root)
	a.startDiffOpen(path, func(ctx context.Context) *diffOpenResult {
		repo, err := source.resolve(ctx)
		if err != nil {
			return &diffOpenResult{Warn: err.Error()}
		}
		rel, err := filepath.Rel(repo.Root(), path)
		reader, ok := repo.(scm.ConflictReader)
		if !ok || err != nil {
			return &diffOpenResult{Warn: i18n.Text("merge.unsupported")}
		}
		inputs, err := reader.ReadConflict(ctx, filepath.ToSlash(rel))
		if errors.Is(err, errors.ErrUnsupported) {
			return &diffOpenResult{Warn: i18n.Text("merge.unsupported")}
		}
		if err != nil {
			return &diffOpenResult{Warn: err.Error()}
		}
		return &diffOpenResult{Merge: &inputs, Path: path, MergeView: view, MergeComplete: complete, MergeTarget: buf, MergeVersion: version, MergeGroup: g}
	})
}
func (a *App) showMerge(r *diffOpenResult) {
	if a.EditorGroup != r.MergeGroup || a.EditorGroup.ActiveFilePath() != r.Path || a.EditorGroup.ActiveBuffer() != r.MergeTarget || r.MergeTarget.Version() != r.MergeVersion {
		return
	}
	if !a.EditorGroup.OpenMerge(*r.Merge, r.MergeView, a.confirmMergeEdit) {
		a.StatusWarn(i18n.Text("merge.unsupported"))
	} else if r.MergeComplete {
		a.completeMerge()
	}
}

// Capture the document at open. Resolving its last marker while Git is
// reading the index must still leave Complete Merge available.
func (a *App) detectTextConflict() {
	g := a.EditorGroup
	if g == nil || a.Settings.Editor.IsGitGutterEnabled() || g.MergeEditor() != nil || !g.HasTextMerge() {
		return
	}
	path := g.ActiveFilePath()
	if !filepath.IsAbs(path) {
		return
	}
	apply := g.BeginFileConflictCheck()
	source := a.Repository.repositorySource(filepath.Dir(path))
	task := NewTask[bool](a, asynctask.TaskOptions{})
	task.Schedule(func(ctx context.Context) (bool, error) {
		ctx, cancel := context.WithTimeout(ctx, repositoryStatusTimeout)
		defer cancel()
		repo, err := source.resolve(ctx)
		if err != nil {
			return false, err
		}
		reader, ok := repo.(scm.ConflictReader)
		if !ok {
			return false, nil
		}
		rel, err := filepath.Rel(repo.Root(), path)
		if err != nil {
			return false, err
		}
		_, err = reader.ConflictIdentity(ctx, filepath.ToSlash(rel))
		if errors.Is(err, errors.ErrUnsupported) {
			return false, nil
		}
		return err == nil, err
	}, func(conflicted bool, err error) {
		a.releaseTask(task)
		if err == nil {
			apply(conflicted)
		}
	})
}

func (a *App) confirmMergeEdit(apply func()) {
	a.ShowConfirmDialog(i18n.Text("merge.confirm"), []string{i18n.Text("general.cancel"), i18n.Text("general.replace")}, []func(){a.DismissDialog, func() { a.DismissDialog(); apply() }})
}
func (a *App) mergeAction(id string) {
	g := a.EditorGroup
	if g == nil {
		return
	}
	switch id {
	case "view", "actions":
		rect := g.ContentRect()
		a.mergeToolbarAction(id, rect.X+1, rect.Y+1)
	case "next":
		g.NavigateMerge(1)
	case "previous":
		g.NavigateMerge(-1)
	case "complete":
		if g.MergeEditor() == nil && g.HasTextMerge() {
			a.openMergeView(config.MergeText, true)
			return
		}
		a.completeMerge()
	default:
		if m := g.MergeEditor(); m != nil && m.View != config.MergeText {
			m.ApplyAction(id)
		}
	}
}
func (a *App) completeMerge() {
	g := a.EditorGroup
	m := g.MergeEditor()
	if m == nil || !m.CanComplete() {
		a.StatusWarn(i18n.Text("merge.unresolved"))
		return
	}
	path := g.ActiveFilePath()
	root, _ := a.Repository.RepositoryForPath(path)
	if root == "" {
		root = filepath.Dir(path)
	}
	source := a.Repository.repositorySource(root)
	buf := g.ActiveBuffer()
	version, identity := buf.Version(), m.Identity
	active := func() bool {
		return a.EditorGroup == g && g.ActiveFilePath() == path && g.ActiveBuffer() == buf && g.MergeEditor() == m
	}
	if a.mergeCompletion == nil {
		a.mergeCompletion = NewTask[mergeStageTarget](a, asynctask.TaskOptions{})
	}
	if a.mergeCompletion.Pending() {
		return
	}
	a.mergeCompletion.Schedule(func(ctx context.Context) (mergeStageTarget, error) {
		return prepareMergeStage(ctx, source, path, identity)
	}, func(target mergeStageTarget, err error) {
		if !active() || buf.Version() != version {
			return
		}
		if err != nil {
			a.StatusWarn(err.Error())
			return
		}
		a.saveFile(func() {
			if !active() || !m.CanComplete() {
				return
			}
			saved, err := os.Stat(path)
			if err != nil {
				a.StatusError(err.Error())
				return
			}
			a.mergeCompletion.Schedule(func(ctx context.Context) (mergeStageTarget, error) {
				return target, target.stageSaved(ctx, identity, path, saved)
			}, func(_ mergeStageTarget, err error) {
				if err != nil {
					a.StatusError(err.Error())
					return
				}
				a.finishFileMerge(path, identity)
			})
		})
	})
}

func (a *App) finishFileMerge(path, identity string) {
	if a.diffOpenWorktreePath == path {
		a.cancelPendingDiff()
	}
	if a.gitGutterTask != nil {
		a.gitGutterTask.Stop()
	}
	for _, g := range a.editorGroups() {
		g.FinishFileMerge(path, identity)
	}
	a.RequestGitGutterForActiveFile()
	a.Changes.applied(nil)
}

type mergeStageTarget struct {
	reader scm.ConflictReader
	stager scm.Staging
	rel    string
}

func prepareMergeStage(ctx context.Context, source repositorySource, path, identity string) (mergeStageTarget, error) {
	ctx, cancel := context.WithTimeout(ctx, repositoryStatusTimeout)
	defer cancel()
	repo, err := source.resolve(ctx)
	if err != nil {
		return mergeStageTarget{}, err
	}
	reader, ok := repo.(scm.ConflictReader)
	stager, canStage := repo.(scm.Staging)
	rel, err := filepath.Rel(repo.Root(), path)
	if !ok || !canStage || err != nil {
		return mergeStageTarget{}, errors.ErrUnsupported
	}
	target := mergeStageTarget{reader: reader, stager: stager, rel: filepath.ToSlash(rel)}
	return target, target.check(ctx, identity)
}

func (target mergeStageTarget) stageSaved(ctx context.Context, identity, path string, saved os.FileInfo) error {
	ctx, cancel := context.WithTimeout(ctx, repositoryStatusTimeout)
	defer cancel()
	if err := target.check(ctx, identity); err != nil {
		return err
	}
	now, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(now, saved) || now.Size() != saved.Size() || !now.ModTime().Equal(saved.ModTime()) {
		return errors.New(i18n.Text("merge.changed"))
	}
	return target.stager.Stage(ctx, []string{target.rel})
}

func (t mergeStageTarget) check(ctx context.Context, identity string) error {
	got, err := t.reader.ConflictIdentity(ctx, t.rel)
	if err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	if err != nil || got != identity {
		return errors.New(i18n.Text("merge.changed"))
	}
	return nil
}

func (a *App) openSelectedMerge() {
	dir, change, ok := a.Changes.SelectedFile()
	if !ok || change.Kind != scm.Conflicted {
		return
	}
	if err := a.EditorGroup.OpenFile(filepath.Join(dir, change.Path)); err != nil {
		a.StatusError(err.Error())
		return
	}
	a.FocusEditorIfEnabled()
	a.OpenMergeEditor()
}
func (a *App) setMergeDefault() {
	a.ShowSelectDialog(i18n.Text("merge.setting"), mergeViewItems(), func(id string) { a.Settings.Editor.MergeConflictView = id; a.SaveAndApplySettings() }, nil)
}
func (a *App) registerMergeCommands() {
	for _, item := range mergeViewItems() {
		a.Reg.Register(command.Command{ID: mergeLayoutCommand[item.ID], Title: item.Label, PaletteHidden: true, Handler: func() {
			a.cancelPendingDiff()
			g := a.EditorGroup
			if g == nil {
				return
			}
			if g.SwitchMergeView(item.ID) || item.ID == config.MergeText {
				return
			}
			a.openMergeView(item.ID, false)
		}})
	}
	for _, pos := range toolbarPositions() {
		a.Reg.Register(command.Command{ID: "merge." + pos.dock, Title: i18n.Format("merge.dockTitle", i18n.Args{"corner": pos.label}), PaletteHidden: true, Handler: func() {
			a.Settings.Editor.MergeToolbarPosition = pos.setting
			a.SaveAndApplySettings()
		}})
	}
	a.Reg.Register(command.Command{ID: "changes.openMergeEditor", Title: i18n.Text("merge.openSelected"), Handler: a.openSelectedMerge, PaletteHidden: true})
	a.Reg.Register(command.Command{ID: "merge.openEditor", Title: i18n.Text("merge.open"), Handler: a.OpenMergeEditor, PaletteWhen: func() bool { return a.EditorGroup != nil && a.EditorGroup.HasTextMerge() }})
	a.Reg.Register(command.Command{ID: "options.mergeConflictView", Title: i18n.Text("merge.setting"), Handler: a.setMergeDefault})
	for _, c := range []struct{ id, title string }{
		{"focusNext", i18n.Text("merge.focusNext")}, {"incoming", i18n.Text("merge.chooseIncoming")}, {"current", i18n.Text("merge.chooseCurrent")}, {"swap", i18n.Text("merge.swap")}, {"neither", i18n.Text("merge.neither")}, {"manual", i18n.Text("merge.manual")}, {"next", i18n.Text("merge.next")}, {"previous", i18n.Text("merge.previous")}, {"view", i18n.Text("merge.changeView")}, {"actions", i18n.Text("merge.actions")}, {"complete", i18n.Text("merge.complete")},
	} {
		a.Reg.Register(command.Command{ID: "merge." + c.id, Title: c.title, PaletteWhen: func() bool {
			if a.EditorGroup == nil {
				return false
			}
			if m := a.EditorGroup.MergeEditor(); m != nil && m.View != config.MergeText {
				return true
			}
			switch c.id {
			case "view", "actions", "previous", "next", "complete":
				return a.EditorGroup.HasTextMerge()
			}
			return false
		}, Handler: func() { a.mergeAction(c.id) }})
	}
}

func (a *App) mergeToolbarCorner() ui.ToolbarCorner {
	for _, pos := range toolbarPositions() {
		if a.Settings.Editor.MergeToolbarPosition == pos.setting {
			return pos.corner
		}
	}
	return ui.ToolbarTopRight
}

func (a *App) mergeToolbarAction(id string, x, y int) {
	if id != "view" && id != "actions" {
		a.mergeAction(id)
		return
	}
	g := a.EditorGroup
	if g == nil {
		return
	}
	view, count, complete := g.MergeToolbarState()
	if view == "" {
		return
	}
	layouts := []ui.ContextMenuItem{
		{Label: i18n.Text("merge.text"), Command: mergeLayoutCommand[config.MergeText], Checked: menuChecked(view == config.MergeText)},
		{Label: i18n.Text("merge.twoShort"), Command: mergeLayoutCommand[config.MergeTwo], Checked: menuChecked(view == config.MergeTwo)},
		{Label: i18n.Text("merge.threeShort"), Command: mergeLayoutCommand[config.MergeThree], Checked: menuChecked(view == config.MergeThree)},
	}
	if id == "view" {
		openContextMenu(a, layouts, x, y)
		return
	}
	navDisabled := count == 0 && view == config.MergeText
	items := []ui.ContextMenuItem{
		{Label: i18n.Text("merge.view"), Submenu: layouts},
		{Label: i18n.Text("merge.previous"), Command: "merge.previous", Disabled: navDisabled},
		{Label: i18n.Text("merge.next"), Command: "merge.next", Disabled: navDisabled},
	}
	if view != config.MergeText {
		items = append(items, ui.MenuSep())
		for _, cmd := range []string{"merge.incoming", "merge.current", "merge.swap", "merge.neither", "merge.manual", "merge.focusNext"} {
			if c, ok := a.Reg.Get(cmd); ok {
				items = append(items, ui.ContextMenuItem{Command: cmd, Label: c.Title})
			}
		}
	}
	var positions []ui.ContextMenuItem
	for _, p := range toolbarPositions() {
		positions = append(positions, ui.ContextMenuItem{Label: p.label, Command: "merge." + p.dock, Checked: menuChecked(a.Settings.Editor.MergeToolbarPosition == p.setting)})
	}
	items = append(items, ui.MenuSep(), ui.ContextMenuItem{Label: i18n.Text("merge.complete"), Command: "merge.complete", Disabled: !complete}, ui.ContextMenuItem{Label: i18n.Text("merge.position"), Submenu: positions})
	openContextMenu(a, items, x, y)
}
