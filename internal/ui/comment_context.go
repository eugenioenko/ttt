package ui

import "strings"

// textContext is the syntax a line starts in when no highlighter can report it.
// textContextUnknown leaves the line unchanged instead of guessing a comment
// form that could break the surrounding syntax.
type textContext int

const (
	textContextUnknown textContext = iota
	textContextMarkup
	textContextScript
	textContextStyle
	textContextExpression
	textContextVerbatim
	textContextCode
	textContextJSXMarkup
	textContextJSXRoot
)

// isContextCommentLanguage reports whether a language needs a different comment
// form per line. Every other language has one fixed form for the whole file,
// such as WebAssembly's ";;", so its language-wide delimiters always stand.
func isContextCommentLanguage(lang string) bool {
	switch lang {
	case "svelte", "twig", "vue":
		return true
	}
	return isJSXLanguage(lang)
}

// classifyTextContexts classifies each line's starting syntax from the buffer
// text alone, so comment toggling still works with syntax coloring disabled.
func classifyTextContexts(lines []string, lang string) []textContext {
	switch lang {
	case "svelte", "twig", "vue":
		return scanMarkupContexts(lines, lang)
	}
	return scanJSXContexts(lines)
}

// textContextDelimiters maps a classified line to its comment delimiters.
func textContextDelimiters(lang string, ctx textContext, line string) lineCommentDelims {
	skip := lineCommentDelims{skip: true, col: -1}
	switch lang {
	case "vue":
		switch ctx {
		case textContextScript:
			return lineCommentDelims{prefix: "//", col: -1}
		case textContextStyle:
			return lineCommentDelims{prefix: "/*", postfix: "*/", col: -1}
		case textContextMarkup:
			return lineCommentDelims{prefix: "<!--", postfix: "-->", col: -1}
		}
	case "svelte":
		switch ctx {
		case textContextScript:
			return lineCommentDelims{prefix: "//", col: -1}
		case textContextStyle:
			return lineCommentDelims{prefix: "/*", postfix: "*/", col: -1}
		case textContextExpression:
			// A comment marker on either brace of an expression spanning lines
			// would leave the template unbalanced, so those lines stay unchanged.
			if closes, open := svelteBraceBalance(line, true); closes || open > 0 {
				return skip
			}
			return lineCommentDelims{prefix: "//", col: -1}
		case textContextMarkup:
			if _, open := svelteBraceBalance(line, false); open > 0 {
				return skip
			}
			return lineCommentDelims{prefix: "<!--", postfix: "-->", col: -1}
		}
	case "twig":
		switch ctx {
		case textContextScript:
			return lineCommentDelims{prefix: "//", col: -1}
		case textContextStyle:
			return lineCommentDelims{prefix: "/*", postfix: "*/", col: -1}
		case textContextVerbatim:
			// Twig comments are literal inside verbatim, so only an HTML
			// comment is recognized there.
			if strings.HasPrefix(strings.TrimLeft(line, " \t"), "{#") {
				return skip
			}
			return lineCommentDelims{prefix: "<!--", postfix: "-->", col: -1}
		case textContextMarkup:
			return lineCommentDelims{prefix: "{#", postfix: "#}", col: -1}
		}
	default:
		switch ctx {
		case textContextCode:
			return lineCommentDelims{prefix: "//", col: -1}
		case textContextJSXMarkup:
			return lineCommentDelims{prefix: "{/*", postfix: "*/}", col: -1}
		case textContextJSXRoot:
			// A root expression has no JSX child comment form, and a line
			// comment on it would orphan the children below.
			return skip
		}
	}
	return skip
}

type markupBlock int

const (
	blockNone markupBlock = iota
	blockScript
	blockStyle
)

type markupScanState struct {
	block     markupBlock
	tagName   string
	inTag     bool
	inComment bool
	verbatim  bool
	expr      int
}

