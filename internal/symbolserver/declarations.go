package symbolserver

import (
	"context"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/search"
	"github.com/eugenioenko/ttt/v2/internal/symbolindex"
)

// ripgrepDeclarationSymbols uses ripgrep only as a candidate prefilter:
// every candidate file is then validated with the comment/string-aware
// C# extractor, which yields the real name span (handling escaped @names,
// names on the line after the keyword, and several declarations per line).
func ripgrepDeclarationSymbols(ctx context.Context, query string, limit int, roots []string, ignored map[string]bool) ([]symbol, error) {
	q := strings.TrimSpace(query)
	if q == "" || len(roots) == 0 {
		return nil, nil
	}
	pattern := `(?i)\b(class|interface|struct|record|enum)\s+@?\w*` + regexp.QuoteMeta(q)
	found, err := search.FindAllMatches(ctx, search.Options{
		CaseSensitive: false,
		UseRegex:      true,
		Multiline:     true,
		Include:       "*.cs",
		Exclude:       "**/bin/**,**/obj/**,**/node_modules/**,**/.pdca/**",
		Query:         pattern,
		MaxFileBytes:  symbolindex.MaxSourceBytes,
	}, roots)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	lowerQuery := strings.ToLower(q)
	results := make([]symbol, 0)
	seen := make(map[symbol]bool)
	for _, path := range candidateFiles(found, ignored) {
		if len(results) >= limit {
			break
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return results, ctxErr
		}
		for _, r := range extractCandidate(path) {
			if !isTypeRecordKind(r.Kind) || !strings.Contains(strings.ToLower(r.Name), lowerQuery) {
				continue
			}
			hit := symbol{
				Name: r.Name,
				Kind: r.Kind,
				Location: location{
					URI:   lsp.FileURI(path),
					Range: span{Start: position{Line: r.Line, Character: r.Col}, End: position{Line: r.EndLine, Character: r.EndCol}},
				},
			}
			if !seen[hit] {
				seen[hit] = true
				results = append(results, hit)
				if len(results) >= limit {
					break
				}
			}
		}
	}
	return results, nil
}

func isTypeRecordKind(kind int) bool {
	switch kind {
	case symbolindex.KindClass, symbolindex.KindInterface, symbolindex.KindStruct, symbolindex.KindEnum:
		return true
	}
	return false
}

func candidateFiles(found map[string][]search.Match, ignored map[string]bool) []string {
	var files []string
	seen := make(map[string]bool)
	for _, m := range sortedMatches(found, ignored) {
		if !seen[m.FilePath] {
			seen[m.FilePath] = true
			files = append(files, m.FilePath)
		}
	}
	return files
}

func (s *server) searchRoots() []string {
	roots := make([]string, 0, len(s.roots))
	for _, root := range s.roots {
		// Ripgrep's size filter doesn't apply to files passed as explicit paths.
		if info, err := os.Stat(root); err == nil && info.Mode().IsRegular() && info.Size() > symbolindex.MaxSourceBytes {
			continue
		}
		roots = append(roots, root)
	}
	return roots
}

func sortedMatches(found map[string][]search.Match, ignored map[string]bool) []search.Match {
	flat := make([]search.Match, 0, len(found))
	for path, ms := range found {
		if _, open := ignored[path]; !open && strings.HasSuffix(strings.ToLower(path), ".cs") {
			flat = append(flat, ms...)
		}
	}
	sort.Slice(flat, func(i, j int) bool {
		if flat[i].FilePath != flat[j].FilePath {
			return flat[i].FilePath < flat[j].FilePath
		}
		if flat[i].LineNum != flat[j].LineNum {
			return flat[i].LineNum < flat[j].LineNum
		}
		return flat[i].ColStart < flat[j].ColStart
	})
	return flat
}

func declarationNameAt(lineText, query string) (string, lsp.SymbolKind, int, bool) {
	runes := []rune(lineText)
	type tok struct {
		text string
		col  int
	}
	var toks []tok
	for i := 0; i < len(runes); {
		r := runes[i]
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127 {
			j := i
			for j < len(runes) {
				c := runes[j]
				if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c > 127 {
					j++
					continue
				}
				break
			}
			toks = append(toks, tok{text: string(runes[i:j]), col: i})
			i = j
			continue
		}
		i++
	}
	lowerQuery := strings.ToLower(query)
	for i, tk := range toks {
		var kind lsp.SymbolKind
		switch strings.ToLower(tk.text) {
		case "class":
			kind = lsp.SKClass
		case "interface":
			kind = lsp.SKInterface
		case "struct":
			kind = lsp.SKStruct
		case "enum":
			kind = lsp.SKEnum
		case "record":
			kind = lsp.SKClass
		default:
			continue
		}
		j := i + 1
		if strings.EqualFold(tk.text, "record") && j < len(toks) && (strings.EqualFold(toks[j].text, "struct") || strings.EqualFold(toks[j].text, "class")) {
			if strings.EqualFold(toks[j].text, "struct") {
				kind = lsp.SKStruct
			}
			j++
		}
		if j >= len(toks) {
			continue
		}
		nameTok := toks[j]
		if strings.Contains(strings.ToLower(nameTok.text), lowerQuery) {
			return nameTok.text, kind, nameTok.col, true
		}
	}
	return "", 0, 0, false
}
