package symbolindex

import (
	"strings"
	"unicode"
)

// ExtractCSharp extracts type and member declarations from C# source with a
// tolerant token scan: comments and literals are blanked first, then a
// brace-tracking pass records declarations at type depth. It is ctags-level
// by design: declaration names and positions are exact, but no semantic
// resolution happens (overloads, partials, and preprocessor branches are
// recorded as written).
func ExtractCSharp(path string, content []byte) []Record {
	srcLines := make([][]rune, 0, 16)
	for _, ln := range strings.Split(string(content), "\n") {
		srcLines = append(srcLines, []rune(ln))
	}
	// toUTF16 converts a rune column in the original source to UTF-16
	// code units. Tokenizer columns are rune indexes (comment blanking
	// preserves rune positions); records store UTF-16 so extracted and
	// server-supplied symbols share one column unit. Prefix widths are
	// cached per line so many records on one line stay linear.
	prefixWidths := make(map[int][]int)
	toUTF16 := func(line, runeCol int) int {
		if line < 0 || line >= len(srcLines) {
			return runeCol
		}
		p, ok := prefixWidths[line]
		if !ok {
			rs := srcLines[line]
			p = make([]int, len(rs)+1)
			for i, r := range rs {
				p[i+1] = p[i] + utf16Width(r)
			}
			prefixWidths[line] = p
		}
		if runeCol < 0 {
			return 0
		}
		if runeCol >= len(p) {
			return p[len(p)-1]
		}
		return p[runeCol]
	}
	toks := tokenize(stripCommentsAndStrings([]rune(string(content))))
	var records []Record
	type typeCtx struct {
		name  string
		kind  int
		depth int
		enum  bool
	}
	var stack []typeCtx
	var pendingName string
	var pendingKind int
	var pendingTok token
	var pendingEnum bool
	var pendingBases []string
	hasPending := false
	braceDepth, bracketDepth, parenDepth, angleDepth := 0, 0, 0, 0
	headerStart := 0
	recorded := false

	containerName := func() string {
		name := ""
		for i, ctx := range stack {
			if i > 0 {
				name += "."
			}
			name += ctx.name
		}
		return name
	}
	topDepth := func() int {
		if len(stack) == 0 {
			return 0
		}
		return stack[len(stack)-1].depth
	}
	atTypeLevel := func() bool {
		return len(stack) == 0 || braceDepth == topDepth()
	}
	headerHas := func(from, to int, text string) bool {
		for j := from; j < to && j < len(toks); j++ {
			if toks[j].text == text {
				return true
			}
		}
		return false
	}
	lastIdentBefore := func(upto int) int {
		for j := upto - 1; j >= headerStart; j-- {
			if toks[j].text == "(" || toks[j].text == ")" {
				return -1
			}
			if toks[j].ident {
				return j
			}
		}
		return -1
	}
	add := func(tok token, name string, kind int, container string) {
		records = append(records, Record{
			Name: name, Kind: kind, Container: container, Path: path,
			Line: tok.line, Col: toUTF16(tok.line, tok.col), EndLine: tok.line, EndCol: toUTF16(tok.line, tok.col+len([]rune(name))),
		})
	}
	memberKind := func(upto, defaultKind int) int {
		if headerHas(headerStart, upto, "event") {
			return KindEvent
		}
		return defaultKind
	}
	// declaratorNameOK reports whether the ident at ni can be a declarator
	// name: after a type token, or as a continuation declarator right
	// after a comma (`int a, b;`).
	declaratorNameOK := func(ni int) bool {
		return ni > headerStart || (ni == headerStart && ni > 0 && toks[ni-1].text == ",")
	}
	// parseBases returns the simple names in a type declaration's base
	// list (`: IFoo, NS.Bar<T>` -> [IFoo Bar]) scanning from the token
	// after the type name, or nil when there is no base list.
	parseBases := func(from int) []string {
		angle, paren := 0, 0
		colon := -1
		// Bound the lookahead: an incomplete declaration with an
		// unclosed '<' would otherwise walk to EOF per occurrence.
		for i := from; i < len(toks) && i-from <= 1024; i++ {
			switch toks[i].text {
			case "<":
				angle++
			case ">":
				if angle > 0 {
					angle--
				}
			case "(":
				paren++
			case ")":
				if paren > 0 {
					paren--
				}
			case ":", "{", ";", "=":
				if angle == 0 && paren == 0 {
					if toks[i].text == ":" {
						colon = i
					} else {
						return nil
					}
				}
			case "where":
				if angle == 0 && paren == 0 {
					return nil
				}
			}
			if colon >= 0 {
				break
			}
		}
		if colon < 0 {
			return nil
		}
		var bases []string
		angle, paren = 0, 0
		skipParens := false
		last := ""
		flush := func() {
			if last != "" {
				bases = append(bases, last)
				last = ""
			}
		}
		for i := colon + 1; i < len(toks) && i-colon <= 2048; i++ {
			tk := toks[i]
			if skipParens {
				switch tk.text {
				case "(":
					paren++
				case ")":
					paren--
					if paren == 0 {
						skipParens = false
					}
				}
				continue
			}
			switch tk.text {
			case "<":
				angle++
			case ">":
				if angle > 0 {
					angle--
				}
			case "(":
				flush()
				skipParens = true
				paren = 1
			case ",":
				if angle == 0 {
					flush()
				}
			case "{", ";":
				if angle == 0 {
					flush()
					return bases
				}
			case "where":
				if angle == 0 {
					flush()
					return bases
				}
			default:
				if tk.ident && angle == 0 {
					last = tk.text
				}
			}
		}
		flush()
		return bases
	}

	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		switch tok.text {
		case "[":
			bracketDepth++
			continue
		case "]":
			if bracketDepth > 0 {
				bracketDepth--
			}
			continue
		case "(":
			if len(stack) > 0 && atTypeLevel() && parenDepth == 0 && bracketDepth == 0 && !recorded && !hasPending {
				tryMethod(toks, i, headerStart, stack[len(stack)-1].name, containerName(), func(t token, name string, kind int) {
					add(t, name, kind, containerName())
					recorded = true
				})
			}
			parenDepth++
			continue
		case ")":
			if parenDepth > 0 {
				parenDepth--
			}
			continue
		case "{":
			if hasPending && parenDepth == 0 {
				add(pendingTok, pendingName, pendingKind, containerName())
				records[len(records)-1].Bases = pendingBases
				stack = append(stack, typeCtx{name: pendingName, kind: pendingKind, depth: braceDepth + 1, enum: pendingEnum})
				hasPending = false
				pendingBases = nil
			} else if len(stack) > 0 && atTypeLevel() && parenDepth == 0 && bracketDepth == 0 && !recorded {
				if i > headerStart && toks[i-1].ident && !headerHas(headerStart, i, "=") && !headerHas(headerStart, i, "(") {
					kind := memberKind(i, KindProperty)
					add(toks[i-1], toks[i-1].text, kind, containerName())
					recorded = true
				}
			}
			braceDepth++
			headerStart = i + 1
			recorded = false
			angleDepth = 0
			continue
		case "}":
			braceDepth--
			for len(stack) > 0 && stack[len(stack)-1].depth > braceDepth {
				stack = stack[:len(stack)-1]
			}
			headerStart = i + 1
			recorded = false
			angleDepth = 0
			hasPending = false
			continue
		}
		if parenDepth > 0 || bracketDepth > 0 {
			continue
		}
		if tok.text == "<" && !recorded {
			angleDepth++
			continue
		}
		if tok.text == ">" && !recorded {
			if angleDepth > 0 {
				angleDepth--
			}
			continue
		}
		if tok.ident && tok.text == "delegate" && atTypeLevel() {
			// delegate <return> Name<...>(...); — the name sits before the
			// parameter list, not right after the keyword.
			for j := i + 1; j < len(toks) && j <= i+512 && toks[j].text != ";" && toks[j].text != "{"; j++ {
				if toks[j].text != "(" {
					continue
				}
				ni := j - 1
				if ni >= 0 && toks[ni].text == ">" {
					depth := 0
					for k := ni; k > i; k-- {
						if toks[k].text == ">" {
							depth++
						}
						if toks[k].text == "<" {
							depth--
							if depth == 0 {
								ni = k - 1
								break
							}
						}
					}
				}
				if ni > i && toks[ni].ident {
					pendingName, pendingKind, pendingTok, pendingEnum, hasPending = toks[ni].text, KindFunction, toks[ni], false, true
					i = ni
				}
				break
			}
			continue
		}
		if tok.ident && isTypeKeyword(tok.text) && atTypeLevel() && !hasPending && !recorded {
			kind := typeKeywordKind(tok.text)
			j := i + 1
			if tok.text == "record" {
				for j < len(toks) && (toks[j].text == "struct" || toks[j].text == "class") {
					kind = typeKeywordKind(toks[j].text)
					j++
				}
			}
			if j < len(toks) && toks[j].ident {
				pendingName, pendingKind, pendingTok, pendingEnum, hasPending = toks[j].text, kind, toks[j], tok.text == "enum", true
				pendingBases = parseBases(j + 1)
				i = j
			}
			continue
		}
		if len(stack) > 0 && stack[len(stack)-1].enum && braceDepth == topDepth() && tok.ident {
			prev := ""
			if i > 0 {
				prev = toks[i-1].text
			}
			if prev == "{" || prev == "," || prev == "]" {
				add(tok, tok.text, KindEnumMember, containerName())
				recorded = true
			}
			continue
		}
		if tok.text == ";" && hasPending && parenDepth == 0 {
			// Bodyless type declaration (delegate, positional record).
			add(pendingTok, pendingName, pendingKind, containerName())
			records[len(records)-1].Bases = pendingBases
			hasPending = false
			pendingBases = nil
			headerStart = i + 1
			recorded = false
			angleDepth = 0
			continue
		}
		if !atTypeLevel() || len(stack) == 0 {
			continue
		}
		switch tok.text {
		case "=":
			if !recorded {
				if ni := lastIdentBefore(i); declaratorNameOK(ni) {
					kind := memberKind(i, KindField)
					if i+1 < len(toks) && toks[i+1].text == ">" {
						kind = memberKind(i, KindProperty)
					}
					add(toks[ni], toks[ni].text, kind, containerName())
					recorded = true
				}
			}
		case ",":
			if angleDepth == 0 {
				if !recorded {
					if ni := lastIdentBefore(i); declaratorNameOK(ni) {
						add(toks[ni], toks[ni].text, memberKind(i, KindField), containerName())
					}
				}
				headerStart = i + 1
				recorded = false
			}
		case ";":
			if !recorded {
				if ni := lastIdentBefore(i); declaratorNameOK(ni) {
					add(toks[ni], toks[ni].text, memberKind(i, KindField), containerName())
				}
			}
			headerStart = i + 1
			recorded = false
			angleDepth = 0
		}
	}
	return records
}

