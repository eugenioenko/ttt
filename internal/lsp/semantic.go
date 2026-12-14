package lsp

// SemanticToken is one token of textDocument/semanticTokens/full, resolved to
// rune columns and a type name from the server's legend.
type SemanticToken struct {
	Line int
	// Start is the token's first rune on the line, Length its rune count.
	Start, Length int
	Type          string
}

// DecodeSemanticTokens expands the relative, delta-encoded data of a semantic
// tokens reply. Lines are needed to turn the UTF-16 character offsets on the
// wire into rune columns. A malformed list yields the tokens decoded before it.
func DecodeSemanticTokens(data []int, legend SemanticTokensLegend, lines []string) []SemanticToken {
	tokens := make([]SemanticToken, 0, len(data)/5)
	line, char := 0, 0
	for i := 0; i+4 < len(data); i += 5 {
		deltaLine, deltaStart, length, typ, _ := data[i], data[i+1], data[i+2], data[i+3], data[i+4]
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
		start := UTF16ToRune(lines[line], char)
		end := UTF16ToRune(lines[line], char+length)
		if end <= start {
			continue
		}
		tokens = append(tokens, SemanticToken{Line: line, Start: start, Length: end - start, Type: legend.TokenTypes[typ]})
	}
	return tokens
}