// scanMarkupContexts tracks the <script>, <style>, template expression, and
// Twig verbatim regions of an SFC or template file. Once a construct cannot be
// followed any more, every remaining line is unknown so it stays untouched.
func scanMarkupContexts(lines []string, lang string) []textContext {
	svelte, twig := lang == "svelte", lang == "twig"
	contexts := make([]textContext, len(lines))
	var st markupScanState
	broken := false
	for i, line := range lines {
		if broken {
			contexts[i] = textContextUnknown
			continue
		}
		ctx, ok := scanMarkupLine(line, &st, svelte, twig)
		if !ok {
			contexts[i] = textContextUnknown
			broken = true
			continue
		}
		contexts[i] = ctx
	}
	return contexts
}

func scanMarkupLine(line string, st *markupScanState, svelte, twig bool) (textContext, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	switch st.block {
	case blockScript:
		if startsWithClosingTag(trimmed, "script") {
			st.block = blockNone
			return textContextMarkup, true
		}
		if containsClosingTag(line, "script") {
			return textContextScript, false
		}
		return textContextScript, true
	case blockStyle:
		if startsWithClosingTag(trimmed, "style") {
			st.block = blockNone
			return textContextMarkup, true
		}
		if containsClosingTag(line, "style") {
			return textContextStyle, false
		}
		return textContextStyle, true
	}
	if st.verbatim {
		if body, next, ok := scanTwigTag(trimmed, 0); ok && twigTagCommand(body) == "endverbatim" {
			st.verbatim = false
			// The closing tag line is markup, but a <script> or <style> that
			// follows the tag still opens its block for the lines below.
			if !scanMarkupText(line, len(line)-len(trimmed)+next, st, svelte, twig) {
				return textContextMarkup, false
			}
			return textContextMarkup, true
		}
		if next, ok := closeVerbatimOnSameLine(line, 0); ok {
			st.verbatim = false
			// Keep scanning past the tag so a <script> or <style> that follows it
			// on the same line still opens its block.
			if !scanMarkupText(line, next, st, svelte, twig) {
				return textContextVerbatim, false
			}
			return textContextVerbatim, true
		}
		return textContextVerbatim, true
	}
	kind := textContextMarkup
	if st.expr > 0 {
		kind = textContextExpression
	}
	if !scanMarkupText(line, 0, st, svelte, twig) {
		return kind, false
	}
	return kind, true
}

// scanMarkupText updates st while walking one line of markup from i. It reports
// false when a construct leaves the scan in a state that cannot be trusted.
func scanMarkupText(line string, i int, st *markupScanState, svelte, twig bool) bool {
	for i < len(line) {
		if st.block != blockNone {
			name := "script"
			if st.block == blockStyle {
				name = "style"
			}
			if next, ok := closeBlockOnSameLine(line, i, name); ok {
				st.block = blockNone
				i = next
				continue
			}
			return true
		}
		if st.verbatim {
			if next, ok := closeVerbatimOnSameLine(line, i); ok {
				st.verbatim = false
				i = next
				continue
			}
			return true
		}
		if st.inComment {
			// Inside an HTML comment everything up to --> is text, so tags there
			// must not open a block. The rest of the line is scanned normally.
			if end := strings.Index(line[i:], "-->"); end >= 0 {
				st.inComment = false
				i += end + 3
				continue
			}
			return true
		}
		if st.expr > 0 {
			next, ok := scanBraces(line, i, &st.expr)
			if !ok {
				return false
			}
			i = next
			continue
		}
		if st.inTag {
			end, _, closed := scanHTMLTagEnd(line, 0)
			if !closed {
				return true
			}
			applyMarkupTag(st, st.tagName)
			st.tagName = ""
			st.inTag = false
			i = end
			continue
		}
		switch {
		case strings.HasPrefix(line[i:], "<!--"):
			if end := strings.Index(line[i+4:], "-->"); end >= 0 {
				i += 4 + end + 3
				continue
			}
			st.inComment = true
			return true
		case line[i] == '<':
			next, ok := scanMarkupTag(line, i, st)
			if !ok {
				return false
			}
			i = next
			continue
		case svelte && line[i] == '{':
			st.expr = 1
			i++
			continue
		case (twig || !svelte) && strings.HasPrefix(line[i:], "{{"):
			end := strings.Index(line[i+2:], "}}")
			if end < 0 {
				return true
			}
			i += 2 + end + 2
			continue
		case twig && strings.HasPrefix(line[i:], "{#"):
			end := strings.Index(line[i+2:], "#}")
			if end < 0 {
				return true
			}
			i += 2 + end + 2
			continue
		case twig && strings.HasPrefix(line[i:], "{%"):
			body, next, ok := scanTwigTag(line, i)
			if !ok {
				return true
			}
			if body == "verbatim" {
				st.verbatim = true
			}
			i = next
			continue
		}
		i++
	}
	return true
}

