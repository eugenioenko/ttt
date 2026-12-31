package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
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
		popup.Selected = max(0, match)
		popup.SetItems(filtered)
		return
	}
	a.LspCompletionItems = sources
	a.completion.pathPopup = nil
	a.completion.target = target
	ac := ui.NewAutocompleteWidget(filtered, 0, 0)
	ac.Icons = a.Settings.Appearance.Icons
	ac.OnSelect = func(item ui.CompletionItem) {
		if a.EditorGroup.Autocomplete != ac {
			return
		}
		if a.currentCompletionTarget() == target {
			a.resolveAndInsert(item)
			return
		}
		a.CloseAutocomplete()
	}
	ac.OnDismiss = a.CloseAutocomplete
	a.EditorGroup.Autocomplete = ac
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
	return line, identStartAt(editor.Buf.Lines[line], col), col
}

func identStartAt(line string, col int) int {
	runes := []rune(line)
	start := min(col, len(runes))
	for start > 0 && isIdentRune(runes[start-1]) {
		start--
	}
	return start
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

func (a *App) resolveAndInsert(item ui.CompletionItem) {
	var lspItem *lsp.CompletionItem
	var client *lsp.Client
	if item.SourceIndex >= 0 && item.SourceIndex < len(a.LspCompletionItems) {
		source := a.LspCompletionItems[item.SourceIndex]
		client, lspItem = source.client, source.item
	}

	if client == nil || lspItem == nil || len(lspItem.AdditionalTextEdits) != 0 || !client.SupportsCompletionResolve() {
		a.insertCompletionItem(item, lspItem)
		a.CloseAutocomplete()
		return
	}

	target := a.currentCompletionTarget()
	_, col := a.EditorGroup.ActiveCursor()
	version := a.editorBufferVersion()
	lines, requestCol := a.completion.lines, a.completion.col
	a.CloseAutocomplete()
	a.completion.resolveItem(a, client, *lspItem, func(resolved *lsp.CompletionItem) {
		_, currentCol := a.EditorGroup.ActiveCursor()
		if a.currentCompletionTarget() != target || currentCol != col || a.editorBufferVersion() != version {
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

// applyCompletionEdit applies a completion's edit. exactRange uses the edit's
// replacement range as given, for a client command that supplies the
// authoritative range instead of the range inferred for an ordinary item.
func (a *App) applyCompletionEdit(item ui.CompletionItem, textEdit *lsp.TextEdit, exactRange bool, newOffset int) bool {
	if !a.EditorGroup.IsEditorActive() {
		return false
	}
	editor := a.EditorGroup.Editor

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
	shift := a.completionShift(a.completion.lines)
	before := editPosition(editor)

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
		}
		insert := startLine == endLine && startCol == endCol
		_, identCol, cursorCol := a.identStart()
		if requestCol := a.completion.col; !exactRange && a.EditorGroup.IsMultiCursorActive() && startLine < len(a.completion.lines) {
			// Other cursors on this line type too, so its length does not tell
			// how much was typed here. Only the word at the cursor does.
			startCol += identCol - identStartAt(lines[startLine], requestCol)
			endCol += cursorCol - requestCol
		} else {
			startCol, endCol = shift.start(startLine, startCol), shift.end(endLine, endCol)
		}
		if !exactRange && insert && (identCol < endCol || endCol <= cursorCol) {
			startCol, endCol = identCol, cursorCol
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

	primary := lsp.Range{
		Start: lsp.Position{Line: startLine, Character: startCol},
		End:   lsp.Position{Line: endLine, Character: endCol},
	}
	ranges := []lsp.Range{primary}
	if a.EditorGroup.IsMultiCursorActive() {
		if exactRange {
			// Roslyn's command is one document edit with an absolute caret.
			a.EditorGroup.CollapseMultiCursor()
		} else {
			ranges = completionRanges(editor, primary)
		}
	}

	additional := make([]lsp.TextEdit, 0, len(item.AdditionalEdits)+len(ranges))
	for _, edit := range item.AdditionalEdits {
		additional = append(additional, lsp.TextEdit{
			Range: lsp.Range{
				Start: lsp.Position{Line: edit.StartLine, Character: shift.end(edit.StartLine, edit.StartCol)},
				End:   lsp.Position{Line: edit.EndLine, Character: shift.end(edit.EndLine, edit.EndCol)},
			},
			NewText: edit.NewText,
		})
	}
	// The server only knows about the primary cursor. Its import edit can
	// replace a secondary word, but an insertion at the word's start is safe.
	for _, edit := range additional {
		for i := len(ranges) - 1; i >= 0 && len(ranges) > 1; i-- {
			if i == editor.Multi.Primary || !lspRangesIntersect(ranges[i], edit.Range) {
				continue
			}
			if edit.Range.Start == edit.Range.End && edit.Range.Start == ranges[i].Start {
				continue
			}
			c := editor.Multi.Cursors[i]
			a.EditorGroup.ToggleCursor(c.Line, c.Col)
			ranges = slices.Delete(ranges, i, i+1)
		}
	}
	orderedAdditional := slices.Clone(additional)
	sortTextEdits(orderedAdditional)
	reverseSamePositionTextEdits(orderedAdditional)
	edits := additional
	stops := make([][]ui.SnippetStop, len(ranges))
	var cursor lsp.Position
	var lineDelta, colDelta, lastLine int
	for i, r := range ranges {
		insert := text
		if !exactRange && item.InsertTextMode != lsp.InsertTextModeAsIs {
			prefix := []rune(editor.Buf.Lines[r.Start.Line])
			insert = indentCompletion(text, string(prefix[:min(r.Start.Character, len(prefix))]), editor.IndentUnit())
		}
		var snippet lsp.SnippetExpansion
		if item.InsertTextFormat == lsp.InsertTextFormatSnippet {
			snippet = lsp.ExpandSnippet(insert)
			insert = snippet.Text
		}

		// Ranges are in document order. Each copy also moves the origins of
		// later copies, including any on the same line.
		origin := positionAfterEdits(r.Start, orderedAdditional)
		end := origin
		end.Character += r.End.Character - r.Start.Character
		if origin.Line == lastLine {
			origin.Character += colDelta
		}
		origin.Line += lineDelta
		line, col := snippetPosition(insert, origin.Line, origin.Character, len([]rune(insert)))
		lastLine, lineDelta, colDelta = end.Line, line-end.Line, col-end.Character

		pos, sel, placeholders := completionPosition(origin, snippet, line, col)
		stops[i] = placeholders
		if len(ranges) > 1 {
			c := &editor.Multi.Cursors[i]
			c.Line, c.Col, c.Sel = pos.Line, pos.Character, sel
		}
		if len(ranges) == 1 || i == editor.Multi.Primary {
			cursor = pos
			if editor.Selection != nil {
				*editor.Selection = sel
			}
		}
		edits = append(edits, lsp.TextEdit{Range: r, NewText: insert})
	}
	// Redo must restore the final selection or Roslyn offset, even if the
	// last edit in the transaction is an import above the completed word.
	if stack := editor.Undo; stack != nil {
		stack.BeginTransaction()
		defer func() {
			stack.EndTransactionAt(before, editPosition(editor))
		}()
	}
	// An import inserted where the word starts belongs before it.
	a.applyRuneTextEdits(edits, &cursor)
	if newOffset >= 0 {
		a.setCursorFromUTF16Offset(newOffset)
	}
	if len(stops[0]) > 0 {
		editor.StartSnippets(stops)
	}
	return true
}

func completionRanges(editor *ui.EditorPaneWidget, primary lsp.Range) []lsp.Range {
	cursors := editor.Multi.Cursors
	ranges := make([]lsp.Range, len(cursors))
	source := []rune(editor.Buf.Lines[primary.Start.Line])
	for i, c := range cursors {
		r := primary
		if i != editor.Multi.Primary {
			// Replace only text that matches the primary range around this
			// cursor. A shorter prefix must not eat unrelated text.
			line := []rune(editor.Buf.Lines[c.Line])
			start, end := c.Col, c.Col
			for j := editor.Cursor.Col; j > primary.Start.Character && start > 0 && source[j-1] == line[start-1]; j-- {
				start--
			}
			for j := editor.Cursor.Col; j < primary.End.Character && end < len(line) && source[j] == line[end]; j++ {
				end++
			}
			r.Start = lsp.Position{Line: c.Line, Character: start}
			r.End = lsp.Position{Line: c.Line, Character: end}
		}
		if i > 0 && ranges[i-1].End.Line == r.Start.Line {
			prev := &ranges[i-1]
			prev.End.Character = min(prev.End.Character, max(cursors[i-1].Col, r.Start.Character))
			r.Start.Character = max(r.Start.Character, prev.End.Character)
		}
		ranges[i] = r
	}
	return ranges
}

func completionPosition(origin lsp.Position, snippet lsp.SnippetExpansion, line, col int) (lsp.Position, selection.Selection, []ui.SnippetStop) {
	cursor := lsp.Position{Line: line, Character: col}
	var sel selection.Selection
	if stop, ok := snippet.FirstStop(); ok {
		if stop.Length > 0 {
			sel.Start(snippetPosition(snippet.Text, origin.Line, origin.Character, stop.Offset))
		}
		cursor.Line, cursor.Character = snippetPosition(snippet.Text, origin.Line, origin.Character, stop.Offset+stop.Length)
	}
	var stops []ui.SnippetStop
	for _, stop := range snippet.Stops {
		sl, sc := snippetPosition(snippet.Text, origin.Line, origin.Character, stop.Offset)
		el, ec := snippetPosition(snippet.Text, origin.Line, origin.Character, stop.Offset+stop.Length)
		stops = append(stops, ui.SnippetStop{
			Index: stop.Index, StartLine: sl, StartCol: sc, EndLine: el, EndCol: ec,
		})
	}
	if len(stops) > 0 && !slices.ContainsFunc(stops, func(s ui.SnippetStop) bool { return s.Index == 0 }) {
		stops = append(stops, ui.SnippetStop{StartLine: line, StartCol: col, EndLine: line, EndCol: col})
	}
	return cursor, sel, stops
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
