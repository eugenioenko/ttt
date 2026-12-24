package lsp

import (
	"path/filepath"
	"strconv"
	"strings"
)

// InsertTextFormat values from the LSP CompletionItem spec.
const (
	InsertTextFormatPlainText = 1
	InsertTextFormatSnippet   = 2
)

// SnippetStop is a tab stop in an expanded snippet. Offset and Length are rune
// offsets into SnippetExpansion.Text.
type SnippetStop struct {
	Index  int
	Offset int
	Length int
}

type SnippetExpansion struct {
	Text  string
	Stops []SnippetStop
}

// FirstStop returns the stop the cursor belongs to after insertion: the lowest
// numbered stop above zero, falling back to $0, then to no stop.
func (e SnippetExpansion) FirstStop() (SnippetStop, bool) {
	var best SnippetStop
	found := false
	for _, stop := range e.Stops {
		if stop.Index == 0 {
			continue
		}
		if !found || stop.Index < best.Index || (stop.Index == best.Index && stop.Offset < best.Offset) {
			best = stop
			found = true
		}
	}
	if found {
		return best, true
	}
	for _, stop := range e.Stops {
		if stop.Index == 0 {
			return stop, true
		}
	}
	return SnippetStop{}, false
}

// SnippetContext is the document state snippet variables read from.
type SnippetContext struct {
	FilePath        string
	WorkspaceFolder string
	SelectedText    string
	CurrentLine     string
	CurrentWord     string
	LineIndex       int
	LineNumber      int
	CursorIndex     int
	CursorNumber    int
}

// ExpandSnippet turns an LSP snippet into plain text and the stops it
// contains. Mirrored stops are left as text; choices collapse to their first
// option. Known variables expand from ctx; unknown ones become placeholders
// named after the variable, numbered after the explicit stops.
func ExpandSnippet(src string, ctx SnippetContext) SnippetExpansion {
	p := snippetParser{src: []rune(src), ctx: ctx}
	text, stops, _ := p.segment(false)
	stops = assignUnknownVariableStops(stops)
	text = fillMirroredStops(text, stops)
	return SnippetExpansion{Text: string(text), Stops: stops}
}

const unknownVariableStop = -1

func assignUnknownVariableStops(stops []SnippetStop) []SnippetStop {
	maxIndex := 0
	for _, st := range stops {
		if st.Index > maxIndex {
			maxIndex = st.Index
		}
	}
	for i := range stops {
		if stops[i].Index == unknownVariableStop {
			maxIndex++
			stops[i].Index = maxIndex
		}
	}
	return stops
}

// fillMirroredStops copies each primary placeholder's text into bare mirrors
// and moves later stops past the inserted text.
func fillMirroredStops(text []rune, stops []SnippetStop) []rune {
	primary := make(map[int]string)
	for _, st := range stops {
		if st.Index <= 0 || st.Length == 0 {
			continue
		}
		if _, ok := primary[st.Index]; ok {
			continue
		}
		end := min(st.Offset+st.Length, len(text))
		if st.Offset >= 0 && st.Offset <= end {
			primary[st.Index] = string(text[st.Offset:end])
		}
	}
	for i := range stops {
		st := &stops[i]
		if st.Index <= 0 || st.Length != 0 {
			continue
		}
		value, ok := primary[st.Index]
		if !ok || value == "" {
			continue
		}
		insert := []rune(value)
		at := min(max(st.Offset, 0), len(text))
		next := make([]rune, 0, len(text)+len(insert))
		next = append(next, text[:at]...)
		next = append(next, insert...)
		next = append(next, text[at:]...)
		text = next
		st.Offset = at
		st.Length = len(insert)
		for j := range stops {
			if j == i {
				continue
			}
			if stops[j].Offset > at || (stops[j].Offset == at && j > i) {
				stops[j].Offset += len(insert)
			}
		}
	}
	return text
}

type snippetParser struct {
	src []rune
	i   int
	ctx SnippetContext
	// unclosed holds start offsets of braced defaults that never closed, so a
	// malformed snippet cannot be reparsed from the same position.
	unclosed map[int]bool
}

