package ui

import (
	"slices"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/core/diff"
)

// Match materialized ranges against each immutable index input. This keeps
// unrelated clean merges and previous resolutions out of the source panes.
func (s *mergeSession) sourceLines(side int, projection []string, content string) []string {
	src := strings.Split(strings.TrimPrefix(strings.ReplaceAll(content, "\r\n", "\n"), "\ufeff"), "\n")
	// The synthetic gutter row must not match an actual empty source line.
	for i := range s.blocks {
		b := &s.blocks[i]
		if len(b.sides[side]) == 0 {
			projection[b.anchors[side]] = "\x00"
		}
	}
	if content == "" {
		src = nil
	}
	bounds := make([]int, len(projection)+1)
	old, newPos := 0, 0
	for _, row := range diff.FullDiffLines(projection, src) {
		if row.Left.Num != 0 {
			old++
		}
		if row.Right.Num != 0 {
			newPos++
		}
		bounds[old] = newPos
	}
	var out []string
	at := 0
	for i := range s.blocks {
		b := &s.blocks[i]
		lo := bounds[b.anchors[side]]
		hi := bounds[b.anchors[side]+max(1, len(b.sides[side]))]
		// Equal excerpts are the exact conflict range. Diff alignment can
		// include a neighboring, one-sided edit on the trailing boundary.
		if n := len(b.sides[side]); n > 0 && lo+n <= len(src) && slices.Equal(src[lo:lo+n], b.sides[side]) {
			hi = lo + n
		}
		lo = max(at, lo)
		hi = max(lo, hi)
		out = append(out, src[at:lo]...)
		b.anchors[side] = len(out)
		if !slices.Equal(b.sides[side], src[lo:hi]) {
			b.custom = true
		}
		b.sides[side] = slices.Clone(src[lo:hi])
		out = append(out, b.sides[side]...)
		if lo == hi {
			out = append(out, "")
		}
		at = hi
	}
	out = append(out, src[at:]...)
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// Align context independently between conflict anchors so a repeated line in a
// different conflict cannot pull the checkbox rows apart.
func (s *mergeSession) sourceFillers(lines [2][]string) [2]map[int]int {
	fillers := [2]map[int]int{{}, {}}
	var at [2]int
	context := func(end [2]int) {
		for _, row := range diff.FullDiffLines(lines[0][at[0]:end[0]], lines[1][at[1]:end[1]]) {
			for side, n := range [2]int{row.Left.Num, row.Right.Num} {
				if n == 0 {
					fillers[side][at[side]]++
				} else {
					at[side]++
				}
			}
		}
	}
	for _, b := range s.blocks {
		context(b.anchors)
		height := max(1, len(b.sides[0]), len(b.sides[1]))
		for side := range at {
			n := max(1, len(b.sides[side]))
			at[side] += n
			if n < height {
				fillers[side][at[side]] += height - n
			}
		}
	}
	context([2]int{len(lines[0]), len(lines[1])})
	return fillers
}
