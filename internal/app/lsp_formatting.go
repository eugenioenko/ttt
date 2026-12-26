package app

import (
	"cmp"
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"

	"github.com/gdamore/tcell/v3"
)

func (a *App) editorTabSize() (int, bool) {
	tabSize := a.Settings.Editor.TabSize
	insertSpaces := a.Settings.Editor.InsertSpaces
	if a.EditorGroup.Editor != nil && a.EditorGroup.Editor.TabSize > 0 {
		tabSize = a.EditorGroup.Editor.TabSize
		insertSpaces = !a.EditorGroup.Editor.UseTabs
	}
	return tabSize, insertSpaces
}

func (a *App) RequestFormatting(path, lang string) {
	a.requestFormatting(path, lang, nil)
}

func (a *App) RequestRangeFormatting(path, lang string, startLine, startCol, endLine, endCol int) {
	a.requestFormatting(path, lang, &lsp.Range{
		Start: lsp.Position{Line: startLine, Character: a.lspColumn(path, startLine, startCol)},
		End:   lsp.Position{Line: endLine, Character: a.lspColumn(path, endLine, endCol)},
	})
}

func (a *App) requestFormatting(path, lang string, selection *lsp.Range) {
	source, ok := a.primaryEdit(path, lang, false)
	if !ok {
		return
	}
	tabSize, insertSpaces := a.editorTabSize()
	go func() {
		client := source.editClient(a)
		if client == nil {
			return
		}
		var edits []lsp.TextEdit
		var err error
		if selection == nil {
			edits, err = client.Formatting(FileURI(path), tabSize, insertSpaces)
		} else {
			edits, err = client.RangeFormatting(FileURI(path), *selection, tabSize, insertSpaces)
		}
		if err != nil {
			slog.Error("lsp formatting", "err", err)
			return
		}
		if len(edits) > 0 {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&FormattingResult{
				source: source, Edits: edits,
			}))
		}
	}()
}

func (a *App) FormatOnSave(path, lang string) {
	source, ok := a.primaryEdit(path, lang, true)
	if !ok {
		return
	}
	client := source.editClient(a)
	if client == nil {
		return
	}
	tabSize, insertSpaces := a.editorTabSize()
	edits, err := client.Formatting(FileURI(path), tabSize, insertSpaces)
	if err != nil {
		slog.Error("lsp formatOnSave", "err", err)
		return
	}
	if len(edits) > 0 && source.editCurrent(a) {
		a.applyLSPFormatting(edits)
	}
}

// applyFormattingResult applies a formatting result to the file the server
// formatted. A result that arrives for another file, or for a buffer that
// changed while the server was formatting, is dropped: applying it would
// write the edits into the file the user is looking at instead (#876).
func (a *App) applyFormattingResult(v *FormattingResult) {
	editor := a.EditorGroup.Editor
	if editor == nil || len(v.Edits) == 0 {
		return
	}
	path, _ := a.editorPathLang()
	if path != v.source.targets[0].path {
		a.StatusWarn(i18n.Format("status.formatFileClosed", i18n.Args{"filename": filepath.Base(v.source.targets[0].path)}))
		return
	}
	if v.source.buf == nil || editor.Buf != v.source.buf {
		a.StatusWarn(i18n.Text("status.formatFileReopened"))
		return
	}
	if hasNegativeLine(v.Edits) {
		a.StatusWarn(i18n.Text("status.workspaceEditNotApplied"))
		return
	}
	if editor.Buf.Version() == v.source.version {
		a.completion.flushAccepted()
	}
	if a.editorBuffer() != v.source.buf || v.source.buf.Version() != v.source.version {
		a.StatusWarn(i18n.Text("status.formatFileChanged"))
		return
	}
	if v.source.editCurrent(a) {
		a.applyLSPFormatting(v.Edits)
	}
}

// applyLSPFormatting splits edits that replace whole blocks into small ones, so
// that the cursor moves with the code around it.
func (a *App) applyLSPFormatting(edits []lsp.TextEdit) {
	if hasNegativeLine(edits) {
		a.StatusWarn(i18n.Text("status.workspaceEditNotApplied"))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), minimalEditsTimeout)
	defer cancel()
	buf := a.EditorGroup.Editor.Buf
	edits = runeTextEdits(buf.Lines, edits)
	// Small edits from touching ranges can share a position, where order counts.
	slices.SortStableFunc(edits, func(a, b lsp.TextEdit) int {
		return cmp.Or(cmp.Compare(a.Range.Start.Line, b.Range.Start.Line), cmp.Compare(a.Range.Start.Character, b.Range.Start.Character))
	})
	var minimal []lsp.TextEdit
	for _, edit := range edits {
		start, end := edit.Range.Start, edit.Range.End
		del := undo.DeleteSelectionCommand{StartLine: start.Line, StartCol: start.Character, EndLine: end.Line, EndCol: end.Character}
		removed := del.ComputeDeleted(buf)
		edit.NewText = strings.ReplaceAll(edit.NewText, "\r\n", "\n")
		if removed == "" || edit.NewText == "" {
			minimal = append(minimal, edit)
			continue
		}
		minimal = append(minimal, minimalEdits(ctx, start, removed, edit.NewText)...)
	}
	a.applyFormattingEdits(minimal)
}
