package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

// Filter before choosing a provider. Different servers can give the same
// insertion different filter text, and one server can offer several overloads.
func completionMatches(items []ui.CompletionItem, sources []CompletionSource, prefix string) []ui.CompletionItem {
	matches := ui.FilterCompletions(items, prefix)
	if len(sources) < 2 || sources[0].client == sources[len(sources)-1].client {
		return matches
	}
	best := make(map[[2]string]int, len(matches))
	for _, item := range matches {
		key := [2]string{item.Label, item.InsertText}
		if i, ok := best[key]; !ok || item.SourceIndex < i {
			best[key] = item.SourceIndex
		}
	}
	return slices.DeleteFunc(matches, func(item ui.CompletionItem) bool {
		i := best[[2]string{item.Label, item.InsertText}]
		return sources[i].client != sources[item.SourceIndex].client
	})
}

func (a *App) ShowAutocomplete(items []ui.CompletionItem, sources []CompletionSource) {
	a.applyCompletionReply(a.currentCompletionTarget(), completionReply{items: items, lspItems: sources})
}

func (a *App) applyCompletionReply(target completionTarget, reply completionReply) {
	if len(reply.items) == 0 || a.currentCompletionTarget() != target {
		return
	}
	items, sources := reply.items, reply.lspItems
	for i := range items {
		items[i].SourceIndex = i
	}
	prefix := a.currentPrefix()
	filtered := completionMatches(items, sources, prefix)
	if len(filtered) == 0 {
		return
	}
	// A refresh with no matches keeps the previous popup and its edit offsets.
	a.completion.lines, a.completion.col = reply.lines, reply.col
	a.CompletionItems = items
	if popup := a.EditorGroup.Autocomplete; popup != nil && a.completion.pathPopup == nil &&
		a.completion.target == target && popup.Selected < len(popup.Items) {
		selected := popup.Items[popup.Selected]
		match := -1
		for i, item := range filtered {
			if selected.SourceIndex < len(a.LspCompletionItems) && item.SourceIndex < len(sources) &&
				a.LspCompletionItems[selected.SourceIndex] == sources[item.SourceIndex] {
				match = i
				break
			}
			if match < 0 && item.Label == selected.Label && item.InsertText == selected.InsertText {
				match = i
			}
		}
		a.LspCompletionItems = sources
		if !reply.automatic {
			popup.OnAutoEnter = nil
		}
		popup.Selected = max(0, match)
		popup.SetItems(filtered)
		return
	}
	a.LspCompletionItems = sources
	a.completion.pathPopup = nil
	a.completion.target = target
	ac := ui.NewAutocompleteWidget(filtered, 0, 0)
	ac.Icons = a.Settings.Appearance.Icons
	accept := func(item ui.CompletionItem, enter *tcell.EventKey) ui.EventResult {
		if a.EditorGroup.Autocomplete != ac {
			return ui.EventConsumed
		}
		if a.currentCompletionTarget() != target {
			a.CloseAutocomplete()
			return ui.EventConsumed
		}
		return a.resolveAndInsert(item, enter)
	}
	ac.OnSelect = func(item ui.CompletionItem) { accept(item, nil) }
	if reply.automatic {
		ac.OnAutoEnter = accept
	}
	ac.OnDismiss = a.CloseAutocomplete
	a.EditorGroup.Autocomplete = ac
}

func repeatsWord(item *lsp.CompletionItem, prefix string, target completionTarget, lines []string, col int) bool {
	if item == nil || prefix == "" || item.Label != prefix || item.Command != nil || len(item.AdditionalTextEdits) > 0 || item.InsertTextFormat == lsp.InsertTextFormatSnippet {
		return false
	}
	if item.TextEdit == nil {
		return item.InsertText == "" || item.InsertText == prefix
	}
	r := lsp.RangeToRunes(lines, item.TextEdit.EffectiveRange())
	return item.TextEdit.NewText == prefix && r.Start.Line == target.line && r.End.Line == target.line && r.Start.Character == target.start && r.End.Character == col
}

func (a *App) RefreshAutocomplete() {
	if target := a.completion.pathPopup; target != nil {
		if a.currentPathCompletionTarget() != *target {
			a.DismissAutocomplete()
		}
		return
	}
	if a.EditorGroup.Autocomplete == nil || len(a.CompletionItems) == 0 {
		return
	}
	if a.currentCompletionTarget() != a.completion.target {
		a.DismissAutocomplete()
		return
	}
	prefix := a.currentPrefix()
	if prefix == "" {
		if !a.isCompletionTrigger(a.charBeforeCursor()) {
			a.DismissAutocomplete()
		}
		return
	}
	filtered := completionMatches(a.CompletionItems, a.LspCompletionItems, prefix)
	if len(filtered) == 0 {
		a.DismissAutocomplete()
		return
	}
	a.EditorGroup.Autocomplete.SetItems(filtered)
}