// scanMarkupTag handles the tag at line[i] == '<'. It reports false for a
// closing script or style tag with no open block, where the scan has lost the
// syntax.
func scanMarkupTag(line string, i int, st *markupScanState) (int, bool) {
	j := i + 1
	closing := j < len(line) && line[j] == '/'
	if closing {
		j++
	}
	name, nameLen := markupTagName(line[j:])
	if name == "" {
		return i + 1, true
	}
	end, _, closed := scanHTMLTagEnd(line, j+nameLen)
	if closing {
		if name == "script" || name == "style" {
			return i, false
		}
		if !closed {
			return len(line), true
		}
		return end, true
	}
	if !closed {
		st.inTag = true
		st.tagName = name
		return len(line), true
	}
	applyMarkupTag(st, name)
	return end, true
}

func applyMarkupTag(st *markupScanState, name string) {
	switch name {
	case "script":
		st.block = blockScript
	case "style":
		st.block = blockStyle
	}
}

func markupTagName(rest string) (string, int) {
	n := 0
	for n < len(rest) {
		c := rest[n]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			n++
			continue
		}
		if n > 0 && (c >= '0' && c <= '9' || c == '-' || c == ':' || c == '_') {
			n++
			continue
		}
		break
	}
	if n == 0 {
		return "", 0
	}
	return strings.ToLower(rest[:n]), n
}

// scanHTMLTagEnd finds the '>' that closes a tag, skipping quoted attribute
// values. closed is false when the tag continues on a later line.
func scanHTMLTagEnd(line string, i int) (end int, selfClosing, closed bool) {
	for i < len(line) {
		switch line[i] {
		case '"', '\'':
			quote := line[i]
			j := strings.IndexByte(line[i+1:], quote)
			if j < 0 {
				return len(line), false, false
			}
			i += j + 2
			continue
		case '{':
			// A JSX or Svelte attribute expression may hold '>' and quotes.
			end, ok := skipTagExpression(line, i)
			if !ok {
				return len(line), false, false
			}
			i = end
			continue
		case '>':
			return i + 1, i > 0 && line[i-1] == '/', true
		}
		i++
	}
	return len(line), false, false
}