func (p *snippetParser) segment(stopAtBrace bool) ([]rune, []SnippetStop, bool) {
	var out []rune
	var stops []SnippetStop
	for p.i < len(p.src) {
		r := p.src[p.i]
		if stopAtBrace && r == '}' {
			return out, stops, true
		}
		if r == '\\' && p.i+1 < len(p.src) {
			next := p.src[p.i+1]
			if next == '$' || next == '}' || next == '\\' {
				out = append(out, next)
				p.i += 2
				continue
			}
		}
		if r == '$' {
			text, placeholderStops, ok := p.placeholder()
			if ok {
				base := len(out)
				out = append(out, text...)
				for _, stop := range placeholderStops {
					stop.Offset += base
					stops = append(stops, stop)
				}
				continue
			}
		}
		out = append(out, r)
		p.i++
	}
	return out, stops, false
}

func (p *snippetParser) placeholder() ([]rune, []SnippetStop, bool) {
	start := p.i
	p.i++ // '$'
	if p.i >= len(p.src) {
		p.i = start
		return nil, nil, false
	}
	if p.src[p.i] == '{' {
		return p.bracedPlaceholder(start)
	}
	if isDigit(p.src[p.i]) {
		index, ok := p.number()
		if !ok {
			p.i = start
			return nil, nil, false
		}
		return nil, []SnippetStop{{Index: index}}, true
	}
	name, ok := p.identifier()
	if !ok {
		p.i = start
		return nil, nil, false
	}
	value, known := p.variable(name)
	if !known {
		return []rune(name), []SnippetStop{{Index: unknownVariableStop, Length: len([]rune(name))}}, true
	}
	return []rune(value), nil, true
}

func (p *snippetParser) bracedPlaceholder(start int) ([]rune, []SnippetStop, bool) {
	if p.unclosed[start] {
		p.i = start
		return nil, nil, false
	}
	p.i++ // '{'
	if p.i >= len(p.src) {
		p.i = start
		return nil, nil, false
	}
	if isDigit(p.src[p.i]) {
		return p.bracedNumber(start)
	}
	name, ok := p.identifier()
	if !ok || p.i >= len(p.src) {
		p.i = start
		return nil, nil, false
	}
	switch p.src[p.i] {
	case '}':
		p.i++
		value, known := p.variable(name)
		if !known {
			return []rune(name), []SnippetStop{{Index: unknownVariableStop, Length: len([]rune(name))}}, true
		}
		return []rune(value), nil, true
	case ':':
		p.i++
		text, childStops, closed := p.segment(true)
		if !closed {
			p.markUnclosed(start)
			return nil, nil, false
		}
		p.i++ // '}'
		if value, known := p.variable(name); known && value != "" {
			return []rune(value), nil, true
		}
		return text, childStops, true
	default:
		p.i = start
		return nil, nil, false
	}
}

func (p *snippetParser) bracedNumber(start int) ([]rune, []SnippetStop, bool) {
	index, ok := p.number()
	if !ok || p.i >= len(p.src) {
		p.i = start
		return nil, nil, false
	}
	switch p.src[p.i] {
	case '}':
		p.i++
		return nil, []SnippetStop{{Index: index}}, true
	case ':':
		p.i++
		text, childStops, closed := p.segment(true)
		if !closed {
			p.markUnclosed(start)
			return nil, nil, false
		}
		p.i++ // '}'
		stops := make([]SnippetStop, 0, 1+len(childStops))
		stops = append(stops, SnippetStop{Index: index, Length: len(text)})
		stops = append(stops, childStops...)
		return text, stops, true
	case '|':
		return p.choice(start, index)
	default:
		p.i = start
		return nil, nil, false
	}
}

func (p *snippetParser) markUnclosed(start int) {
	if p.unclosed == nil {
		p.unclosed = make(map[int]bool)
	}
	p.unclosed[start] = true
	p.i = start
}

