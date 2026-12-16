package app

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

// handleRoslynFixAllCodeAction asks which scope the fix-all action should run
// in, then resolves that flavor with the server and applies the resulting
// workspace edit.
func (a *App) handleRoslynFixAllCodeAction(source *CodeActionsResult, command lsp.Command, notify bool) {
	data, ok := roslynResolveData(command)
	if !ok || len(data.FixAllFlavors) == 0 {
		a.StatusWarn(i18n.Text("status.noCodeActionsAvailable"))
		return
	}
	items := make([]widgets.SelectItem, len(data.FixAllFlavors))
	for i, flavor := range data.FixAllFlavors {
		items[i] = widgets.SelectItem{ID: flavor, Label: flavor}
	}
	title := command.Title
	if title == "" {
		title = i18n.Text("command.codeActions")
	}
	a.ShowSelectDialog(title, items, func(scope string) {
		a.resolveRoslynFixAll(source, command, scope, notify)
	}, nil)
}

func (a *App) resolveRoslynFixAll(source *CodeActionsResult, command lsp.Command, scope string, notify bool) {
	if len(command.Arguments) == 0 {
		a.StatusWarn(i18n.Text("status.noCodeActionsAvailable"))
		return
	}
	data := command.Arguments[0]
	if !source.current(a) {
		return
	}
	a.roslynResolveTask().Schedule(func(ctx context.Context) (*lsp.CodeAction, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return source.client.ResolveFixAllCodeAction(command.Title, data, scope)
	}, func(action *lsp.CodeAction, err error) {
		a.handleCodeActionResolved(source, action, err, notify)
	})
}

// handleRoslynNestedCodeAction presents the nested actions Roslyn put on a
// top-level action and resolves the selected one.
func (a *App) handleRoslynNestedCodeAction(source *CodeActionsResult, command lsp.Command, notify bool) {
	data, ok := roslynResolveData(command)
	single := len(data.NestedCodeActions) == 1
	data.NestedCodeActions = slices.DeleteFunc(applicableCodeActions(data.NestedCodeActions, true), func(action lsp.CodeAction) bool { return !source.owns(action.Edit) })
	if !ok || len(data.NestedCodeActions) == 0 {
		a.StatusWarn(i18n.Text("status.noCodeActionsAvailable"))
		return
	}
	if single {
		a.resolveCodeAction(source, data.NestedCodeActions[0], notify)
		return
	}
	items := make([]widgets.SelectItem, len(data.NestedCodeActions))
	for i, action := range data.NestedCodeActions {
		title := action.Title
		if title == "" && action.Command != nil {
			title = action.Command.Title
		}
		items[i] = widgets.SelectItem{ID: strconv.Itoa(i), Label: title}
	}
	title := data.UniqueIdentifier
	if title == "" {
		title = i18n.Text("command.codeActions")
	}
	a.ShowSelectDialog(title, items, func(id string) {
		i, err := strconv.Atoi(id)
		if err != nil || i < 0 || i >= len(data.NestedCodeActions) {
			return
		}
		a.resolveCodeAction(source, data.NestedCodeActions[i], notify)
	}, nil)
}

// resolveCodeAction applies an action that already carries its edit, or
// asks the server for it first. Roslyn returns nested leaf actions unresolved.
func (a *App) resolveCodeAction(source *CodeActionsResult, action lsp.CodeAction, notify bool) {
	if action.Edit != nil || action.Command != nil || len(action.Data) == 0 {
		a.applyResolvedCodeAction(source, action, notify)
		return
	}
	if !source.current(a) {
		return
	}
	a.roslynResolveTask().Schedule(func(ctx context.Context) (*lsp.CodeAction, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return source.client.ResolveCodeAction(action)
	}, func(action *lsp.CodeAction, err error) {
		a.handleCodeActionResolved(source, action, err, notify)
	})
}

func (a *App) roslynResolveTask() *asynctask.Task[*lsp.CodeAction] {
	if a.roslynResolve == nil {
		a.roslynResolve = NewTask[*lsp.CodeAction](a, asynctask.TaskOptions{})
	}
	return a.roslynResolve
}

func (a *App) handleCodeActionResolved(source *CodeActionsResult, action *lsp.CodeAction, err error, notify bool) {
	if !source.current(a) {
		return
	}
	if err != nil {
		a.StatusWarn(err.Error())
		return
	}
	var resolved lsp.CodeAction
	if action != nil {
		resolved = *action
	}
	a.applyResolvedCodeAction(source, resolved, notify)
}

func (a *App) applyResolvedCodeAction(source *CodeActionsResult, action lsp.CodeAction, notify bool) {
	if !source.current(a) {
		return
	}
	if !source.owns(action.Edit) {
		a.StatusWarn(i18n.Format("lsp.actionEditRejected", i18n.Args{"server": source.target.Server}))
		return
	}
	if action.Disabled != nil || (action.Edit == nil && action.Command == nil) {
		a.StatusWarn(i18n.Text("status.noCodeActionsAvailable"))
		return
	}
	applied := false
	if action.Edit != nil {
		var ok bool
		applied, ok = a.applyInteractiveCodeActionEdit(source.Path, action.Edit, source.OpenBuffers)
		if !ok {
			return
		}
		if applied {
			a.StatusNotify(i18n.Text("status.codeActionApplied"))
		}
	}
	if action.Command != nil && action.Command.Command != "" {
		// A result that outlived its request must not run against another
		// file's editor, so drop it like a stale edit.
		if a.EditorGroup.ActiveFilePath() != source.Path {
			return
		}
		a.executeCodeActionCommand(source, *action.Command, notify && !applied)
	}
}

func roslynResolveData(command lsp.Command) (lsp.RoslynCodeActionResolveData, bool) {
	var data lsp.RoslynCodeActionResolveData
	if len(command.Arguments) == 0 {
		return data, false
	}
	if err := json.Unmarshal(command.Arguments[0], &data); err != nil {
		return data, false
	}
	return data, true
}