func isTypeKeyword(s string) bool {
	switch s {
	case "class", "struct", "interface", "enum", "record", "delegate":
		return true
	}
	return false
}

func typeKeywordKind(s string) int {
	switch s {
	case "struct":
		return KindStruct
	case "interface":
		return KindInterface
	case "enum":
		return KindEnum
	case "delegate":
		return KindFunction
	default:
		return KindClass
	}
}

var nonMethodNames = map[string]bool{
	"if": true, "for": true, "foreach": true, "while": true, "switch": true,
	"catch": true, "using": true, "lock": true, "return": true, "new": true,
	"typeof": true, "sizeof": true, "checked": true, "unchecked": true,
}

// tryMethod records a method/constructor declaration when the '(' at i
// opens a declaration parameter list rather than an invocation/initializer.
func tryMethod(toks []token, i, headerStart int, enclosingType, container string, add func(tok token, name string, kind int)) {
	j := i - 1
	if j < headerStart {
		return
	}
	if toks[j].text == ">" {
		depth := 0
		for k := j; k >= headerStart; k-- {
			if toks[k].text == ">" {
				depth++
			}
			if toks[k].text == "<" {
				depth--
				if depth == 0 {
					j = k - 1
					break
				}
			}
		}
	}
	if j < headerStart || !toks[j].ident {
		return
	}
	name := toks[j].text
	if nonMethodNames[name] {
		return
	}
	if j > headerStart && (toks[j-1].text == "operator" || toks[j-1].text == "new") {
		return
	}
	for k := headerStart; k < j; k++ {
		if toks[k].text == "=" {
			return
		}
	}
	depth := 0
	k := i
	for k < len(toks) && k-i <= 4096 {
		if toks[k].text == "(" {
			depth++
		}
		if toks[k].text == ")" {
			depth--
			if depth == 0 {
				break
			}
		}
		k++
	}
	if k >= len(toks) || k+1 >= len(toks) {
		return
	}
	next := toks[k+1]
	isArrow := next.text == "=>" || (next.text == "=" && k+2 < len(toks) && toks[k+2].text == ">")
	// A constructor may carry a `: base(...)` / `: this(...)`
	// initializer; recording it here also suppresses the initializer
	// call itself being mistaken for a method via the recorded flag.
	isCtorInitializer := next.text == ":" && name == enclosingType && k+2 < len(toks) && (toks[k+2].text == "base" || toks[k+2].text == "this")
	if next.text == "{" || isArrow || next.text == ";" || isCtorInitializer || (next.ident && next.text == "where") {
		if name == enclosingType {
			add(toks[j], name, KindConstructor)
		} else {
			add(toks[j], name, KindMethod)
		}
	}
}