func (p *snippetParser) identifier() (string, bool) {
	start := p.i
	if p.i >= len(p.src) || !isIdentStart(p.src[p.i]) {
		return "", false
	}
	p.i++
	for p.i < len(p.src) && isIdentPart(p.src[p.i]) {
		p.i++
	}
	return string(p.src[start:p.i]), true
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

func isIdentStart(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isIdentPart(r rune) bool { return isIdentStart(r) || isDigit(r) }

func (p *snippetParser) variable(name string) (string, bool) {
	switch name {
	case "TM_SELECTED_TEXT", "SELECTION":
		return p.ctx.SelectedText, true
	case "TM_CURRENT_LINE":
		return p.ctx.CurrentLine, true
	case "TM_CURRENT_WORD":
		return p.ctx.CurrentWord, true
	case "TM_LINE_INDEX":
		return strconv.Itoa(p.ctx.LineIndex), true
	case "TM_LINE_NUMBER":
		return strconv.Itoa(p.ctx.LineNumber), true
	case "CURSOR_INDEX":
		return strconv.Itoa(p.ctx.CursorIndex), true
	case "CURSOR_NUMBER":
		return strconv.Itoa(p.ctx.CursorNumber), true
	case "TM_FILENAME":
		if p.ctx.FilePath == "" {
			return "", true
		}
		return filepath.Base(p.ctx.FilePath), true
	case "TM_FILENAME_BASE":
		base := filenameBase(p.ctx.FilePath)
		return base, true
	case "TM_DIRECTORY":
		if p.ctx.FilePath == "" {
			return "", true
		}
		return filepath.Dir(p.ctx.FilePath), true
	case "TM_DIRECTORY_BASE":
		if p.ctx.FilePath == "" {
			return "", true
		}
		return filepath.Base(filepath.Dir(p.ctx.FilePath)), true
	case "TM_FILEPATH":
		return p.ctx.FilePath, true
	case "RELATIVE_FILEPATH":
		if p.ctx.FilePath == "" || p.ctx.WorkspaceFolder == "" {
			return "", true
		}
		rel, err := filepath.Rel(p.ctx.WorkspaceFolder, p.ctx.FilePath)
		if err != nil {
			return "", true
		}
		return rel, true
	case "WORKSPACE_NAME":
		if p.ctx.WorkspaceFolder == "" {
			return "", true
		}
		return filepath.Base(p.ctx.WorkspaceFolder), true
	case "WORKSPACE_FOLDER":
		return p.ctx.WorkspaceFolder, true
	}
	return "", false
}

func filenameBase(path string) string {
	if path == "" {
		return ""
	}
	base := filepath.Base(path)
	if i := strings.LastIndex(base, "."); i > 0 {
		return base[:i]
	}
	return base
}

func (p *snippetParser) choice(start, index int) ([]rune, []SnippetStop, bool) {
	p.i++ // '|'
	choiceStart := p.i
	for p.i < len(p.src) {
		if p.src[p.i] == '\\' && p.i+1 < len(p.src) {
			p.i += 2
			continue
		}
		if p.src[p.i] == '|' && p.i+1 < len(p.src) && p.src[p.i+1] == '}' {
			raw := p.src[choiceStart:p.i]
			p.i += 2
			text := firstChoice(raw)
			return text, []SnippetStop{{Index: index, Length: len(text)}}, true
		}
		p.i++
	}
	p.i = start
	return nil, nil, false
}

func firstChoice(raw []rune) []rune {
	var text []rune
	for i := 0; i < len(raw); i++ {
		r := raw[i]
		if r == '\\' && i+1 < len(raw) {
			next := raw[i+1]
			switch next {
			case ',', '|', '\\', '}', '$':
				text = append(text, next)
				i++
				continue
			}
		}
		if r == ',' {
			break
		}
		text = append(text, r)
	}
	return text
}

func (p *snippetParser) number() (int, bool) {
	start := p.i
	n := 0
	for p.i < len(p.src) {
		c := p.src[p.i]
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
		p.i++
	}
	return n, p.i > start
}
