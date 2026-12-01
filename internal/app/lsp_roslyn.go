package app

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/widgets"
)

// handleRoslynFixAllCodeAction asks which scope the fix-all action should run
// in, then resolves that flavor with the server and applies the resulting
// workspace edit.
func (a *App) handleRoslynFixAllCodeAction(server, path string, command lsp.Command, notify bool) {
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
		a.resolveRoslynFixAll(server, path, command, scope, notify)
	}, nil)
}

func (a *App) resolveRoslynFixAll(server, path string, command lsp.Command, scope string, notify bool) {
	if len(command.Arguments) == 0 {
		a.StatusWarn(i18n.Text("status.noCodeActionsAvailable"))
		return
	}
	data := command.Arguments[0]
	workDir := a.lspWorkDirForServer(path, server)
	openBuffers := a.snapshotCodeActionBuffers()
	a.roslynResolveTask().Schedule(func(ctx context.Context) (*lsp.CodeAction, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		client, err := a.codeActionClient(server, workDir)
		if err != nil {
			return nil, err
		}
		return client.ResolveFixAllCodeAction(command.Title, data, scope)
	}, func(action *lsp.CodeAction, err error) {
		a.handleCodeActionResolved(server, path, openBuffers, action, err, notify)
	})
}

// handleRoslynNestedCodeAction presents the nested actions Roslyn put on a
// top-level action and resolves the selected one.
func (a *App) handleRoslynNestedCodeAction(server, path string, command lsp.Command, notify bool) {
	data, ok := roslynResolveData(command)
	if !ok || len(data.NestedCodeActions) == 0 {
		a.StatusWarn(i18n.Text("status.noCodeActionsAvailable"))
		return
	}
	if len(data.NestedCodeActions) == 1 {
		a.resolveRoslynCodeAction(server, path, data.NestedCodeActions[0], notify)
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
		a.resolveRoslynCodeAction(server, path, data.NestedCodeActions[i], notify)
	}, nil)
}

// resolveRoslynCodeAction applies an action that already carries its edit, or
// asks the server for it first. Roslyn returns nested leaf actions unresolved.
func (a *App) resolveRoslynCodeAction(server, path string, action lsp.CodeAction, notify bool) {
	if action.Edit != nil || action.Command != nil || len(action.Data) == 0 {
		a.applyResolvedCodeAction(server, path, action, a.snapshotCodeActionBuffers(), notify)
		return
	}
	workDir := a.lspWorkDirForServer(path, server)
	openBuffers := a.snapshotCodeActionBuffers()
	a.roslynResolveTask().Schedule(func(ctx context.Context) (*lsp.CodeAction, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		client, err := a.codeActionClient(server, workDir)
		if err != nil {
			return nil, err
		}
		return client.ResolveCodeAction(action)
	}, func(action *lsp.CodeAction, err error) {
		a.handleCodeActionResolved(server, path, openBuffers, action, err, notify)
	})
}

func (a *App) roslynResolveTask() *asynctask.Task[*lsp.CodeAction] {
	if a.roslynResolve == nil {
		a.roslynResolve = NewTask[*lsp.CodeAction](a, asynctask.TaskOptions{})
	}
	return a.roslynResolve
}

func (a *App) handleCodeActionResolved(server, path string, openBuffers map[string]codeActionBufferSnapshot, action *lsp.CodeAction, err error, notify bool) {
	if err != nil {
		a.StatusWarn(err.Error())
		return
	}
	var resolved lsp.CodeAction
	if action != nil {
		resolved = *action
	}
	a.applyResolvedCodeAction(server, path, resolved, openBuffers, notify)
}

func (a *App) applyResolvedCodeAction(server, path string, action lsp.CodeAction, openBuffers map[string]codeActionBufferSnapshot, notify bool) {
	if action.Edit == nil && action.Command == nil {
		a.StatusWarn(i18n.Text("status.noCodeActionsAvailable"))
		return
	}
	applied := false
	if action.Edit != nil {
		var ok bool
		applied, ok = a.applyInteractiveCodeActionEdit(path, action.Edit, openBuffers)
		if !ok {
			return
		}
		if applied {
			a.StatusNotify(i18n.Text("status.codeActionApplied"))
		}
	}
	if action.Command != nil {
		// A result that outlived its request must not run against another
		// file's editor, so drop it like a stale edit.
		if a.EditorGroup.ActiveFilePath() != path {
			return
		}
		a.executeCodeActionCommand(server, path, *action.Command, notify && !applied)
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
