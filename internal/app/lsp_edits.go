package app

import (
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func (a *App) workspaceTextEdits(edit *lsp.WorkspaceEdit) ([]lsp.FileEdits, bool) {
	batches, err := edit.TextEdits()
	if errors.Is(err, lsp.ErrFileOperations) {
		a.StatusWarn(i18n.Text("status.unsupportedWorkspaceEdit"))
		return nil, false
	}
	return batches, true
}

func (a *App) ApplyWorkspaceEdit(edit *lsp.WorkspaceEdit) {
	a.applyRename(edit, nil)
}

func (a *App) applyRenameResult(v *RenameResult) {
	if v.source.editCurrent(a) {
		a.applyRename(v.Edit, v.open)
	}
}

func (a *App) applyRename(edit *lsp.WorkspaceEdit, open map[string]codeActionBufferSnapshot) {
	batches, ok := a.workspaceTextEdits(edit)
	if !ok || len(batches) == 0 || (open != nil && !a.editBuffersCurrent(batches, open)) {
		return
	}
	a.applyWorkspaceEditBatches(batches, true)
}

func hasNegativeLine(edits []lsp.TextEdit) bool {
	return slices.ContainsFunc(edits, func(edit lsp.TextEdit) bool {
		return edit.Range.Start.Line < 0 || edit.Range.End.Line < 0
	})
}

func (a *App) applyWorkspaceEditBatches(batches []lsp.FileEdits, rename bool) (int, bool) {
	// Checked for every file up front: batches apply one file at a time.
	for _, batch := range batches {
		if hasNegativeLine(batch.Edits) {
			a.StatusWarn(i18n.Text("status.workspaceEditNotApplied"))
			return 0, false
		}
	}
	currentPath := a.EditorGroup.ActiveFilePath()

	if buf := a.editorBuffer(); a.completion.fallback != nil && buf != nil {
		before := slices.Clone(buf.Lines)
		a.completion.flushAccepted()
		if a.editorBuffer() != buf {
			a.StatusWarn(i18n.Text("status.workspaceEditNotApplied"))
			return 0, false
		}
		after := buf.Lines
		// The workspace edit still addresses the text before acceptance.
		for _, batch := range batches {
			if URIToPath(batch.URI) != currentPath {
				continue
			}
			for _, edit := range batch.Edits {
				start, end := edit.Range.Start.Line, edit.Range.End.Line
				if len(before) != len(after) || start < 0 || end < start || end >= len(before) || !slices.Equal(before[start:end+1], after[start:end+1]) {
					a.StatusWarn(i18n.Text("status.workspaceEditNotApplied"))
					return 0, false
				}
			}
		}
	}

	files := make(map[string]bool)
	allApplied := true
	saveFailed := false
	for _, batch := range batches {
		path := URIToPath(batch.URI)
		// Reloading a clean tab would discard the disk baseline and invalidate edit ranges.
		if err := a.EditorGroup.OpenFileForNavigation(path); err != nil {
			a.StatusWarn(err.Error())
			allApplied = false
			continue
		}
		if !a.EditorGroup.IsActiveEditableFile(path) {
			a.StatusWarn(i18n.Text("status.workspaceEditNotApplied"))
			allApplied = false
			continue
		}
		files[path] = true
		a.ApplyTextEdits(batch.Edits)

		if buf := a.EditorGroup.ActiveBuffer(); rename && a.Settings.LSP.SaveOnRename && buf != nil && !buf.ReadOnlyOnDisk {
			if buf.DiskChanged(path) {
				a.StatusWarn(i18n.Format("status.changedOnDiskYouHaveUnsavedChanges", i18n.Args{"name": filepath.Base(path)}))
				saveFailed = true
				continue
			}
			if !a.EditorGroup.Save() {
				saveFailed = true
				continue
			}
			_, lang := a.editorPathLang()
			a.afterFileSave(path, lang)
		}
	}

	_ = a.EditorGroup.OpenFileForNavigation(currentPath)
	if rename && !saveFailed && len(files) > 0 {
		a.StatusNotify(i18n.Format("status.renamedAcrossFileS", i18n.Args{"filesCount": len(files)}))
	}
	return len(files), allApplied
}

func (a *App) ApplyTextEdits(edits []lsp.TextEdit) {
	if !a.EditorGroup.IsEditorActive() && !a.EditorGroup.IsActiveEditableFile(a.EditorGroup.ActiveFilePath()) {
		return
	}
	if hasNegativeLine(edits) {
		a.StatusWarn(i18n.Text("status.workspaceEditNotApplied"))
		return
	}
	if len(edits) > 0 && a.EditorGroup.IsMultiCursorActive() {
		a.EditorGroup.CollapseMultiCursor()
	}
	a.applyRuneTextEdits(runeTextEdits(a.EditorGroup.Editor.Buf.Lines, edits), nil)
}

func sortTextEdits(edits []lsp.TextEdit) {
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].Range.Start.Line != edits[j].Range.Start.Line {
			return edits[i].Range.Start.Line > edits[j].Range.Start.Line
		}
		return edits[i].Range.Start.Character > edits[j].Range.Start.Character
	})
}