// skipTagExpression returns the index past the '}' matching the '{' at i. ok is
// false when the expression continues on a later line.
func skipTagExpression(line string, i int) (int, bool) {
	depth := 0
	for i < len(line) {
		switch c := line[i]; {
		case c == '\'' || c == '"' || c == '`':
			end := skipScriptLiteral(line, i)
			if end >= len(line) {
				return len(line), false
			}
			i = end + 1
			continue
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
		i++
	}
	return len(line), false
}

func closeBlockOnSameLine(line string, from int, name string) (int, bool) {
	idx := indexASCIIFold(line[from:], "</"+name)
	if idx < 0 {
		return from, false
	}
	gt := strings.IndexByte(line[from+idx:], '>')
	if gt < 0 {
		return from, false
	}
	return from + idx + gt + 1, true
}

// indexASCIIFold returns the byte offset of the ASCII string sub in s, ignoring
// ASCII letter case, or -1 when it is absent. Lowercasing a copy would shift
// offsets when s holds characters whose lowercase form has another byte length.
func indexASCIIFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if asciiEqualFold(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

func asciiEqualFold(a, b string) bool {
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if x >= 'A' && x <= 'Z' {
			x += 'a' - 'A'
		}
		if y >= 'A' && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// closeVerbatimOnSameLine returns the index just past a complete
// {% endverbatim %} tag at or after from. Literal text that merely contains the
// word, and a tag that does not close on the line, leave verbatim open.
func closeVerbatimOnSameLine(line string, from int) (int, bool) {
	for i := from; i < len(line); i++ {
		if !strings.HasPrefix(line[i:], "{%") {
			continue
		}
		body, next, ok := scanTwigTag(line, i)
		if !ok {
			return 0, false
		}
		if twigTagCommand(body) == "endverbatim" {
			return next, true
		}
		i = next - 1
	}
	return 0, false
}

func startsWithClosingTag(trimmed, name string) bool {
	return strings.HasPrefix(strings.ToLower(trimmed), "</"+name)
}

func containsClosingTag(line, name string) bool {
	return strings.Contains(strings.ToLower(line), "</"+name)
}

func twigTagCommand(body string) string {
	if idx := strings.IndexAny(body, " \t"); idx >= 0 {
		return body[:idx]
	}
	return body
}

func scanTwigTag(line string, i int) (body string, next int, ok bool) {
	end := strings.Index(line[i+2:], "%}")
	if end < 0 {
		return "", len(line), false
	}
	body = line[i+2 : i+2+end]
	body = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(body), "-"))
	body = strings.TrimSpace(strings.TrimSuffix(body, "-"))
	return body, i + 2 + end + 2, true
}

// scanBraces walks JavaScript inside a template expression, tracking brace
// depth across lines. It reports false when a string or comment stays open at
// the end of the line, where the depth can no longer be trusted.
func scanBraces(line string, i int, depth *int) (int, bool) {
	for i < len(line) {
		switch c := line[i]; {
		case c == '/' && i+1 < len(line) && line[i+1] == '/':
			return len(line), true
		case c == '/' && i+1 < len(line) && line[i+1] == '*':
			end := strings.Index(line[i+2:], "*/")
			if end < 0 {
				return len(line), false
			}
			i += end + 4
			continue
		case c == '\'' || c == '"' || c == '`':
			end := skipScriptLiteral(line, i)
			if end >= len(line) {
				return len(line), false
			}
			i = end + 1
			continue
		case c == '{':
			*depth++
		case c == '}':
			*depth--
			if *depth < 0 {
				return i, false
			}
			if *depth == 0 {
				return i + 1, true
			}
		}
		i++
	}
	return i, true
}

type jsxFrameKind int

const (
	jsxCodeFrame jsxFrameKind = iota
	jsxMarkupFrame
	jsxExprFrame
)

type jsxFrame struct {
	kind  jsxFrameKind
	depth int
	// skipClose marks an element whose opening line stays uncommented, so its
	// closing tag must stay uncommented too instead of being wrapped alone.
	skipClose bool
}

type jsxScanState struct {
	stack         []jsxFrame
	inTag         bool
	lineSkipped   bool
	tagSkipped    bool
	closedSkipped bool
}

// scanJSXContexts follows JSX/TSX markup and the expressions embedded in it.
// Lines whose leading context cannot be established stay unknown.
func scanJSXContexts(lines []string) []textContext {
	contexts := make([]textContext, len(lines))
	state := jsxScanState{stack: []jsxFrame{{kind: jsxCodeFrame}}}
	broken := false
	for i, line := range lines {
		if broken {
			contexts[i] = textContextUnknown
			continue
		}
		contexts[i] = jsxLineContext(&state, line)
		state.lineSkipped = contexts[i] == textContextJSXRoot
		if !scanJSXLine(line, &state) || len(state.stack) == 0 {
			contexts[i] = textContextUnknown
			broken = true
			continue
		}
		if state.closedSkipped {
			contexts[i] = textContextJSXRoot
			state.closedSkipped = false
		}
	}
	return contexts
}

func jsxLineContext(state *jsxScanState, line string) textContext {
	trimmed := strings.TrimLeft(line, " \t")
	// A JSX comment expression is only valid in markup, so recognizing it also
	// keeps a commented line classified the same way when toggling back.
	if state.inTag || strings.HasPrefix(trimmed, "{/*") {
		return textContextJSXMarkup
	}
	top := state.stack[len(state.stack)-1]
	switch top.kind {
	case jsxMarkupFrame:
		return textContextJSXMarkup
	case jsxExprFrame:
		// Inside an expression only a nested element starts markup; continuing
		// code of that expression stays code.
		if startsJSXTag(trimmed) {
			return textContextJSXMarkup
		}
		return textContextCode
	}
	// At code level an element begins a root expression rather than sitting in
	// a child position, so it has no {/* */} form to apply.
	if startsJSXTag(trimmed) {
		return textContextJSXRoot
	}
	return textContextCode
}

func startsJSXTag(trimmed string) bool {
	if len(trimmed) < 2 || trimmed[0] != '<' || jsxGenericArrowAt(trimmed, 0) {
		return false
	}
	c := trimmed[1]
	return c == '>' || c == '/' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func scanJSXLine(line string, state *jsxScanState) bool {
	i := 0
	for i < len(line) {
		if state.inTag {
			end, selfClosing, closed := scanHTMLTagEnd(line, i)
			if !closed {
				return true
			}
			state.inTag = false
			if !openJSXTag(state, selfClosing, state.tagSkipped) {
				return false
			}
			i = end
			continue
		}
		top := &state.stack[len(state.stack)-1]
		var next int
		var ok bool
		switch top.kind {
		case jsxMarkupFrame:
			next, ok = scanJSXMarkup(line, i, state)
		case jsxExprFrame:
			next, ok = scanJSXExpression(line, i, state)
		default:
			next, ok = scanJSXCode(line, i, state)
		}
		if !ok {
			return false
		}
		i = next
	}
	return true
}

// scanJSXCode locates a JSX element starting in plain code. A '<' that is a
// comparison or a type argument is not a tag and is skipped.
func scanJSXCode(line string, i int, state *jsxScanState) (int, bool) {
	for i < len(line) {
		switch c := line[i]; {
		case c == '/' && i+1 < len(line) && line[i+1] == '/':
			return len(line), true
		case c == '/' && i+1 < len(line) && line[i+1] == '*':
			end := strings.Index(line[i+2:], "*/")
			if end < 0 {
				return len(line), false
			}
			i += end + 4
			continue
		case c == '\'' || c == '"' || c == '`':
			end := skipScriptLiteral(line, i)
			if end >= len(line) {
				return len(line), false
			}
			i = end + 1
			continue
		case c == '<':
			if !jsxStartsAt(line, i) {
				i++
				continue
			}
			return scanJSXTagAt(line, i, state)
		}
		i++
	}
	return i, true
}

func scanJSXExpression(line string, i int, state *jsxScanState) (int, bool) {
	for i < len(line) {
		switch c := line[i]; {
		case c == '/' && i+1 < len(line) && line[i+1] == '/':
			return len(line), true
		case c == '/' && i+1 < len(line) && line[i+1] == '*':
			end := strings.Index(line[i+2:], "*/")
			if end < 0 {
				return len(line), false
			}
			i += end + 4
			continue
		case c == '\'' || c == '"' || c == '`':
			end := skipScriptLiteral(line, i)
			if end >= len(line) {
				return len(line), false
			}
			i = end + 1
			continue
		case c == '{':
			top := &state.stack[len(state.stack)-1]
			top.depth++
		case c == '}':
			top := &state.stack[len(state.stack)-1]
			top.depth--
			if top.depth < 0 {
				return i, false
			}
			if top.depth == 0 {
				state.stack = state.stack[:len(state.stack)-1]
			}
			return i + 1, true
		case c == '<':
			if !jsxStartsAt(line, i) {
				i++
				continue
			}
			return scanJSXTagAt(line, i, state)
		}
		i++
	}
	return i, true
}

func scanJSXMarkup(line string, i int, state *jsxScanState) (int, bool) {
	for i < len(line) {
		switch line[i] {
		case '{':
			state.stack = append(state.stack, jsxFrame{kind: jsxExprFrame, depth: 1})
			return i + 1, true
		case '<':
			return scanJSXTagAt(line, i, state)
		case '}':
			return i, false
		}
		i++
	}
	return i, true
}

// scanJSXTagAt parses the tag at line[i] == '<'. A self-closing tag and a
// fragment that closes on the line leave the frame stack unchanged.
func scanJSXTagAt(line string, i int, state *jsxScanState) (int, bool) {
	j := i + 1
	closing := j < len(line) && line[j] == '/'
	if closing {
		j++
	}
	if j < len(line) && line[j] == '>' {
		if closing {
			return j + 1, popJSXMarkup(state)
		}
		return j + 1, openJSXTag(state, false, state.lineSkipped)
	}
	name, nameLen := markupTagName(line[j:])
	if name == "" {
		return i + 1, true
	}
	end, selfClosing, closed := scanHTMLTagEnd(line, j+nameLen)
	if closing {
		if !closed {
			return len(line), true
		}
		return end, popJSXMarkup(state)
	}
	if !closed {
		state.inTag = true
		state.tagSkipped = state.lineSkipped
		return len(line), true
	}
	return end, openJSXTag(state, selfClosing, state.lineSkipped)
}

func openJSXTag(state *jsxScanState, selfClosing, skipped bool) bool {
	if selfClosing {
		return true
	}
	top := &state.stack[len(state.stack)-1]
	if top.kind == jsxMarkupFrame {
		top.depth++
		return true
	}
	state.stack = append(state.stack, jsxFrame{kind: jsxMarkupFrame, depth: 1, skipClose: skipped})
	return true
}

func popJSXMarkup(state *jsxScanState) bool {
	top := &state.stack[len(state.stack)-1]
	if top.kind != jsxMarkupFrame {
		return false
	}
	top.depth--
	if top.depth == 0 {
		if top.skipClose {
			state.closedSkipped = true
		}
		state.stack = state.stack[:len(state.stack)-1]
	}
	return true
}

// jsxStartsAt reports whether the '<' at i can open a JSX element rather than
// being a comparison, a generic type argument, or a generic arrow function.
func jsxStartsAt(line string, i int) bool {
	if jsxGenericArrowAt(line, i) {
		return false
	}
	j := i - 1
	for j >= 0 && (line[j] == ' ' || line[j] == '\t') {
		j--
	}
	if j < 0 {
		return true
	}
	switch line[j] {
	case '(', '=', '{', '[', ',', ':', '?', '&', '|', '>', ';', '+', '-', '*', '!':
		return true
	case 'n':
		return strings.HasSuffix(strings.TrimRight(line[:j+1], " \t"), "return")
	}
	return false
}

// jsxGenericArrowAt reports whether the '<' at i opens a TypeScript generic
// parameter list for an arrow function, as in <T,>(x: T) => x or
// <T extends X>(x: T) => x. TSX requires the comma or the extends clause to
// tell the list apart from a JSX element.
func jsxGenericArrowAt(line string, i int) bool {
	depth := 0
	for j := i; j < len(line); j++ {
		switch line[j] {
		case '<':
			depth++
		case '>':
			depth--
			if depth > 0 {
				continue
			}
			params := line[i+1 : j]
			if !strings.Contains(params, ",") && !strings.Contains(params, "extends") {
				return false
			}
			return strings.HasPrefix(strings.TrimLeft(line[j+1:], " \t"), "(")
		}
	}
	return false
}
