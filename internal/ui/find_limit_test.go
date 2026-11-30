package ui

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestFindInLinesLimitStopsAtMaxFindMatches(t *testing.T) {
	dotLines := func(n int) []string {
		lines := make([]string, n)
		for i := range lines {
			lines[i] = "line " + strconv.Itoa(i) + "."
		}
		return lines
	}
	for _, tc := range []struct {
		name  string
		lines []string
		want  int
		label string
	}{
		{"below", dotLines(MaxFindMatches - 1), MaxFindMatches - 1, "9998"},
		{"exactly", dotLines(MaxFindMatches), MaxFindMatches, "9.999+"},
		{"above", dotLines(MaxFindMatches + 2), MaxFindMatches, "9.999+"},
		{"above on one line", []string{"a" + strings.Repeat(".", MaxFindMatches+2)}, MaxFindMatches, "9.999+"},
	} {
		for _, opts := range []SearchOptions{{}, {UseRegex: true}} {
			query := "."
			if opts.UseRegex {
				query = `\.`
			}
			all, err := FindInLines(tc.lines, query, opts)
			if err != nil {
				t.Fatal(err)
			}
			matches, err := FindInLinesLimit(tc.lines, query, opts, MaxFindMatches)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(matches, all[:tc.want]) {
				t.Fatalf("%s, regex=%v: got %d matches, want the first %d of %d in document order",
					tc.name, opts.UseRegex, len(matches), tc.want, len(all))
			}

			bar := NewFindBarWidget()
			seedInputText(bar.Input, query)
			bar.Matches = matches
			grid := makeGrid(80, 10)
			bar.SetRect(Rect{W: 80, H: 10})
			bar.Render(NewRenderSurface(grid, Rect{W: 80, H: 10}))
			if text := gridText(grid); !strings.Contains(text, " 1/"+tc.label+" ") {
				t.Fatalf("%s, regex=%v: find bar does not show 1/%s:\n%s", tc.name, opts.UseRegex, tc.label, text)
			}
		}
	}
}

func TestReplaceAllIgnoresMaxFindMatches(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	g.NewFile()
	t.Cleanup(g.CloseAllTabs)
	g.Editor.Buf.SetText(strings.Repeat(".", MaxFindMatches+2))
	g.ReplaceAll(".", "x", SearchOptions{})
	if got, want := g.Editor.Buf.Lines[0], strings.Repeat("x", MaxFindMatches+2); got != want {
		t.Fatalf("replace all left %d dots", strings.Count(got, "."))
	}
}
