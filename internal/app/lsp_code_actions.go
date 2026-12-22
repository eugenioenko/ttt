package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

func (a *App) RunCodeActionsOnSave(path, lang string) {
	if len(a.Settings.LSP.CodeActionsOnSave) == 0 {
		return
	}
	ctx, cancel := lsp.WithRequestTimeout(context.Background())
	defer cancel()
	a.runCodeActionsOnSave(ctx, path, lang)
}

func (a *App) runCodeActionsOnSave(ctx context.Context, path, lang string) {
	// All alternatives in a reply address the same document version.
	// Request the next kind only after syncing the previous edit.
	for _, kind := range a.Settings.LSP.CodeActionsOnSave {
		if ctx.Err() != nil {
			return
		}
		if kind == "" {
			continue
		}
		source, ok := a.primaryEdit(path, lang, true)
		if !ok {
			return
		}
		client := source.editClientContext(ctx, a)
		if client == nil {
			return
		}
		lineCount := len(source.buf.Lines)
		edit := waitForSaveAction(ctx, func() *lsp.WorkspaceEdit {
			return requestCodeActionEdit(ctx, client, path, kind, lineCount)
		})
		if ctx.Err() != nil || !source.editCurrent(a) {
			return
		}
		if edit != nil {
			a.applyCodeActionEdit(path, edit)
		}
	}
}

// A blocked transport write can outlive ctx until the LSP write timer fires.
// Keep the UI wait bounded and let the worker discard any late result.
func waitForSaveAction(ctx context.Context, request func() *lsp.WorkspaceEdit) *lsp.WorkspaceEdit {
	result := make(chan *lsp.WorkspaceEdit, 1)
	go func() { result <- request() }()
	select {
	case edit := <-result:
		return edit
	case <-ctx.Done():
		return nil
	}
}

func (a *App) applyCodeActionResult(v *CodeActionResult) {
	if v.source.editCurrent(a) {
		a.applyCodeActionEdit(v.source.targets[0].path, v.Edit)
	}
}

func (a *App) applyCodeActionEdit(path string, edit *lsp.WorkspaceEdit) {
	batches, ok := a.workspaceTextEdits(edit)
	if !ok {
		return
	}
	for _, batch := range batches {
		if URIToPath(batch.URI) == path && a.EditorGroup.ActiveFilePath() == path {
			a.ApplyTextEdits(batch.Edits)
		}
	}
}

func (a *App) RequestCodeAction(path, lang, kind string) {
	source, ok := a.primaryEdit(path, lang, false)
	if !ok {
		return
	}

	lineCount := len(source.buf.Lines)
	go func() {
		client := source.editClient(a)
		if client == nil {
			return
		}
		if edit := requestCodeActionEdit(context.Background(), client, path, kind, lineCount); edit != nil {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&CodeActionResult{source: source, Edit: edit}))
		}
	}()
}

func requestCodeActionEdit(ctx context.Context, client *lsp.Client, path, kind string, lineCount int) *lsp.WorkspaceEdit {
	fullRange := lsp.Range{End: lsp.Position{Line: lineCount}}
	actions, err := client.CodeActionWithDiagnostics(ctx, FileURI(path), fullRange, []string{kind}, nil)
	if err != nil {
		slog.Error("lsp codeAction", "kind", kind, "err", err)
		return nil
	}
	return pickCodeActionEdit(actions, kind, path)
}

// pickCodeActionEdit returns the first action's edit that ttt can apply. If
// none can, it returns the first one with file operations, so applying it
// reports why nothing changed.
func pickCodeActionEdit(actions []lsp.CodeAction, kind, path string) *lsp.WorkspaceEdit {
	var unsupported *lsp.WorkspaceEdit
	for _, action := range actions {
		if action.Disabled != nil || (action.Kind != kind && !strings.HasPrefix(action.Kind, kind+".")) {
			continue
		}
		batches, err := action.Edit.TextEdits()
		if errors.Is(err, lsp.ErrFileOperations) {
			if unsupported == nil {
				unsupported = action.Edit
			}
			continue
		}
		for _, batch := range batches {
			if URIToPath(batch.URI) == path {
				return action.Edit
			}
		}
	}
	return unsupported
}

func (a *App) applyInteractiveCodeActionEdit(path string, edit *lsp.WorkspaceEdit, openBuffers map[string]codeActionBufferSnapshot) (bool, bool) {
	if a.EditorGroup.ActiveFilePath() != path {
		return false, false
	}
	batches, ok := a.workspaceTextEdits(edit)
	if !ok {
		return false, false
	}
	if len(batches) == 0 {
		return false, true
	}
	if !a.editBuffersCurrent(batches, openBuffers) {
		return false, false
	}
	filesCount, allApplied := a.applyWorkspaceEditBatches(batches, false)
	return filesCount > 0 && allApplied, allApplied
}