// Reverse equal-position groups so descending application preserves LSP array order.
func reverseSamePositionTextEdits(edits []lsp.TextEdit) {
	for start := 0; start < len(edits); {
		end := start + 1
		for end < len(edits) && edits[end].Range.Start == edits[start].Range.Start {
			end++
		}
		slices.Reverse(edits[start:end])
		start = end
	}
}

// Edits are applied bottom up. Inside a replacement keep the old position
// where possible, even for a formatter that replaces the entire document.
func positionAfterEdits(pos lsp.Position, edits []lsp.TextEdit) lsp.Position {
	for _, edit := range edits {
		start, end := edit.Range.Start, edit.Range.End
		if pos.Line < start.Line || pos.Line == start.Line && pos.Character < start.Character {
			continue
		}
		lines := strings.Count(edit.NewText, "\n")
		last := edit.NewText[strings.LastIndexByte(edit.NewText, '\n')+1:]
		after := lsp.Position{Line: start.Line + lines, Character: len([]rune(last))}
		if lines == 0 {
			after.Character += start.Character
		}
		switch {
		case pos.Line < end.Line || pos.Line == end.Line && pos.Character < end.Character:
			if pos.Line > after.Line || pos.Line == after.Line && pos.Character > after.Character {
				pos = after
			}
		case pos.Line == end.Line:
			pos = lsp.Position{Line: after.Line, Character: after.Character + pos.Character - end.Character}
		default:
			pos.Line += after.Line - end.Line
		}
	}
	return pos
}

func (a *App) applyRuneTextEdits(edits []lsp.TextEdit, cursor *lsp.Position) {
	editor := a.EditorGroup.Editor
	keepColumnVisible := cursor == nil && editor.ShouldTrackCursorColumn()
	sortTextEdits(edits)
	reverseSamePositionTextEdits(edits)

	// One undo step for the whole batch: a rename, a format or a code action
	// is a single change, not one per edited range (#876).
	if editor.Undo != nil {
		before := editPosition(editor)
		editor.Undo.BeginTransaction()
		defer func() { editor.Undo.EndTransactionAt(before, editPosition(editor)) }()
	}
	for _, edit := range edits {
		sl, sc := edit.Range.Start.Line, edit.Range.Start.Character
		el, ec := edit.Range.End.Line, edit.Range.End.Character

		if sl != el || sc != ec {
			editor.ExecCommand(&undo.DeleteSelectionCommand{
				StartLine: sl, StartCol: sc,
				EndLine: el, EndCol: ec,
			})
		}
		if edit.NewText != "" {
			suffix := ""
			if sl < len(editor.Buf.Lines) {
				runes := []rune(editor.Buf.Lines[sl])
				if sc < len(runes) {
					suffix = string(runes[sc:])
				}
			}
			editor.ExecCommand(&undo.PasteCommand{
				Line: sl, Col: sc,
				Text: edit.NewText, Suffix: suffix,
			})
		}
	}
	if cursor == nil {
		adjust := func(line, col int) (int, int) {
			pos := lsp.Position{Line: line, Character: col}
			// A final newline added at the cursor belongs after it.
			pos = positionAfterEdits(pos, slices.DeleteFunc(slices.Clone(edits), func(e lsp.TextEdit) bool {
				return col > 0 && e.Range.Start == pos && e.Range.End == pos && strings.HasPrefix(e.NewText, "\n")
			}))
			return editor.Buf.ClampPosition(pos.Line, pos.Character)
		}
		editor.Cursor.Line, editor.Cursor.Col = adjust(editor.Cursor.Line, editor.Cursor.Col)
		if sel := editor.Selection; sel != nil && sel.Active {
			sel.Anchor.Line, sel.Anchor.Col = adjust(sel.Anchor.Line, sel.Anchor.Col)
		}
	} else {
		editor.Cursor.Line, editor.Cursor.Col = cursor.Line, cursor.Character
		a.EditorGroup.ScrollToCursor()
	}
	editor.FlushOnChange()
	if keepColumnVisible {
		editor.RevealCursorColumn()
	}
}
