package lsp

// SemanticToken is one token of textDocument/semanticTokens/full, resolved to
// rune columns and a type name from the server's legend.
type SemanticToken struct {
	Line int
	// Start is the token's first rune on the line, Length its rune count.
	Start, Length            int
	Type                     string
	Readonly, DefaultLibrary bool
}

// utf16Scanner turns UTF-16 offsets into rune columns. Tokens arrive in line
// order with non-decreasing character offsets, so it keeps the scan position
// and walks each prefix only once instead of rescanning it per token.
type utf16Scanner struct {
	line     int
	runes    []rune
	consumed int
	col      int
}

func (s *utf16Scanner) toRune(lines []string, line, offset int) int {
	if s.line != line || s.runes == nil {
		s.line, s.runes, s.consumed, s.col = line, []rune(lines[line]), 0, 0
	}
	if offset < s.consumed {
		s.consumed, s.col = 0, 0
	}
	for i := s.col; i < len(s.runes); i++ {
		width := 1
		if s.runes[i] > 0xffff {
			width = 2
		}
		if offset-s.consumed < width {
			break
		}
		s.consumed += width
		s.col++
	}
	return s.col
}

// DecodeSemanticTokens expands the relative, delta-encoded data of a semantic
// tokens reply. Lines are needed to turn the UTF-16 character offsets on the
// wire into rune columns. A malformed list yields the tokens decoded before it.
func DecodeSemanticTokens(data []int, legend SemanticTokensLegend, lines []string) []SemanticToken {
	var readonly, defaultLibrary int
	for i, name := range legend.TokenModifiers {
		switch name {
		case "readonly":
			readonly = 1 << i
		case "defaultLibrary":
			defaultLibrary = 1 << i
		}
	}
	tokens := make([]SemanticToken, 0, len(data)/5)
	line, char := 0, 0
	scan := &utf16Scanner{line: -1}
	for i := 0; i+4 < len(data); i += 5 {
		deltaLine, deltaStart, length, typ, modifiers := data[i], data[i+1], data[i+2], data[i+3], data[i+4]
		if deltaLine < 0 || deltaStart < 0 || length <= 0 {
			return tokens
		}
		if deltaLine > 0 {
			line += deltaLine
			char = deltaStart
		} else {
			char += deltaStart
		}
		if line >= len(lines) || typ < 0 || typ >= len(legend.TokenTypes) {
			continue
		}
		start := scan.toRune(lines, line, char)
		end := scan.toRune(lines, line, char+length)
		if end <= start {
			continue
		}
		tokens = append(tokens, SemanticToken{
			Line: line, Start: start, Length: end - start, Type: legend.TokenTypes[typ],
			Readonly:       modifiers > 0 && modifiers&readonly != 0,
			DefaultLibrary: modifiers > 0 && modifiers&defaultLibrary != 0,
		})
	}
	return tokens
}