// isCompletionTrigger reports whether ch is a completion trigger character of
// the active file's language server. Each server has its own: a space that
// triggers TypeScript completions must not open them in Go.
func (a *App) isCompletionTrigger(ch string) bool {
	if ch == "" {
		return false
	}
	path, lang := a.editorPathLang()
	for _, d := range a.lspDocumentTargets(path, lang) {
		if d.doc != nil && slices.Contains(a.LspManager.CompletionTriggerCharacters(d.Server, d.root), ch) {
			return true
		}
	}
	return false
}

func (a *App) identStart() (line, start, col int) {
	if !a.EditorGroup.IsEditorActive() {
		return 0, 0, 0
	}
	editor := a.EditorGroup.Editor
	line = editor.Cursor.Line
	col = editor.Cursor.Col
	if line >= len(editor.Buf.Lines) {
		return 0, 0, 0
	}
	runes := []rune(editor.Buf.Lines[line])
	start = col
	if start > len(runes) {
		start = len(runes)
	}
	for start > 0 && isIdentRune(runes[start-1]) {
		start--
	}
	return line, start, col
}

func (a *App) currentPrefix() string {
	if !a.EditorGroup.IsEditorActive() {
		return ""
	}
	editor := a.EditorGroup.Editor
	line, start, col := a.identStart()
	runes := []rune(editor.Buf.Lines[line])
	if col > len(runes) {
		col = len(runes)
	}
	if start > col {
		return ""
	}
	return string(runes[start:col])
}

func (a *App) DismissAutocomplete() {
	a.completion.pathPopup = nil
	a.completion.target = completionTarget{}
	a.EditorGroup.Autocomplete = nil
	a.CompletionItems = nil
	a.LspCompletionItems = nil
	a.completion.lines = nil
}

func (a *App) IsAutocompleteActive() bool {
	return a.EditorGroup.Autocomplete != nil
}

func (a *App) resolveAndInsert(item ui.CompletionItem, enter *tcell.EventKey) ui.EventResult {
	var lspItem *lsp.CompletionItem
	var client *lsp.Client
	if item.SourceIndex >= 0 && item.SourceIndex < len(a.LspCompletionItems) {
		source := a.LspCompletionItems[item.SourceIndex]
		client, lspItem = source.client, source.item
	}

	target := a.currentCompletionTarget()
	lines, requestCol := a.completion.lines, a.completion.col
	resolve := client != nil && lspItem != nil && len(lspItem.AdditionalTextEdits) == 0 && client.SupportsCompletionResolve()
	var prefix string
	if enter != nil {
		prefix = a.currentPrefix()
		if prefix == "" && a.charBeforeCursor() == "(" {
			a.CloseAutocomplete()
			return ui.EventIgnored
		}
		if repeatsWord(lspItem, prefix, target, lines, requestCol) {
			// TypeScript sends a cache ID for both local words and auto-imports.
			// Resolve before deciding whether Enter would only repeat the word.
			if !resolve || len(lspItem.Data) == 0 {
				a.CloseAutocomplete()
				return ui.EventIgnored
			}
		} else {
			enter = nil
		}
	}
	if !resolve {
		a.insertCompletionItem(item, lspItem)
		a.CloseAutocomplete()
		return ui.EventConsumed
	}

	_, col := a.EditorGroup.ActiveCursor()
	version := a.editorBufferVersion()
	a.CloseAutocomplete()
	a.completion.resolveItem(a, client, *lspItem, func(resolved *lsp.CompletionItem) {
		_, currentCol := a.EditorGroup.ActiveCursor()
		if a.currentCompletionTarget() != target || currentCol != col || a.editorBufferVersion() != version {
			return
		}
		if enter != nil && (resolved == nil || repeatsWord(resolved, prefix, target, lines, requestCol)) {
			a.EditorGroup.Editor.HandleEvent(enter)
			a.FlushEditorOnChange()
			return
		}
		a.completion.lines, a.completion.col = lines, requestCol
		if resolved != nil {
			if resolved.TextEdit != nil || resolved.Command != nil {
				lspItem = resolved
			}
			if len(resolved.AdditionalTextEdits) > 0 {
				item.AdditionalEdits = LspToUICompletions([]lsp.CompletionItem{*resolved}, lines)[0].AdditionalEdits
			}
		}
		a.insertCompletionItem(item, lspItem)
		a.CloseAutocomplete()
	})
	return ui.EventConsumed
}