type token struct {
	text  string
	ident bool
	line  int
	col   int
}

// utf16Width is the number of UTF-16 code units a rune occupies. Record
// columns are stored in UTF-16 units (the LSP convention) so extracted
// and server-supplied symbols share one column unit end to end.
func utf16Width(r rune) int {
	if r > 0xFFFF {
		return 2
	}
	return 1
}

// identPartRune reports whether r can continue a C# identifier: letter,
// decimal digit, combining mark, or connector punctuation.
func identPartRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) ||
		unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Pc, r)
}

func tokenize(r []rune) []token {
	var toks []token
	line, col := 0, 0
	for i := 0; i < len(r); {
		c := r[i]
		if c == '\n' {
			line++
			col = 0
			i++
			continue
		}
		if unicode.IsSpace(c) {
			col++
			i++
			continue
		}
		startLine, startCol := line, col
		if c == '@' && i+1 < len(r) && (unicode.IsLetter(r[i+1]) || r[i+1] == '_') {
			j := i + 1
			for j < len(r) && (identPartRune(r[j])) {
				j++
			}
			toks = append(toks, token{text: string(r[i+1 : j]), ident: true, line: startLine, col: startCol + 1})
			col += j - i
			i = j
			continue
		}
		if unicode.IsLetter(c) || c == '_' {
			j := i
			for j < len(r) && (identPartRune(r[j])) {
				j++
			}
			toks = append(toks, token{text: string(r[i:j]), ident: true, line: startLine, col: startCol})
			col += j - i
			i = j
			continue
		}
		if unicode.IsDigit(c) {
			j := i
			for j < len(r) && (identPartRune(r[j])) {
				j++
			}
			toks = append(toks, token{text: string(r[i:j]), line: startLine, col: startCol})
			col += j - i
			i = j
			continue
		}
		toks = append(toks, token{text: string(c), line: startLine, col: startCol})
		col++
		i++
	}
	return toks
}

