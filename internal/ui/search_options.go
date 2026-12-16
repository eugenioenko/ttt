package ui

import (
	"context"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/v2/internal/core/diff"
)

type SearchOptions struct {
	CaseSensitive bool
	UseRegex      bool
}

const findPreviewLimit = 999_999

type FindResults struct {
	Truncated bool
	Matches   []FindMatch
}

func ScanFindBatch(ctx context.Context, lines []string, start, found int, query string, opts SearchOptions) (FindResults, error) {
	remaining := findPreviewLimit - found
	matches, err := scanLines(ctx, lines, query, opts, remaining+1)
	truncated := len(matches) > remaining
	if truncated {
		matches = matches[:remaining]
	}
	for i := range matches {
		matches[i].Line += start
	}
	return FindResults{Matches: matches, Truncated: truncated}, err
}

func FindInLines(lines []string, query string, opts SearchOptions) ([]FindMatch, error) {
	return scanLines(context.Background(), lines, query, opts, math.MaxInt)
}

func scanLines(ctx context.Context, lines []string, query string, opts SearchOptions, limit int) ([]FindMatch, error) {
	if query == "" {
		return nil, nil
	}

	if opts.UseRegex {
		return findRegex(ctx, lines, query, opts, limit)
	}
	return findPlain(ctx, lines, query, opts, limit)
}

func findPlain(ctx context.Context, lines []string, query string, opts SearchOptions, limit int) ([]FindMatch, error) {
	searchQuery := query
	if !opts.CaseSensitive {
		searchQuery = strings.ToLower(query)
	}
	queryLen := utf8.RuneCountInString(searchQuery)
	var matches []FindMatch

	for lineIdx, line := range lines {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		searchLine := line
		if !opts.CaseSensitive {
			searchLine = strings.ToLower(line)
		}
		offset, col := 0, 0
		for {
			idx := strings.Index(searchLine[offset:], searchQuery)
			if idx < 0 {
				break
			}
			bytePos := offset + idx
			col += utf8.RuneCountInString(searchLine[offset:bytePos])
			matches = append(matches, FindMatch{Line: lineIdx, Col: col, Len: queryLen})
			if len(matches) == limit {
				return matches, nil
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			offset = bytePos + len(searchQuery)
			col += queryLen
		}
	}
	return matches, nil
}

func findRegex(ctx context.Context, lines []string, query string, opts SearchOptions, limit int) ([]FindMatch, error) {
	pattern := query
	if !opts.CaseSensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}

	var matches []FindMatch
	for lineIdx, line := range lines {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		offset, col := 0, 0
		locs := re.FindAllStringIndex(line, limit-len(matches))
		for _, loc := range locs {
			col += utf8.RuneCountInString(line[offset:loc[0]])
			matchLen := utf8.RuneCountInString(line[loc[0]:loc[1]])
			matches = append(matches, FindMatch{Line: lineIdx, Col: col, Len: matchLen})
			offset = loc[1]
			col += matchLen
		}
		if len(matches) == limit {
			return matches, nil
		}
	}
	return matches, nil
}

type searchMatchByPos []SearchMatch

func (s searchMatchByPos) Len() int      { return len(s) }
func (s searchMatchByPos) Swap(i, j int) { s[i], s[j] = s[j], s[i] }
func (s searchMatchByPos) Less(i, j int) bool {
	if s[i].LineNum != s[j].LineNum {
		return s[i].LineNum < s[j].LineNum
	}
	return s[i].ColStart < s[j].ColStart
}

func ApplyReplacements(lines []string, matches []SearchMatch, replacement string, opts SearchOptions) []string {
	result := make([]string, len(lines))
	copy(result, lines)

	sorted := make([]SearchMatch, len(matches))
	copy(sorted, matches)
	sort.Sort(sort.Reverse(searchMatchByPos(sorted)))

	for _, m := range sorted {
		idx := m.LineNum - 1
		if idx < 0 || idx >= len(result) {
			continue
		}
		line := result[idx]
		start := m.ColStart
		end := m.ColEnd
		if start > len(line) {
			start = len(line)
		}
		if end > len(line) {
			end = len(line)
		}
		result[idx] = line[:start] + replacement + line[end:]
	}
	return result
}

func BuildReplaceDiff(filePath string, lines []string, matches []SearchMatch, replacement string, opts SearchOptions) diff.FileDiff {
	newLines := ApplyReplacements(lines, matches, replacement, opts)
	unified := diff.Generate(lines, newLines, filePath)
	return diff.Parse(unified)
}
