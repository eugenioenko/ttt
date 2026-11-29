package ui

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/internal/core/diff"
)

type SearchOptions struct {
	CaseSensitive bool
	UseRegex      bool
}

const findPreviewLimit = 10000

type FindResults struct {
	Matches   []FindMatch
	Truncated bool
}

func FindPreview(lines []string, query string, opts SearchOptions) (FindResults, error) {
	matches, err := findInLines(lines, query, opts, findPreviewLimit+1)
	if len(matches) > findPreviewLimit {
		return FindResults{Matches: matches[:findPreviewLimit], Truncated: true}, nil
	}
	return FindResults{Matches: matches}, err
}

func FindInLines(lines []string, query string, opts SearchOptions) ([]FindMatch, error) {
	return findInLines(lines, query, opts, math.MaxInt)
}

func findInLines(lines []string, query string, opts SearchOptions, limit int) ([]FindMatch, error) {
	if query == "" {
		return nil, nil
	}

	if opts.UseRegex {
		return findRegex(lines, query, opts, limit)
	}
	return findPlain(lines, query, opts, limit), nil
}

func findPlain(lines []string, query string, opts SearchOptions, limit int) []FindMatch {
	searchQuery := query
	if !opts.CaseSensitive {
		searchQuery = strings.ToLower(query)
	}
	queryLen := utf8.RuneCountInString(searchQuery)
	var matches []FindMatch

	for lineIdx, line := range lines {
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
				return matches
			}
			offset = bytePos + len(searchQuery)
			col += queryLen
		}
	}
	return matches
}

func findRegex(lines []string, query string, opts SearchOptions, limit int) ([]FindMatch, error) {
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
