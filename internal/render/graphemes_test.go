package render

import (
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
)

func runeRow(s string) []term.Cell {
	var row []term.Cell
	for _, r := range s {
		row = append(row, term.Cell{Ch: r})
		if textwidth.Rune(r) == 2 {
			row = append(row, term.Cell{})
		}
	}
	return row
}

func TestJoinGraphemes(t *testing.T) {
	cases := []struct {
		name, in string
		want     map[textwidth.Mode][]string
	}{
		{"ascii untouched", "ab", map[textwidth.Mode][]string{
			textwidth.PerCharacter:             {"a", "b"},
			textwidth.Clusters:                 {"a", "b"},
			textwidth.ClustersWithoutConjuncts: {"a", "b"},
		}},
		{"conjunct", "ক্তX", map[textwidth.Mode][]string{
			textwidth.PerCharacter:             {"ক্", " ", "ত", "X"},
			textwidth.Clusters:                 {"ক্ত", " ", " ", "X"},
			textwidth.ClustersWithoutConjuncts: {"ক্", " ", "ত", "X"},
		}},
		{"spacing vowel signs", "কাংX", map[textwidth.Mode][]string{
			textwidth.PerCharacter:             {"ক", "া", "ং", "X"},
			textwidth.Clusters:                 {"কাং", " ", " ", "X"},
			textwidth.ClustersWithoutConjuncts: {"কাং", " ", " ", "X"},
		}},
		{"leading spacing mark", "িX", map[textwidth.Mode][]string{
			textwidth.PerCharacter:             {"ি", "X"},
			textwidth.Clusters:                 {" ি", "X"},
			textwidth.ClustersWithoutConjuncts: {" ি", "X"},
		}},
		{"emoji presentation keeps its column", "❤️", map[textwidth.Mode][]string{
			textwidth.PerCharacter:             {"❤", "️"},
			textwidth.Clusters:                 {"❤", "️"},
			textwidth.ClustersWithoutConjuncts: {"❤", "️"},
		}},
		{"mark after a wide rune", "中́", map[textwidth.Mode][]string{
			textwidth.PerCharacter:             {"中", "\x00", "́"},
			textwidth.Clusters:                 {"中", "\x00", "́"},
			textwidth.ClustersWithoutConjuncts: {"中", "\x00", "́"},
		}},
	}
	t.Cleanup(func() { textwidth.SetMode(textwidth.Off) })
	for mode := textwidth.PerCharacter; mode <= textwidth.ClustersWithoutConjuncts; mode++ {
		textwidth.SetMode(mode)
		for _, c := range cases {
			row := runeRow(c.in)
			joinGraphemes(row)
			got := make([]string, len(row))
			for i, cell := range row {
				got[i] = cellText(cell)
			}
			if want := c.want[mode]; !slices.Equal(got, want) {
				t.Errorf("%s (%s): %q, want %q", c.name, mode, got, want)
			}
		}
	}
}

func TestRenderLeavesCellsAloneWhenDetectionIsOff(t *testing.T) {
	textwidth.SetMode(textwidth.Off)
	r := &Renderer{}
	grid := r.NextFrame(3, 1)
	copy(grid[0], runeRow("ক্ত"))
	screen := term.NewMockScreen(3, 1)
	r.Render(screen)
	for x, want := range []rune("ক্ত") {
		if got := screen.Cells[[2]int{x, 0}]; got.Ch != want || got.Text != "" {
			t.Fatalf("column %d = %+v, want %q", x, got, want)
		}
	}
}
