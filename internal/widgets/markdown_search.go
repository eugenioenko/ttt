package widgets

import (
	"cmp"
	"slices"
	"sort"

	"github.com/eugenioenko/ttt/v2/internal/markdown"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
)

type MarkdownSearchMatch struct {
	Line, Col, Len int
}

func (m *MarkdownWidget) SearchLines() []string {
	lines := make([]string, len(m.lines))
	for i, line := range m.lines {
		if line.Kind != markdown.KindDivider {
			lines[i] = line.Text()
		}
	}
	return lines
}

func (m *MarkdownWidget) SearchVersion() uint64 { return m.searchVersion }

func (m *MarkdownWidget) SetSearchMatches(matches []MarkdownSearchMatch) {
	m.ClearSearch()
	m.searchMatches = make(map[int][]MarkdownSearchMatch)
	for _, match := range matches {
		m.searchMatches[match.Line] = append(m.searchMatches[match.Line], match)
	}
	for _, line := range m.searchMatches {
		slices.SortFunc(line, func(a, b MarkdownSearchMatch) int { return cmp.Compare(a.Col, b.Col) })
	}
}

func (m *MarkdownWidget) ClearSearch() {
	m.searchMatches = nil
	m.searchActive = MarkdownSearchMatch{Line: -1}
}

func (m *MarkdownWidget) SetActiveSearchMatch(match MarkdownSearchMatch) {
	m.searchActive = match
}

func (m *MarkdownWidget) ScrollToSearchMatch(match MarkdownSearchMatch) {
	if m.scrollParent == nil {
		return
	}
	m.sel.Clear()
	m.ScrollSize()
	for y, origin := range m.wrappedOrigins {
		row := m.wrapped[y]
		runes := []rune(row.Text())
		col := match.Col - origin.Col + row.PrefixRunes
		if origin.Line != match.Line || col < row.PrefixRunes || col > len(runes) || (col == len(runes) && y+1 < len(m.wrappedOrigins) && m.wrappedOrigins[y+1].Line == match.Line) {
			continue
		}
		x := textwidth.String(string(runes[:col])) + m.Box.MarginLeft + m.Box.PaddingLeft
		m.scrollParent.EnsureVisible(x, y+m.Box.MarginTop+m.Box.PaddingTop)
		return
	}
}

func (m *MarkdownWidget) searchStyle(row, col int) term.Style {
	if len(m.searchMatches) == 0 {
		return 0
	}
	origin := m.wrappedOrigins[row]
	prefix := m.wrapped[row].PrefixRunes
	if col < prefix {
		return 0
	}
	col += origin.Col - prefix
	matches := m.searchMatches[origin.Line]
	i := sort.Search(len(matches), func(i int) bool { return matches[i].Col > col }) - 1
	if i >= 0 {
		match := matches[i]
		if col < match.Col+match.Len {
			if match == m.searchActive {
				return term.StyleSearchActive
			}
			return term.StyleSearchMatch
		}
	}
	return 0
}
