package symbolserver

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/search"
	"github.com/eugenioenko/ttt/v2/internal/symbolindex"
)

func (s *server) references(path string, pos lsp.Position, includeDeclaration bool) (any, *jsonrpc.Error) {
	locations := make([]lsp.Location, 0)
	name := identifierAt(strings.Split(s.open[path].text, "\n"), pos)
	if name == "" {
		return locations, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	found, err := search.FindAllMatches(ctx, search.Options{
		CaseSensitive: true,
		UseRegex:      true,
		Query:         `\b` + regexp.QuoteMeta(name) + `\b`,
		Include:       "*.cs",
		Exclude:       "**/bin/**,**/obj/**,**/node_modules/**,**/.pdca/**",
		MaxFileBytes:  symbolindex.MaxSourceBytes,
	}, s.searchRoots())
	if err != nil {
		return nil, &jsonrpc.Error{Code: -32803, Message: "workspace reference search did not complete"}
	}
	if found == nil {
		found = make(map[string][]search.Match)
	}
	for path, doc := range s.open {
		delete(found, path)
		for line, text := range strings.Split(doc.text, "\n") {
			for start := 0; start < len(text); {
				offset := strings.Index(text[start:], name)
				if offset < 0 {
					break
				}
				at := start + offset
				start = at + len(name)
				before, _ := utf8.DecodeLastRuneInString(text[:at])
				after, _ := utf8.DecodeRuneInString(text[start:])
				if !identifierRune(before) && !identifierRune(after) {
					found[path] = append(found[path], search.Match{
						FilePath: path, LineNum: line + 1, ColStart: at, ColEnd: start, LineText: text,
					})
				}
			}
		}
	}
	for _, m := range sortedMatches(found, nil) {
		const maxReferences = 10000
		if len(locations) == maxReferences {
			break
		}
		start := utf8.RuneCountInString(m.LineText[:min(m.ColStart, len(m.LineText))])
		end := utf8.RuneCountInString(m.LineText[:min(m.ColEnd, len(m.LineText))])
		if !includeDeclaration {
			if declared, _, col, ok := declarationNameAt(m.LineText, name); ok && declared == name && col == start {
				continue
			}
		}
		locations = append(locations, lsp.Location{
			URI: lsp.FileURI(m.FilePath),
			Range: lsp.Range{
				Start: lsp.Position{Line: m.LineNum - 1, Character: lsp.RuneToUTF16(m.LineText, start)},
				End:   lsp.Position{Line: m.LineNum - 1, Character: lsp.RuneToUTF16(m.LineText, end)},
			},
		})
	}
	return locations, nil
}

func identifierAt(lines []string, pos lsp.Position) string {
	if pos.Line < 0 || pos.Line >= len(lines) {
		return ""
	}
	line := lines[pos.Line]
	runes := []rune(line)
	if pos.Character < 0 || pos.Character > lsp.RuneToUTF16(line, len(runes)) {
		return ""
	}
	start := lsp.UTF16ToRune(line, pos.Character)
	end := start
	for start > 0 && identifierRune(runes[start-1]) {
		start--
	}
	for end < len(runes) && identifierRune(runes[end]) {
		end++
	}
	return string(runes[start:end])
}

func identifierRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
