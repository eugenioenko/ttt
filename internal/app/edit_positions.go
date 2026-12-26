package app

import (
	"strings"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

// completionShift moves positions from the text a completion was requested for
// to the current one. Only the word at the cursor can have changed in between.
type completionShift struct {
	line, col, cursor, delta int
}

func (a *App) completionShift(lines []string) completionShift {
	line, _, cursor := a.identStart()
	s := completionShift{line: line, col: cursor, cursor: cursor}
	if buf := a.editorBuffer(); lines != nil && line < len(lines) && line < len(buf.Lines) {
		s.delta = len([]rune(buf.Lines[line])) - len([]rune(lines[line]))
		s.col = cursor - s.delta
	}
	return s
}

func (s completionShift) start(line, col int) int {
	if line == s.line && col > s.col {
		return col + s.delta
	}
	if line == s.line {
		return min(col, s.cursor)
	}
	return col
}

func (s completionShift) end(line, col int) int {
	if line == s.line && col == s.col {
		return s.cursor
	}
	return s.start(line, col)
}

func editPosition(e *ui.EditorPaneWidget) *undo.EditPosition {
	pos := &undo.EditPosition{Cursor: undo.CursorPos{Line: e.Cursor.Line, Col: e.Cursor.Col}}
	if e.Selection != nil {
		pos.Selection = *e.Selection
	}
	return pos
}

// positionAfterEdits follows pos through edits sorted bottom up, which all
// refer to lines, the text before the first of them.
func positionAfterEdits(pos lsp.Position, lines []string, edits []lsp.TextEdit) lsp.Position {
	for _, edit := range edits {
		start, end := edit.Range.Start, edit.Range.End
		if comparePositions(pos, start) < 0 {
			continue
		}
		text := []rune(edit.NewText)
		after := advance(start, text)
		switch {
		case comparePositions(pos, end) <= 0:
			old := []rune(textBetween(lines, start, end))
			at := len([]rune(textBetween(lines, start, pos)))
			pos = advance(start, text[:offsetAfterReplace(old, text, at, spaceAt(lines, end))])
		case pos.Line == end.Line:
			pos = lsp.Position{Line: after.Line, Character: after.Character + pos.Character - end.Character}
		default:
			pos.Line += after.Line - end.Line
		}
	}
	return pos
}

func comparePositions(a, b lsp.Position) int {
	if a.Line != b.Line {
		return a.Line - b.Line
	}
	return a.Character - b.Character
}

func advance(pos lsp.Position, text []rune) lsp.Position {
	for _, r := range text {
		if r == '\n' {
			pos.Line, pos.Character = pos.Line+1, 0
		} else {
			pos.Character++
		}
	}
	return pos
}

func textBetween(lines []string, start, end lsp.Position) string {
	var b strings.Builder
	for i := max(start.Line, 0); i <= end.Line && i < len(lines); i++ {
		line := []rune(lines[i])
		from, to := 0, len(line)
		if i == start.Line {
			from = min(start.Character, len(line))
		}
		if i == end.Line {
			to = max(from, min(end.Character, len(line)))
		} else {
			line = append(line, '\n')
			to++
		}
		b.WriteString(string(line[from:to]))
	}
	return b.String()
}

func spaceAt(lines []string, pos lsp.Position) bool {
	if pos.Line >= len(lines) {
		return true
	}
	line := []rune(lines[pos.Line])
	return pos.Character >= len(line) || unicode.IsSpace(line[pos.Character])
}

// offsetAfterReplace finds the offset in text that matches at in old, so that a
// formatter can replace a line or the whole file without moving the cursor to
// other code. spaceNext tells whether whitespace follows old.
func offsetAfterReplace(old, text []rune, at int, spaceNext bool) int {
	prefix, suffix := 0, 0
	for prefix < min(len(old), len(text)) && old[prefix] == text[prefix] {
		prefix++
	}
	for suffix < min(len(old), len(text))-prefix && old[len(old)-1-suffix] == text[len(text)-1-suffix] {
		suffix++
	}
	if at < prefix {
		return at
	}
	if at < len(old) {
		spaceNext = unicode.IsSpace(old[at])
	}
	oldEnd, textEnd := len(old)-suffix, len(text)-suffix
	if at == prefix && at == oldEnd && textEnd > prefix && text[prefix] == '\n' && spaceNext {
		// A line break added at the cursor belongs after it, unless the cursor
		// is in front of the text that moves down.
		return at
	}
	if at > oldEnd || at == oldEnd && (at == prefix || !spaceNext) {
		return at + textEnd - oldEnd
	}
	if countText(old) == countText(text) {
		return offsetByText(old, text, at)
	}
	return offsetInChangedLines(old, text, at)
}

func countText(text []rune) int {
	n := 0
	for _, r := range text {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// offsetByText keeps the cursor behind the same number of visible characters.
func offsetByText(old, text []rune, at int) int {
	count := countText(old[:at])
	next := at < len(old) && !unicode.IsSpace(old[at]) && (at == 0 || unicode.IsSpace(old[at-1]))
	offset := 0
	for seen := 0; offset < len(text) && seen < count; offset++ {
		if !unicode.IsSpace(text[offset]) {
			seen++
		}
	}
	if next {
		for offset < len(text) && unicode.IsSpace(text[offset]) {
			offset++
		}
		return offset
	}
	space := at
	for space > 0 && unicode.IsSpace(old[space-1]) {
		space--
	}
	for _, r := range old[space:at] {
		if offset < len(text) && unicode.IsSpace(text[offset]) && (r == '\n') == (text[offset] == '\n') {
			offset++
		}
	}
	return offset
}

// offsetInChangedLines is for formatters that also add or remove characters,
// such as semicolons. It pairs the lines first, ignoring whitespace.
func offsetInChangedLines(old, text []rune, at int) int {
	oldLines, lines := strings.Split(string(old), "\n"), strings.Split(string(text), "\n")
	line := strings.Count(string(old[:at]), "\n")
	visible := func(lines []string) []string {
		result := make([]string, len(lines))
		for i, l := range lines {
			result[i] = strings.Join(strings.Fields(l), "")
		}
		return result
	}
	oldStart, start, oldEnd, end := 0, 0, 0, 0
	for _, row := range diff.FullDiffLines(visible(oldLines), visible(lines)) {
		if row.Left.Kind == diff.Context {
			if line < oldEnd {
				break
			}
			oldStart, start = oldEnd, end
		}
		if row.Left.Kind != diff.Blank {
			oldEnd++
		}
		if row.Right.Kind != diff.Blank {
			end++
		}
		if row.Left.Kind == diff.Context {
			if line < oldEnd {
				break
			}
			oldStart, start = oldEnd, end
		}
	}
	for oldEnd-1 > line && visible(oldLines[oldEnd-1 : oldEnd])[0] == "" {
		oldEnd--
	}
	for end-1 > start && visible(lines[end-1 : end])[0] == "" {
		end--
	}
	if oldEnd-oldStart == end-start {
		start += line - oldStart
		oldStart, oldEnd, end = line, line+1, start+1
	}
	before, after := []rune(strings.Join(oldLines[oldStart:oldEnd], "\n")), []rune(strings.Join(lines[start:end], "\n"))
	at -= lineOffset(oldLines, oldStart)
	offset := 0
	if trimmed := len([]rune(strings.TrimRightFunc(string(after), unicode.IsSpace))); at >= len(before) && trimmed > 0 {
		offset = trimmed
	} else {
		offset = offsetByText(before, after, min(at, len(before)))
	}
	return min(lineOffset(lines, start)+offset, len(text))
}

func lineOffset(lines []string, line int) int {
	return len([]rune(strings.Join(lines[:line], "\n"))) + min(line, 1)
}