func (a *App) editBuffersCurrent(batches []lsp.FileEdits, openBuffers map[string]codeActionBufferSnapshot) bool {
	for _, batch := range batches {
		batchPath := URIToPath(batch.URI)
		captured, wasOpen := openBuffers[batchPath]
		current := a.editorBufferForPath(batchPath)
		if (!wasOpen && current != nil) ||
			(wasOpen && (current != captured.Buffer || current == nil || current.Version() != captured.Version)) {
			return false
		}
	}
	return true
}

func (a *App) snapshotCodeActionBuffers() map[string]codeActionBufferSnapshot {
	snapshots := make(map[string]codeActionBufferSnapshot)
	for _, group := range a.editorGroups() {
		for _, path := range group.OpenFilePaths() {
			if buf := a.editorBufferForPath(path); buf != nil {
				snapshots[path] = codeActionBufferSnapshot{Buffer: buf, Version: buf.Version()}
			}
		}
	}
	return snapshots
}

func (a *App) RequestInteractiveCodeActions() {
	if !a.EditorGroup.IsEditorActive() {
		a.StatusWarn(i18n.Text("status.noActiveEditor"))
		return
	}
	path, lang := a.editorPathLang()
	if path == "" {
		a.StatusWarn(i18n.Text("status.noFileOpen"))
		return
	}
	source := a.documentRead(path, lang)
	if len(source.targets) == 0 {
		if lang != "" {
			a.StatusWarn(i18n.Format("status.languageServerIsNotConfigured", i18n.Args{"lang": lang}))
		}
		return
	}
	if source.buf == nil || a.Root.HasModalOverlay() {
		return
	}
	openBuffers := a.snapshotCodeActionBuffers()
	r := a.currentCodeActionRange(path)
	diagnostics := make(map[string][]lsp.Diagnostic, len(source.targets))
	for _, d := range source.targets {
		diagnostics[d.Server] = a.codeActionDiagnostics(path, d.Server, r)
	}
	if a.roslynResolve != nil {
		a.roslynResolve.Stop()
	}
	if a.interactiveCodeActions == nil {
		a.interactiveCodeActions = NewTask[[]*CodeActionsResult](a, asynctask.TaskOptions{})
	}
	a.interactiveCodeActions.Schedule(func(ctx context.Context) ([]*CodeActionsResult, error) {
		return readProviders(ctx, a, source, nil, func(ctx context.Context, d lspDocumentTarget, c *lsp.Client) (*CodeActionsResult, error) {
			if !c.SupportsCodeActions() {
				return nil, errProviderUnavailable
			}
			actions, err := c.CodeActionWithDiagnostics(ctx, FileURI(path), r, nil, diagnostics[d.Server])
			if err != nil {
				return nil, err
			}
			return &CodeActionsResult{Path: path, Buffer: source.buf, Version: source.version, OpenBuffers: openBuffers,
				target: d, manager: source.manager, client: c, Actions: applicableCodeActions(actions, c.SupportsCodeActionResolve())}, nil
		})
	}, func(groups []*CodeActionsResult, err error) {
		if !source.bufferCurrent(a) || a.currentCodeActionRange(path) != r || a.Root.HasModalOverlay() {
			return
		}
		if err != nil {
			a.StatusWarn(providerStatus(err))
			return
		}
		a.HandleCodeActionsResult(groups...)
	})
}

func (a *App) codeActionDiagnostics(path, server string, requestRange lsp.Range) []lsp.Diagnostic {
	uiDiags := append(
		a.EditorGroup.DiagnosticsForSource(lspDiagnosticsSource(server), path),
		a.EditorGroup.DiagnosticsForSource(lspPullDiagnosticsSource(server), path)...,
	)
	diagnostics := make([]lsp.Diagnostic, 0, len(uiDiags))
	for _, d := range uiDiags {
		start := lsp.Position{Line: d.StartLine, Character: a.lspColumn(path, d.StartLine, d.StartCol)}
		end := lsp.Position{Line: d.EndLine, Character: a.lspColumn(path, d.EndLine, d.EndCol)}
		if !lspRangesIntersect(lsp.Range{Start: start, End: end}, requestRange) {
			continue
		}
		diagnostics = append(diagnostics, lsp.Diagnostic{
			Range:    lsp.Range{Start: start, End: end},
			Severity: int(d.Severity),
			Source:   d.Source,
			Message:  d.Message,
			Code:     d.Code,
		})
	}
	return diagnostics
}

func lspRangesIntersect(a, b lsp.Range) bool {
	compare := func(a, b lsp.Position) int {
		if a.Line < b.Line {
			return -1
		}
		if a.Line > b.Line {
			return 1
		}
		if a.Character < b.Character {
			return -1
		}
		if a.Character > b.Character {
			return 1
		}
		return 0
	}
	if compare(a.Start, a.End) == 0 {
		return compare(b.Start, a.Start) <= 0 && compare(a.Start, b.End) < 0
	}
	if compare(b.Start, b.End) == 0 {
		return compare(a.Start, b.Start) <= 0 && compare(b.Start, a.End) < 0
	}
	return compare(a.Start, b.End) < 0 && compare(b.Start, a.End) < 0
}

