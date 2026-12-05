package widgets

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/term"
)

func TestMarkdownSearchWrapping(t *testing.T) {
	m := NewMarkdownWidget()
	m.SetContent("> alpha **世界 bravo** charlie delta")
	sv := NewScrollViewWidget(m)
	m.SetScrollParent(sv)
	sv.SetRect(Rect{W: 12, H: 3})
	lines := m.SearchLines()
	line, col := -1, 0
	for i, text := range lines {
		if offset := strings.Index(text, "世界 bravo"); offset >= 0 {
			line, col = i, len([]rune(text[:offset]))
			break
		}
	}
	if line < 0 {
		t.Fatal("missing rendered text")
	}
	match := MarkdownSearchMatch{Line: line, Col: col, Len: len([]rune("世界 bravo"))}
	m.SetSearchMatches([]MarkdownSearchMatch{match})
	m.SetActiveSearchMatch(match)
	for _, width := range []int{12, 7, 30} {
		sv.SetRect(Rect{W: width, H: 3})
		m.ScrollSize()
		highlighted := ""
		for y, row := range m.wrapped {
			for x, ch := range []rune(row.Text()) {
				if m.searchStyle(y, x) == term.StyleSearchActive {
					highlighted += string(ch)
				}
			}
		}
		if highlighted != "世界 bravo" {
			t.Fatalf("width %d highlighted %q", width, highlighted)
		}
	}
	m.ClearSearch()
	for y, row := range m.wrapped {
		for x := range []rune(row.Text()) {
			if m.searchStyle(y, x) != 0 {
				t.Fatal("stale highlight")
			}
		}
	}
}

func TestMarkdownSearchDetailsVersion(t *testing.T) {
	m := NewMarkdownWidget()
	m.SetContent("<details>\n<summary>Summary</summary>\n\nhidden needle\n\n</details>")
	before := m.SearchVersion()
	if strings.Contains(strings.Join(m.SearchLines(), "\n"), "needle") {
		t.Fatal("collapsed details searched")
	}
	m.toggleDetail(m.doc.VisibleDetailIDs()[0])
	if m.SearchVersion() == before || !strings.Contains(strings.Join(m.SearchLines(), "\n"), "needle") {
		t.Fatal("expanded details did not update search target")
	}
}
