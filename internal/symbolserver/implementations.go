package symbolserver

import (
	"context"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/search"
	"github.com/eugenioenko/ttt/v2/internal/symbolindex"
)

func (s *server) implementations(path string, pos lsp.Position) (any, *jsonrpc.Error) {
	name := identifierAt(strings.Split(s.open[path].text, "\n"), pos)
	locations := make([]lsp.Location, 0)
	if name == "" {
		return locations, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	s.implementationIndex.applyUpdates()
	var records []symbolindex.Record
	parsed := make(map[string]bool)
	for file, doc := range s.open {
		records = append(records, doc.records...)
		parsed[file] = true
	}
	for _, record := range s.implementationIndex.records {
		if !parsed[record.Path] {
			records = append(records, record)
		}
	}
	implementations, _ := symbolindex.Implementations(records, name)
	if len(implementations) == 0 {
		implementations = s.grepImplementations(ctx, name, records, parsed)
	}
	sort.SliceStable(implementations, func(i, j int) bool {
		a, b := implementations[i], implementations[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	for _, rec := range implementations[:min(len(implementations), 1000)] {
		locations = append(locations, lsp.Location{
			URI: lsp.FileURI(rec.Path),
			Range: lsp.Range{
				Start: lsp.Position{Line: rec.Line, Character: rec.Col},
				End:   lsp.Position{Line: rec.EndLine, Character: rec.EndCol},
			},
		})
	}
	return locations, nil
}

func (s *server) grepImplementations(ctx context.Context, name string, records []symbolindex.Record, parsed map[string]bool) []symbolindex.Record {
	roots := s.searchRoots()
	searched := make(map[string]bool)
	for ctx.Err() == nil {
		matches, types := symbolindex.Implementations(records, name)
		if len(matches) > 0 {
			return matches
		}
		var patterns []string
		for _, candidate := range types {
			if !searched[candidate] {
				searched[candidate] = true
				patterns = append(patterns, regexp.QuoteMeta(candidate))
			}
		}
		if len(patterns) == 0 {
			break
		}
		found, err := search.FindAllMatches(ctx, search.Options{
			CaseSensitive: true,
			UseRegex:      true,
			Multiline:     true,
			Query:         `\b(?:class|interface|struct|record)\s+[\w@]+[^;{}:]*:[^;{}]*\b(?:` + strings.Join(patterns, "|") + `)\b`,
			Include:       "*.cs",
			Exclude:       "**/bin/**,**/obj/**,**/node_modules/**,**/.pdca/**",
			MaxFileBytes:  symbolindex.MaxSourceBytes,
		}, roots)
		if err != nil {
			break
		}
		paths := make([]string, 0, len(found))
		for file := range found {
			if !parsed[file] {
				paths = append(paths, file)
			}
		}
		sort.Strings(paths)
		for _, file := range paths {
			if ctx.Err() != nil {
				break
			}
			parsed[file] = true
			records = append(records, extractCandidate(file)...)
		}
	}

	implementations, _ := symbolindex.Implementations(records, name)
	return implementations
}

func extractCandidate(path string) []symbolindex.Record {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > symbolindex.MaxSourceBytes {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	content, err := io.ReadAll(io.LimitReader(file, symbolindex.MaxSourceBytes+1))
	closeErr := file.Close()
	if err != nil || closeErr != nil || len(content) > symbolindex.MaxSourceBytes {
		return nil
	}
	text := strings.ReplaceAll(strings.ReplaceAll(string(content), "\r\n", "\n"), "\r", "\n")
	return symbolindex.ExtractCSharp(path, []byte(text))
}
