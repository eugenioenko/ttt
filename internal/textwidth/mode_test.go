package textwidth

import (
	"slices"
	"testing"
)

func useMode(t *testing.T, m Mode) {
	t.Helper()
	SetMode(m)
	t.Cleanup(func() { SetMode(Off) })
}

func cellValues(s string) []string {
	var out []string
	cells := Graphemes(s)
	for cells.Next() {
		out = append(out, cells.Value())
	}
	return out
}

func TestGraphemesSplitWhereTheTerminalStartsACell(t *testing.T) {
	cases := []struct {
		name, in string
		want     map[Mode][]string
	}{
		{"spacing vowel sign", "কি", map[Mode][]string{
			Off: {"কি"}, PerCharacter: {"ক", "ি"}, Clusters: {"কি"}, ClustersWithoutConjuncts: {"কি"},
		}},
		{"conjunct and vowel sign", "ন্তু", map[Mode][]string{
			Off: {"ন্তু"}, PerCharacter: {"ন্", "তু"}, Clusters: {"ন্তু"}, ClustersWithoutConjuncts: {"ন্", "তু"},
		}},
		{"zwj sequence", "👨‍👩‍👧", map[Mode][]string{
			Off: {"👨‍👩‍👧"}, PerCharacter: {"👨‍", "👩‍", "👧"}, Clusters: {"👨‍👩‍👧"}, ClustersWithoutConjuncts: {"👨‍👩‍👧"},
		}},
		{"flag", "🇯🇵", map[Mode][]string{
			Off: {"🇯🇵"}, PerCharacter: {"🇯🇵"}, Clusters: {"🇯🇵"}, ClustersWithoutConjuncts: {"🇯🇵"},
		}},
		{"decomposed hangul", "가", map[Mode][]string{
			Off: {"가"}, PerCharacter: {"가"}, Clusters: {"가"}, ClustersWithoutConjuncts: {"가"},
		}},
	}
	for mode := Off; mode <= ClustersWithoutConjuncts; mode++ {
		useMode(t, mode)
		for _, c := range cases {
			if got := cellValues(c.in); !slices.Equal(got, c.want[mode]) {
				t.Errorf("%s (%s): %q, want %q", c.name, mode, got, c.want[mode])
			}
		}
	}
}

func TestJoinsCell(t *testing.T) {
	cases := []struct {
		name, prev, next string
		want             map[Mode]bool
	}{
		{"virama", "ন", "্", map[Mode]bool{PerCharacter: true, Clusters: true, ClustersWithoutConjuncts: true}},
		{"spacing vowel sign", "ক", "ি", map[Mode]bool{Clusters: true, ClustersWithoutConjuncts: true}},
		{"conjunct consonant", "ক্", "ত", map[Mode]bool{Clusters: true}},
		{"anusvara after a vowel sign", "কা", "ং", map[Mode]bool{Clusters: true, ClustersWithoutConjuncts: true}},
		{"combining accent", "e", "́", map[Mode]bool{PerCharacter: true, Clusters: true, ClustersWithoutConjuncts: true}},
		{"emoji presentation widens", "❤", "️", map[Mode]bool{}},
		{"unrelated letter", "ক", "খ", map[Mode]bool{}},
	}
	for mode := Off; mode <= ClustersWithoutConjuncts; mode++ {
		useMode(t, mode)
		for _, c := range cases {
			if got := JoinsCell(c.prev, c.next); got != c.want[mode] {
				t.Errorf("%s (%s) = %v, want %v", c.name, mode, got, c.want[mode])
			}
		}
	}
}
