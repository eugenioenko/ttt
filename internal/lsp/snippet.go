package lsp

import (
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// InsertTextFormat values from the LSP CompletionItem spec.
const (
	InsertTextFormatPlainText = 1
	InsertTextFormatSnippet   = 2

	InsertTextModeAsIs = 1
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
	text, parsed, _ := p.segment(false)
	parsed = assignUnknownVariableStops(parsed)
	text = fillMirroredStops(text, parsed)
	stops := make([]SnippetStop, len(parsed))
	for i := range parsed {
		stops[i] = parsed[i].SnippetStop
	}
	return SnippetExpansion{Text: string(text), Stops: stops}
}

type parsedStop struct {
	SnippetStop
	id      int
	owners  []int
	defined bool
}

const unknownVariableStop = -1

func assignUnknownVariableStops(stops []parsedStop) []parsedStop {
	maxIndex := 0
	for _, st := range stops {
		if st.Index > maxIndex {
			maxIndex = st.Index
		}
	}
	out := stops[:0]
	for _, st := range stops {
		if st.Index != unknownVariableStop {
			out = append(out, st)
			continue
		}
		if maxIndex == math.MaxInt {
			// No larger stop index is available; keep the variable name as text.
			continue
		}
		maxIndex++
		st.Index = maxIndex
		out = append(out, st)
	}
	return out
}

// fillMirroredStops copies each primary placeholder's text into bare mirrors
// and moves later stops past the inserted text.
func fillMirroredStops(text []rune, stops []parsedStop) []rune {
	primaryStops := make(map[int]parsedStop)
	for _, st := range stops {
		if st.Index <= 0 || !st.defined {
			continue
		}
		if _, ok := primaryStops[st.Index]; ok {
			continue
		}
		primaryStops[st.Index] = st
	}
	primary := make(map[int]string)
	resolving := make(map[int]bool)
	var primaryValue func(int) string
	primaryValue = func(index int) string {
		if value, ok := primary[index]; ok {
			return value
		}
		st, ok := primaryStops[index]
		if !ok || resolving[index] {
			return ""
		}
		end := min(st.Offset+st.Length, len(text))
		if st.Offset < 0 || st.Offset > end {
			return ""
		}
		resolving[index] = true
		value := append([]rune(nil), text[st.Offset:end]...)
		var mirrors []parsedStop
		for _, mirror := range stops {
			if mirror.Index <= 0 || mirror.Index == index || mirror.defined {
				continue
			}
			if !slices.Contains(mirror.owners, st.id) {
				continue
			}
			mirrors = append(mirrors, mirror)
		}
		childValues := make([]string, len(mirrors))
		for i, mirror := range mirrors {
			childValues[i] = primaryValue(mirror.Index)
		}
		for i, mirror := range slices.Backward(mirrors) {
			childValue := []rune(childValues[i])
			at := mirror.Offset - st.Offset
			if at < 0 || at > len(value) {
				continue
			}
			resolved := make([]rune, 0, len(value)+len(childValue))
			resolved = append(resolved, value[:at]...)
			resolved = append(resolved, childValue...)
			resolved = append(resolved, value[at:]...)
			value = resolved
		}
		delete(resolving, index)
		primary[index] = string(value)
		return primary[index]
	}
	for index := range primaryStops {
		primaryValue(index)
	}
	for i := range stops {
		st := &stops[i]
		if st.Index <= 0 || st.defined {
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
			if stops[j].defined && stops[j].Index != st.Index &&
				slices.Contains(st.owners, stops[j].id) {
				stops[j].Length += len(insert)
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
	src        []rune
	i          int
	ctx        SnippetContext
	nextStopID int
	// unclosed holds start offsets of braced defaults that never closed, so a
	// malformed snippet cannot be reparsed from the same position.
	unclosed map[int]bool
}

func (p *snippetParser) newStop(st SnippetStop) parsedStop {
	p.nextStopID++
	return parsedStop{SnippetStop: st, id: p.nextStopID}
}

func (p *snippetParser) adoptStops(owner parsedStop, stops []parsedStop) []parsedStop {
	for i := range stops {
		stops[i].owners = append(stops[i].owners, owner.id)
	}
	return stops
}

func (p *snippetParser) segment(stopAtBrace bool) ([]rune, []parsedStop, bool) {
	var out []rune
	var stops []parsedStop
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

func (p *snippetParser) placeholder() ([]rune, []parsedStop, bool) {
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
		return nil, []parsedStop{p.newStop(SnippetStop{Index: index})}, true
	}
	name, ok := p.identifier()
	if !ok {
		p.i = start
		return nil, nil, false
	}
	value, known := p.variable(name)
	if !known {
		st := p.newStop(SnippetStop{Index: unknownVariableStop, Length: len([]rune(name))})
		st.defined = true
		return []rune(name), []parsedStop{st}, true
	}
	return []rune(value), nil, true
}

func (p *snippetParser) bracedPlaceholder(start int) ([]rune, []parsedStop, bool) {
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
			st := p.newStop(SnippetStop{Index: unknownVariableStop, Length: len([]rune(name))})
			st.defined = true
			return []rune(name), []parsedStop{st}, true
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
	case '/':
		tr, ok := p.transform()
		if !ok {
			p.i = start
			return nil, nil, false
		}
		value, known := p.variable(name)
		if !known {
			st := p.newStop(SnippetStop{Index: unknownVariableStop, Length: len([]rune(name))})
			st.defined = true
			return []rune(name), []parsedStop{st}, true
		}
		return []rune(tr.apply(value)), nil, true
	default:
		p.i = start
		return nil, nil, false
	}
}

type snippetTransform struct {
	re     *regexp.Regexp
	format []rune
	global bool
}

func (p *snippetParser) transform() (snippetTransform, bool) {
	var tr snippetTransform
	if p.i >= len(p.src) || p.src[p.i] != '/' {
		return tr, false
	}
	p.i++
	regex, ok := p.readTransformPart('/', false)
	if !ok {
		return tr, false
	}
	format, ok := p.readTransformPart('/', true)
	if !ok {
		return tr, false
	}
	var opts []rune
	for p.i < len(p.src) && p.src[p.i] != '}' {
		opts = append(opts, p.src[p.i])
		p.i++
	}
	if p.i >= len(p.src) {
		return tr, false
	}
	p.i++ // '}'

	pattern := strings.ReplaceAll(string(regex), `\/`, `/`)
	options := string(opts)
	var flags string
	if strings.ContainsRune(options, 'i') {
		flags += "i"
	}
	if strings.ContainsRune(options, 'm') {
		flags += "m"
	}
	if strings.ContainsRune(options, 's') {
		flags += "s"
	}
	if flags != "" {
		pattern = "(?" + flags + ")" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return tr, false
	}
	tr.re = re
	tr.format = format
	tr.global = strings.ContainsRune(options, 'g')
	return tr, true
}

func (p *snippetParser) readTransformPart(delim rune, nestedFormat bool) ([]rune, bool) {
	var out []rune
	formatDepth := 0
	for p.i < len(p.src) {
		r := p.src[p.i]
		if r == '\\' && p.i+1 < len(p.src) {
			out = append(out, r, p.src[p.i+1])
			p.i += 2
			continue
		}
		if nestedFormat && r == '$' && p.i+1 < len(p.src) && p.src[p.i+1] == '{' {
			out = append(out, r, p.src[p.i+1])
			p.i += 2
			formatDepth++
			continue
		}
		if nestedFormat && r == '}' && formatDepth > 0 {
			out = append(out, r)
			p.i++
			formatDepth--
			continue
		}
		if r == delim && formatDepth == 0 {
			p.i++
			return out, true
		}
		out = append(out, r)
		p.i++
	}
	return nil, false
}

func (t snippetTransform) apply(value string) string {
	var matches [][]int
	if t.global {
		matches = t.re.FindAllStringSubmatchIndex(value, -1)
	} else if loc := t.re.FindStringSubmatchIndex(value); loc != nil {
		matches = [][]int{loc}
	}
	if len(matches) == 0 {
		if transformFormatHasElse(t.format) {
			return expandTransformFormat(t.format, value, nil)
		}
		return value
	}
	var b strings.Builder
	last := 0
	for _, loc := range matches {
		if loc[0] < last {
			continue
		}
		b.WriteString(value[last:loc[0]])
		b.WriteString(expandTransformFormat(t.format, value, loc))
		last = loc[1]
	}
	b.WriteString(value[last:])
	return b.String()
}

func expandTransformFormat(format []rune, value string, loc []int) string {
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		r := format[i]
		if r == '\\' && i+1 < len(format) {
			i++
			b.WriteRune(format[i])
			continue
		}
		if r != '$' {
			b.WriteRune(r)
			continue
		}
		if i+1 >= len(format) {
			b.WriteRune('$')
			continue
		}
		next := format[i+1]
		if next == '$' {
			b.WriteRune('$')
			i++
			continue
		}
		if isDigit(next) {
			j := i + 1
			for j < len(format) && isDigit(format[j]) {
				j++
			}
			n, err := strconv.Atoi(string(format[i+1 : j]))
			if err != nil {
				i = j - 1
				continue
			}
			b.WriteString(transformGroup(value, loc, n))
			i = j - 1
			continue
		}
		if next == '{' {
			j := transformFormatEnd(format, i+2)
			if j < 0 {
				b.WriteRune('$')
				continue
			}
			b.WriteString(expandTransformBraced(value, loc, string(format[i+2:j])))
			i = j
			continue
		}
		b.WriteRune('$')
	}
	return b.String()
}

func expandTransformBraced(value string, loc []int, inner string) string {
	digits := 0
	for digits < len(inner) && isDigit(rune(inner[digits])) {
		digits++
	}
	if digits == 0 {
		return ""
	}
	n, err := strconv.Atoi(inner[:digits])
	if err != nil {
		return ""
	}
	group := transformGroup(value, loc, n)
	rest := inner[digits:]
	if rest == "" {
		return group
	}
	if after, ok := strings.CutPrefix(rest, ":/"); ok {
		switch after {
		case "upcase":
			return strings.ToUpper(group)
		case "downcase":
			return strings.ToLower(group)
		case "capitalize":
			if group == "" {
				return group
			}
			runes := []rune(group)
			return strings.ToUpper(string(runes[0])) + strings.ToLower(string(runes[1:]))
		}
		return group
	}
	if len(rest) < 2 || !strings.HasPrefix(rest, ":") {
		return group
	}
	switch rest[1] {
	case '+':
		if group != "" {
			return expandTransformLiteral([]rune(rest[2:]), value, loc)
		}
		return ""
	case '?':
		ifText, elseText, hasElse := splitTransformCondition(rest[2:])
		if group != "" {
			return expandTransformLiteral([]rune(ifText), value, loc)
		}
		if hasElse {
			return expandTransformLiteral([]rune(elseText), value, loc)
		}
		return ""
	case '-':
		if group == "" {
			return expandTransformLiteral([]rune(rest[2:]), value, loc)
		}
		return group
	default:
		if group == "" {
			return expandTransformLiteral([]rune(rest[1:]), value, loc)
		}
		return group
	}
}

func expandTransformLiteral(format []rune, value string, loc []int) string {
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		r := format[i]
		if r == '\\' && i+1 < len(format) {
			i++
			b.WriteRune(format[i])
			continue
		}
		if r != '$' {
			b.WriteRune(r)
			continue
		}
		if i+1 >= len(format) {
			b.WriteRune('$')
			continue
		}
		next := format[i+1]
		if next == '$' {
			b.WriteRune('$')
			i++
			continue
		}
		if next == '{' {
			j := transformFormatEnd(format, i+2)
			if j >= 0 {
				inner := string(format[i+2 : j])
				if transformBracedIsFormat(inner) {
					b.WriteString(expandTransformBraced(value, loc, inner))
					i = j
					continue
				}
			}
		}
		b.WriteRune('$')
	}
	return b.String()
}

func transformBracedIsFormat(inner string) bool {
	digits := 0
	for digits < len(inner) && isDigit(rune(inner[digits])) {
		digits++
	}
	return digits > 0 && digits < len(inner) && inner[digits] == ':'
}

func transformFormatEnd(format []rune, start int) int {
	depth := 1
	for j := start; j < len(format); j++ {
		if format[j] == '\\' && j+1 < len(format) {
			j++
			continue
		}
		if format[j] == '$' && j+1 < len(format) && format[j+1] == '{' {
			depth++
			j++
			continue
		}
		if format[j] == '}' {
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func splitTransformCondition(s string) (string, string, bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == '$' && i+1 < len(s) && s[i+1] == '{' {
			depth++
			i++
			continue
		}
		if s[i] == '}' && depth > 0 {
			depth--
			continue
		}
		if s[i] == ':' && depth == 0 {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

func transformFormatHasElse(format []rune) bool {
	for i := 0; i < len(format); i++ {
		if format[i] == '\\' && i+1 < len(format) {
			i++
			continue
		}
		if format[i] != '$' || i+1 >= len(format) || format[i+1] != '{' {
			continue
		}
		depth := 1
		j := i + 2
		for j < len(format) && depth > 0 {
			if format[j] == '\\' && j+1 < len(format) {
				j += 2
				continue
			}
			if format[j] == '$' && j+1 < len(format) && format[j+1] == '{' {
				depth++
				j += 2
				continue
			}
			if format[j] == '}' {
				depth--
				if depth == 0 {
					break
				}
			}
			j++
		}
		if depth == 0 {
			if transformBracedHasElse(string(format[i+2 : j])) {
				return true
			}
			i = j
		}
	}
	return false
}

func transformBracedHasElse(inner string) bool {
	digits := 0
	for digits < len(inner) && isDigit(rune(inner[digits])) {
		digits++
	}
	if digits == 0 {
		return false
	}
	rest := inner[digits:]
	if strings.HasPrefix(rest, ":/") || strings.HasPrefix(rest, ":+") {
		return false
	}
	if strings.HasPrefix(rest, ":?") {
		_, elseText, ok := splitTransformCondition(rest[2:])
		return ok && elseText != ""
	}
	if strings.HasPrefix(rest, ":-") {
		return rest[2:] != ""
	}
	return strings.HasPrefix(rest, ":") && rest[1:] != ""
}

func transformGroup(value string, loc []int, n int) string {
	if n < 0 || n >= len(loc)/2 {
		return ""
	}
	start, end := loc[2*n], loc[2*n+1]
	if start < 0 {
		return ""
	}
	return value[start:end]
}

func (p *snippetParser) bracedNumber(start int) ([]rune, []parsedStop, bool) {
	index, ok := p.number()
	if !ok || p.i >= len(p.src) {
		p.i = start
		return nil, nil, false
	}
	switch p.src[p.i] {
	case '}':
		p.i++
		return nil, []parsedStop{p.newStop(SnippetStop{Index: index})}, true
	case ':':
		p.i++
		text, childStops, closed := p.segment(true)
		if !closed {
			p.markUnclosed(start)
			return nil, nil, false
		}
		p.i++ // '}'
		owner := p.newStop(SnippetStop{Index: index, Length: len(text)})
		owner.defined = true
		stops := make([]parsedStop, 0, 1+len(childStops))
		stops = append(stops, owner)
		stops = append(stops, p.adoptStops(owner, childStops)...)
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

func (p *snippetParser) choice(start, index int) ([]rune, []parsedStop, bool) {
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
			st := p.newStop(SnippetStop{Index: index, Length: len(text)})
			st.defined = true
			return text, []parsedStop{st}, true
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