func (a *App) currentCodeActionRange(path string) lsp.Range {
	line, col := a.EditorGroup.ActiveCursor()
	startLine, startCol := line, col
	endLine, endCol := line, col
	if active, sl, sc, el, ec := a.EditorGroup.ActiveSelection(); active {
		startLine, startCol, endLine, endCol = sl, sc, el, ec
	}
	return lsp.Range{
		Start: lsp.Position{Line: startLine, Character: a.lspColumn(path, startLine, startCol)},
		End:   lsp.Position{Line: endLine, Character: a.lspColumn(path, endLine, endCol)},
	}
}

func applicableCodeActions(actions []lsp.CodeAction, resolve bool) []lsp.CodeAction {
	var applicable []lsp.CodeAction
	for _, action := range actions {
		if action.Disabled != nil {
			continue
		}
		command := action.Command != nil && action.Command.Command != ""
		deferred := resolve && action.Edit == nil && action.Command == nil && len(action.Data) > 0 && string(action.Data) != "null"
		batches, err := action.Edit.TextEdits()
		if err == nil && (len(batches) > 0 || command || deferred) {
			applicable = append(applicable, action)
		}
	}
	return applicable
}

func (r *CodeActionsResult) current(a *App) bool {
	if r.Path != a.EditorGroup.ActiveFilePath() || r.Buffer == nil || r.Buffer != a.editorBuffer() ||
		r.Buffer.Version() != r.Version || r.manager != a.LspManager {
		return false
	}
	if r.manager == nil {
		return true
	}
	d := r.target
	return a.Settings.LSP.IsEnabled() && d.doc != nil && d.doc.client == r.client &&
		a.lspDocs.targetsCurrent([]lspDocumentTarget{d}) && r.manager.IsCurrentClient(d.Server, d.root, d.doc.client)
}

func (r *CodeActionsResult) owns(edit *lsp.WorkspaceEdit) bool {
	return edit == nil || r.manager == nil || r.manager.OwnsEdit(r.target.Server, *edit)
}

func (a *App) HandleCodeActionsResult(groups ...*CodeActionsResult) {
	type choice struct {
		source *CodeActionsResult
		action lsp.CodeAction
	}
	var choices []choice
	var items []widgets.SelectItem
	for _, group := range groups {
		if group == nil || !group.current(a) {
			continue
		}
		for _, action := range group.Actions {
			if !group.owns(action.Edit) {
				continue
			}
			label := action.Title
			if len(groups) > 1 {
				label = i18n.Format("lsp.actionFromServer", i18n.Args{"server": group.target.Server, "title": label})
			}
			items = append(items, widgets.SelectItem{ID: strconv.Itoa(len(choices)), Label: label})
			choices = append(choices, choice{group, action})
		}
	}
	if len(items) == 0 {
		a.StatusNotify(i18n.Text("status.noCodeActionsAvailable"))
		return
	}
	a.ShowSelectDialog(i18n.Text("command.codeActions"), items, func(id string) {
		i, err := strconv.Atoi(id)
		if err == nil && i >= 0 && i < len(choices) {
			a.resolveCodeAction(choices[i].source, choices[i].action, true)
		}
	}, nil)
}

type codeActionCommandClient interface {
	ExecuteCommand(string, []json.RawMessage) error
	ResolveCodeAction(lsp.CodeAction) (*lsp.CodeAction, error)
	ResolveFixAllCodeAction(string, json.RawMessage, string) (*lsp.CodeAction, error)
}

func (a *App) executeCodeActionCommand(source *CodeActionsResult, command lsp.Command, notify bool) {
	switch command.Command {
	case lsp.RoslynCommandFixAllCodeAction:
		a.handleRoslynFixAllCodeAction(source, command, notify)
	case lsp.RoslynCommandNestedCodeAction:
		a.handleRoslynNestedCodeAction(source, command, notify)
	default:
		rejections := a.lspEditRejections
		go func() {
			err := source.client.ExecuteCommand(command.Command, command.Arguments)
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&CodeActionCommandResult{Err: err, Notify: notify, rejections: rejections}))
		}()
	}
}

func (a *App) postRejectedLSPEdit(server string) {
	_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&taskDelivery{run: func() {
		a.lspEditRejections++
		a.StatusWarn(i18n.Format("lsp.actionEditRejected", i18n.Args{"server": server}))
	}}))
}

func (a *App) handleCodeActionCommandResult(v *CodeActionCommandResult) {
	// workspace/applyEdit has no command ID. Keep a newer rejection visible
	// without attributing it to any particular command.
	if v.Err != nil {
		a.StatusWarn(v.Err.Error())
	} else if v.Notify && v.rejections == a.lspEditRejections {
		a.StatusNotify(i18n.Text("status.codeActionCompleted"))
	}
}