// stripCommentsAndStrings blanks comment, string, and char literal content
// (preserving newlines and rune positions) so declaration-like text inside
// them never reaches the tokenizer.
func stripCommentsAndStrings(r []rune) []rune {
	out := make([]rune, len(r))
	copy(out, r)
	blank := func(from, to int) {
		for j := from; j < to && j < len(out); j++ {
			if out[j] != '\n' {
				out[j] = ' '
			}
		}
	}
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case c == '/' && i+1 < len(r) && r[i+1] == '/':
			j := i
			for j < len(r) && r[j] != '\n' {
				j++
			}
			blank(i, j)
			i = j
		case c == '/' && i+1 < len(r) && r[i+1] == '*':
			j := i + 2
			for j+1 < len(r) && !(r[j] == '*' && r[j+1] == '/') {
				j++
			}
			end := min(j+2, len(r))
			blank(i, end)
			i = end
		case c == '"' || c == '@' || c == '$':
			if stringQuoteAt(r, i) >= 0 {
				j := scanStringLiteral(r, i)
				blank(i, j)
				i = j
			} else {
				// Consume a rejected prefix run once: rescanning it from
				// every position is quadratic in the run length.
				i = prefixRunEnd(r, i)
			}
		case c == '\'':
			if j := scanCharLiteral(r, i); j > i {
				blank(i, j)
				i = j
			} else {
				i++
			}
		default:
			i++
		}
	}
	return out
}