func (s *completionState) resolveItem(a *App, client *lsp.Client, item lsp.CompletionItem, apply func(*lsp.CompletionItem)) {
	if s.resolve == nil {
		s.resolve = NewTask[*lsp.CompletionItem](a, asynctask.TaskOptions{})
	}
	s.fallback = func() { apply(nil) }
	s.resolve.Schedule(func(ctx context.Context) (*lsp.CompletionItem, error) {
		ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		// A full stdin pipe can block the RPC write before it observes ctx.
		result := make(chan *lsp.CompletionItem, 1)
		go func() {
			resolved, _ := client.ResolveCompletion(ctx, item)
			result <- resolved
		}()
		select {
		case resolved := <-result:
			return resolved, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, func(resolved *lsp.CompletionItem, _ error) {
		s.fallback = nil
		apply(resolved)
	})
}

func (a *App) insertCompletionItem(item ui.CompletionItem, lspItem *lsp.CompletionItem) {
	if lspItem != nil && a.applyCompletionCommand(item, lspItem.Command) {
		return
	}

	var textEdit *lsp.TextEdit
	if lspItem != nil && lspItem.TextEdit != nil {
		textEdit = lspItem.TextEdit.ToTextEdit()
	}
	a.insertCompletion(item, textEdit)
}

// applyCompletionCommand runs a completion item's command that only the client
// can execute. Roslyn returns the real edit for complex completions such as an
// override this way, with no text edit on the item itself.
func (a *App) applyCompletionCommand(item ui.CompletionItem, command *lsp.Command) bool {
	if command == nil || command.Command != lsp.RoslynCommandCompletionComplexEdit {
		return false
	}
	edit, snippet, newOffset, ok := lsp.ParseRoslynCompletionComplexEdit(*command)
	if !ok {
		return false
	}
	if snippet {
		item.InsertTextFormat = lsp.InsertTextFormatSnippet
	}
	return a.applyCompletionEdit(item, &edit, true, newOffset)
}

// setCursorFromUTF16Offset places the cursor at an absolute UTF-16 offset in
// the current document, as the completionComplexEdit command specifies.
func (a *App) setCursorFromUTF16Offset(offset int) {
	if !a.EditorGroup.IsEditorActive() {
		return
	}
	editor := a.EditorGroup.Editor
	for line, text := range editor.Buf.Lines {
		length := lsp.RuneToUTF16(text, len([]rune(text)))
		if offset <= length {
			editor.Cursor.Line = line
			editor.Cursor.Col = lsp.UTF16ToRune(text, offset)
			if editor.Selection != nil {
				editor.Selection.Clear()
			}
			a.EditorGroup.ScrollToCursor()
			return
		}
		offset -= length + 1
	}
}

func (a *App) insertCompletion(item ui.CompletionItem, textEdit *lsp.TextEdit) {
	a.applyCompletionEdit(item, textEdit, false, -1)
}

func (a *App) snippetContext(editor *ui.EditorPaneWidget) lsp.SnippetContext {
	path := a.EditorGroup.ActiveFilePath()
	ctx := lsp.SnippetContext{FilePath: path, CursorNumber: 1}
	if folder := a.Workspace.FolderForFile(path); folder != nil {
		ctx.WorkspaceFolder = folder.Path
	}
	line, col := editor.Cursor.Line, editor.Cursor.Col
	if line >= 0 && line < len(editor.Buf.Lines) {
		text := editor.Buf.Lines[line]
		ctx.CurrentLine = text
		ctx.LineIndex = line
		ctx.LineNumber = line + 1
		runes := []rune(text)
		if col > len(runes) {
			col = len(runes)
		}
		start, end := col, col
		for start > 0 && isIdentRune(runes[start-1]) {
			start--
		}
		for end < len(runes) && isIdentRune(runes[end]) {
			end++
		}
		ctx.CurrentWord = string(runes[start:end])
	}
	if editor.Selection != nil {
		ctx.SelectedText = editor.Selection.Text(editor.Buf.Lines, editor.Cursor.Line, editor.Cursor.Col)
	}
	return ctx
}

// applyCompletionEdit applies a completion's edit. exactRange uses the edit's
// replacement range as given, for a client command that supplies the
// authoritative range instead of the range inferred for an ordinary item.
func (a *App) applyCompletionEdit(item ui.CompletionItem, textEdit *lsp.TextEdit, exactRange bool, newOffset int) bool {
	if !a.EditorGroup.IsEditorActive() {
		return false
	}
	editor := a.EditorGroup.Editor
	editor.SyncPendingSnippets()

	if textEdit != nil && (textEdit.Range.Start.Line < 0 || textEdit.Range.End.Line < 0) {
		return false
	}
	for _, edit := range item.AdditionalEdits {
		if edit.StartLine < 0 || edit.EndLine < 0 {
			return false
		}
	}

	var text string
	var startLine, startCol, endLine, endCol int

	if textEdit != nil {
		converted := *textEdit
		lines := a.completion.lines
		if lines == nil {
			lines = editor.Buf.Lines
		}
		// Validate wire columns against the same snapshot the conversion uses, so
		// an out-of-range endpoint is rejected instead of clamped into a
		// plausible position.
		if exactRange {
			for _, p := range []lsp.Position{converted.Range.Start, converted.Range.End} {
				lineLen := 0
				if p.Line >= 0 && p.Line < len(lines) {
					lineLen = lsp.RuneToUTF16(lines[p.Line], len([]rune(lines[p.Line])))
				}
				if p.Character < 0 || p.Character > lineLen {
					return false
				}
			}
		}
		converted.Range = lsp.RangeToRunes(lines, converted.Range)
		textEdit = &converted
		text = textEdit.NewText
		startLine = textEdit.Range.Start.Line
		startCol = textEdit.Range.Start.Character
		endLine = textEdit.Range.End.Line
		endCol = textEdit.Range.End.Character
		if !exactRange {
			// LSP requires a single-line range, but TypeScript sends a
			// multi-line one for an unterminated JSX attribute string, which
			// would delete the following lines. VS Code clamps too.
			if endLine > startLine && startLine < len(lines) {
				endLine = startLine
				endCol = len([]rune(lines[startLine]))
			}
			if cursorLine, _, _ := a.identStart(); startLine != cursorLine {
				return false
			}
			if startLine == endLine && startCol == endCol {
				_, identCol, cursorCol := a.identStart()
				if identCol < endCol || endCol <= cursorCol {
					startCol = identCol
					endCol = cursorCol
				}
			} else if cursorLine, identCol, cursorCol := a.identStart(); startLine == endLine && endLine == cursorLine && identCol <= endCol && endCol < cursorCol {
				// The range covers the word as it was when completion was
				// requested; characters typed since then belong to it too.
				endCol = cursorCol
			}
		} else if cursorLine, _, cursorCol := a.identStart(); endLine == cursorLine && endCol < cursorCol &&
			cursorLine < len(lines) && len([]rune(editor.Buf.Lines[cursorLine])) > len([]rune(lines[cursorLine])) {
			// The command's range is a snapshot from request time. Text typed
			// since then is still part of the word, and a stale end column
			// would leave it behind.
			endCol = cursorCol
		}
	} else {
		text = item.InsertText
		if text == "" {
			text = item.Label
		}
		startLine, startCol, endCol = a.identStart()
		endLine = startLine
	}

	if startLine < 0 || endLine < startLine || endLine >= len(editor.Buf.Lines) {
		return false
	}
	if exactRange && (startCol < 0 || endCol < 0 ||
		(startLine == endLine && startCol > endCol) ||
		startCol > len([]rune(editor.Buf.Lines[startLine])) ||
		endCol > len([]rune(editor.Buf.Lines[endLine]))) {
		return false
	}

	if !exactRange && item.InsertTextMode != lsp.InsertTextModeAsIs {
		before := []rune(editor.Buf.Lines[startLine])
		before = before[:min(startCol, len(before))]
		text = indentCompletion(text, string(before), editor.IndentUnit())
	}

	var snippet lsp.SnippetExpansion
	if item.InsertTextFormat == lsp.InsertTextFormatSnippet {
		snippet = lsp.ExpandSnippet(text, a.snippetContext(editor))
		text = snippet.Text
	}

	// Every range refers to the text before acceptance, including edits after
	// the completed word on the same line.
	edits := []lsp.TextEdit{{
		Range:   lsp.Range{Start: lsp.Position{Line: startLine, Character: startCol}, End: lsp.Position{Line: endLine, Character: endCol}},
		NewText: text,
	}}
	additional := make([]lsp.TextEdit, 0, len(item.AdditionalEdits))
	for _, edit := range item.AdditionalEdits {
		if lines := a.completion.lines; startLine < len(lines) && startLine == endLine {
			delta := len([]rune(editor.Buf.Lines[startLine])) - len([]rune(lines[startLine]))
			if edit.StartLine == startLine && edit.StartCol >= a.completion.col {
				edit.StartCol += delta
			}
			if edit.EndLine == startLine && edit.EndCol >= a.completion.col {
				edit.EndCol += delta
			}
		}
		additional = append(additional, lsp.TextEdit{
			Range:   lsp.Range{Start: lsp.Position{Line: edit.StartLine, Character: edit.StartCol}, End: lsp.Position{Line: edit.EndLine, Character: edit.EndCol}},
			NewText: edit.NewText,
		})
	}
	sortTextEdits(additional)
	orderedAdditional := slices.Clone(additional)
	reverseSamePositionTextEdits(orderedAdditional)
	cursor := positionAfterEdits(lsp.Position{Line: startLine, Character: startCol}, orderedAdditional)
	if editor.Selection != nil {
		editor.Selection.Clear()
	}
	stopOrigin := cursor
	if stop, ok := snippet.FirstStop(); ok {
		stopLine, stopCol := snippetPosition(text, stopOrigin.Line, stopOrigin.Character, stop.Offset)
		stopEndLine, stopEndCol := snippetPosition(text, stopOrigin.Line, stopOrigin.Character, stop.Offset+stop.Length)
		if stop.Length > 0 {
			editor.Selection.Start(stopLine, stopCol)
			cursor.Line, cursor.Character = stopEndLine, stopEndCol
		} else {
			cursor.Line, cursor.Character = stopLine, stopCol
		}
	} else {
		cursor.Line, cursor.Character = snippetPosition(text, stopOrigin.Line, stopOrigin.Character, len([]rune(text)))
	}
	var snippetStops []ui.SnippetStop
	for _, stop := range snippet.Stops {
		sl, sc := snippetPosition(text, stopOrigin.Line, stopOrigin.Character, stop.Offset)
		el, ec := snippetPosition(text, stopOrigin.Line, stopOrigin.Character, stop.Offset+stop.Length)
		snippetStops = append(snippetStops, ui.SnippetStop{
			Index: stop.Index, StartLine: sl, StartCol: sc, EndLine: el, EndCol: ec,
		})
	}
	editedBuf := editor.Buf
	if len(snippetStops) > 0 {
		editor.SetPendingSnippetStops(snippetStops)
	}
	// Redo must restore the final selection or Roslyn offset, even if the
	// last edit in the transaction is an import above the completed word.
	if stack := editor.Undo; stack != nil {
		stack.BeginTransaction()
		defer func() {
			after := &undo.EditPosition{Cursor: undo.CursorPos{Line: editor.Cursor.Line, Col: editor.Cursor.Col}}
			if editor.Selection != nil {
				after.Selection = *editor.Selection
			}
			stack.EndTransactionAt(after)
		}()
	}
	// An import inserted where the word starts belongs before it.
	a.applyRuneTextEdits(append(additional, edits...), &cursor)
	if newOffset >= 0 {
		a.setCursorFromUTF16Offset(newOffset)
	}
	if editor.Buf != editedBuf {
		editor.SetPendingSnippetStops(nil)
	} else {
		editor.StartPendingSnippet()
	}
	return true
}

// indentCompletion gives the later lines of a completion the indentation of the
// line it is inserted on, up to where it starts. Servers leave that to the editor.
func indentCompletion(text, before, unit string) string {
	lines := strings.Split(text, "\n")
	indent := before[:len(before)-len(strings.TrimLeft(before, " \t"))]
	for i, l := range lines[1:] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		body := strings.TrimLeft(l, "\t")
		lines[i+1] = indent + strings.Repeat(unit, len(l)-len(body)) + body
	}
	return strings.Join(lines, "\n")
}

// snippetPosition converts a rune offset in a snippet expansion to an absolute
// buffer position. The first line starts at startCol; later lines start at 0.
func snippetPosition(text string, startLine, startCol, offset int) (line, col int) {
	if offset < 0 {
		offset = 0
	}
	for _, r := range text {
		if offset == 0 {
			break
		}
		if r == '\n' {
			line++
			col = 0
		} else {
			col++
		}
		offset--
	}
	if line == 0 {
		col += startCol
	}
	return startLine + line, col
}

func (a *App) charBeforeCursor() string {
	if !a.EditorGroup.IsEditorActive() {
		return ""
	}
	editor := a.EditorGroup.Editor
	line := editor.Cursor.Line
	col := editor.Cursor.Col
	if col <= 0 || line >= len(editor.Buf.Lines) {
		return ""
	}
	runes := []rune(editor.Buf.Lines[line])
	if col > len(runes) {
		return ""
	}
	return string(runes[col-1])
}