// stringQuoteAt returns the opening-quote index if a string literal starts
// at i (after optional @/$ prefixes), or -1.
func stringQuoteAt(r []rune, i int) int {
	j := i
	if j < len(r) && r[j] == '@' {
		j++
	}
	for j < len(r) && r[j] == '$' {
		j++
	}
	if j < len(r) && r[j] == '@' {
		j++
	}
	if j < len(r) && r[j] == '"' {
		return j
	}
	return -1
}

// prefixRunEnd returns the end of the consecutive @/$ prefix run at i.
func prefixRunEnd(r []rune, i int) int {
	for i < len(r) && (r[i] == '@' || r[i] == '$') {
		i++
	}
	return i
}

// scanCharLiteral returns the exclusive end of the char literal at i, or -1
// when no valid literal starts there.
func scanCharLiteral(r []rune, i int) int {
	j := i + 1
	for j < len(r) && j <= i+8 {
		if r[j] == '\\' {
			j += 2
			continue
		}
		if r[j] == '\'' {
			return j + 1
		}
		if r[j] == '\n' {
			break
		}
		j++
	}
	return -1
}

// scanStringLiteral returns the exclusive end of the string literal starting
// at i. Interpolation holes are scanned as code (with recursively scanned
// nested strings and comments) so braces and quotes inside them never leak
// into the surrounding text; the caller blanks the whole span.
func scanStringLiteral(r []rune, start int) int {
	i := start
	verbatim := false
	dollars := 0
	if i < len(r) && r[i] == '@' {
		verbatim = true
		i++
	}
	for i < len(r) && r[i] == '$' {
		dollars++
		i++
	}
	if i < len(r) && r[i] == '@' {
		verbatim = true
		i++
	}
	quotes := 0
	for i+quotes < len(r) && r[i+quotes] == '"' {
		quotes++
	}
	raw := !verbatim && quotes >= 3
	if raw {
		i += quotes
	} else {
		// Consume only the opening quote: a run of two is an empty
		// string, whose second quote must close it, not open a longer
		// literal that swallows following declarations.
		i++
	}
	holeDepth := 0
	for i < len(r) {
		if holeDepth > 0 {
			switch {
			case r[i] == '/' && i+1 < len(r) && r[i+1] == '/':
				for i < len(r) && r[i] != '\n' {
					i++
				}
			case r[i] == '/' && i+1 < len(r) && r[i+1] == '*':
				i += 2
				for i+1 < len(r) && !(r[i] == '*' && r[i+1] == '/') {
					i++
				}
				i = min(i+2, len(r))
			case (r[i] == '"' || r[i] == '@' || r[i] == '$') && stringQuoteAt(r, i) >= 0:
				i = scanStringLiteral(r, i)
			case (r[i] == '@' || r[i] == '$') && stringQuoteAt(r, i) < 0:
				i = prefixRunEnd(r, i)
			case r[i] == '\'':
				if j := scanCharLiteral(r, i); j > i {
					i = j
				} else {
					i++
				}
			case r[i] == '{':
				holeDepth++
				i++
			case r[i] == '}':
				holeDepth--
				i++
			default:
				i++
			}
			continue
		}
		if raw {
			if r[i] == '"' {
				j := i
				for j < len(r) && r[j] == '"' {
					j++
				}
				if j-i >= quotes {
					return j
				}
				i = j
				continue
			}
		} else if verbatim {
			if r[i] == '"' {
				if i+1 < len(r) && r[i+1] == '"' {
					i += 2
					continue
				}
				return i + 1
			}
		} else {
			if r[i] == '\\' {
				i += 2
				continue
			}
			if r[i] == '"' {
				return i + 1
			}
			if r[i] == '\n' {
				return i
			}
		}
		if dollars > 0 && (r[i] == '{' || r[i] == '}') {
			j := i
			for j < len(r) && r[j] == r[i] {
				j++
			}
			run := j - i
			consumed := 0
			for run-consumed >= dollars {
				if dollars == 1 && run-consumed >= 2 {
					// {{ and }} are escaped literal braces.
					consumed += 2
					continue
				}
				if r[i] == '{' {
					holeDepth = 1
				}
				consumed += dollars
				break
			}
			if consumed == 0 {
				consumed = run
			}
			i += consumed
			continue
		}
		i++
	}
	return i
}
