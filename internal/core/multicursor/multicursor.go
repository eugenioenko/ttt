package multicursor

import (
	"cmp"
	"sort"

	"github.com/eugenioenko/ttt/v2/internal/core/cursor"
	"github.com/eugenioenko/ttt/v2/internal/core/selection"
)

type CursorState struct {
	Line, Col int
	Sel       selection.Selection
	Goal      cursor.Goal
	id        uint64
}

type MultiCursor struct {
	Cursors []CursorState
	Primary int
	history []uint64
	nextID  uint64
}

func New(line, col int) *MultiCursor {
	return &MultiCursor{
		Cursors: []CursorState{{Line: line, Col: col}},
		Primary: 0,
	}
}

func (mc *MultiCursor) IsMulti() bool {
	return len(mc.Cursors) > 1
}

func (mc *MultiCursor) PrimaryCursor() CursorState {
	if mc.Primary >= 0 && mc.Primary < len(mc.Cursors) {
		return mc.Cursors[mc.Primary]
	}
	return CursorState{}
}

func (mc *MultiCursor) Add(line, col int) {
	for _, c := range mc.Cursors {
		if c.Line == line && c.Col == col {
			return
		}
	}
	mc.nextID++
	cs := CursorState{Line: line, Col: col, id: mc.nextID}
	mc.history = append(mc.history, cs.id)
	mc.Cursors = append(mc.Cursors, cs)
	mc.Sort()
}

func (mc *MultiCursor) AddWithSelection(line, col int, sel selection.Selection) {
	if !sel.Active {
		mc.Add(line, col)
		return
	}
	start, end := sel.Range(line, col)
	for _, c := range mc.Cursors {
		from, to := c.Sel.Range(c.Line, c.Col)
		if c.Sel.Active && from == start && to == end {
			return
		}
	}
	mc.nextID++
	cs := CursorState{Line: line, Col: col, Sel: sel, id: mc.nextID}
	mc.history = append(mc.history, cs.id)
	mc.Cursors = append(mc.Cursors, cs)
	mc.Sort()
}

func (mc *MultiCursor) RemoveLast() (CursorState, bool) {
	for len(mc.history) > 0 && len(mc.Cursors) > 1 {
		last := mc.history[len(mc.history)-1]
		mc.history = mc.history[:len(mc.history)-1]
		for i, c := range mc.Cursors {
			if c.id == last {
				mc.Cursors = append(mc.Cursors[:i], mc.Cursors[i+1:]...)
				if i < mc.Primary {
					mc.Primary--
				} else if mc.Primary >= len(mc.Cursors) {
					mc.Primary = len(mc.Cursors) - 1
				}
				return c, true
			}
		}
	}
	return CursorState{}, false
}

func (mc *MultiCursor) Remove(line, col int) bool {
	if len(mc.Cursors) <= 1 {
		return false
	}
	for i, c := range mc.Cursors {
		if c.Line == line && c.Col == col {
			for h := len(mc.history) - 1; h >= 0; h-- {
				if mc.history[h] == c.id {
					mc.history = append(mc.history[:h], mc.history[h+1:]...)
					break
				}
			}
			mc.Cursors = append(mc.Cursors[:i], mc.Cursors[i+1:]...)
			if i < mc.Primary {
				mc.Primary--
			} else if mc.Primary >= len(mc.Cursors) {
				mc.Primary = len(mc.Cursors) - 1
			}
			return true
		}
	}
	return false
}

func (mc *MultiCursor) Toggle(line, col int) bool {
	if len(mc.Cursors) > 1 {
		for _, c := range mc.Cursors {
			if c.Line == line && c.Col == col {
				return mc.Remove(line, col)
			}
		}
	} else if len(mc.Cursors) == 1 && mc.Cursors[0].Line == line && mc.Cursors[0].Col == col {
		return false
	}
	mc.Add(line, col)
	return true
}

func (mc *MultiCursor) CollapseToSingle() {
	if len(mc.Cursors) == 0 {
		return
	}
	primary := mc.PrimaryCursor()
	primary.Sel.Clear()
	mc.Cursors = []CursorState{primary}
	mc.Primary = 0
	mc.history = nil
}

func (mc *MultiCursor) Sort() {
	if mc.Primary < 0 || mc.Primary >= len(mc.Cursors) {
		mc.Primary = 0
		return
	}
	p := mc.Cursors[mc.Primary]
	sort.SliceStable(mc.Cursors, func(i, j int) bool {
		a, b := mc.Cursors[i], mc.Cursors[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	for i, c := range mc.Cursors {
		if c == p {
			mc.Primary = i
			break
		}
	}
}

func (mc *MultiCursor) NormalizePrimary() {
	c := &mc.Cursors[mc.Primary]
	if !c.Sel.Active {
		return
	}
	start, end := c.Sel.Range(c.Line, c.Col)
	c.Sel.Anchor = start
	c.Line = end.Line
	c.Col = end.Col
}

func (mc *MultiCursor) MergeSelections() {
	type cursorRange struct {
		start, end        selection.Position
		primary, reversed bool
		source            CursorState
	}
	ranges := make([]cursorRange, 0, len(mc.Cursors))
	for i, c := range mc.Cursors {
		start, end := selection.Position{Line: c.Line, Col: c.Col}, selection.Position{Line: c.Line, Col: c.Col}
		if c.Sel.Active {
			start, end = c.Sel.Range(c.Line, c.Col)
		}
		ranges = append(ranges, cursorRange{
			start: start, end: end, primary: i == mc.Primary,
			reversed: start != end && c.Line == start.Line && c.Col == start.Col,
			source:   c,
		})
	}
	sort.SliceStable(ranges, func(i, j int) bool {
		if order := comparePosition(ranges[i].start, ranges[j].start); order != 0 {
			return order < 0
		}
		return comparePosition(ranges[i].end, ranges[j].end) > 0
	})
	merged := ranges[:0]
	for _, current := range ranges {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			overlaps := comparePosition(current.start, last.end) < 0 ||
				(current.start == last.end && (current.start == current.end || last.start == last.end))
			if overlaps {
				if comparePosition(current.end, last.end) > 0 {
					last.end = current.end
				}
				if current.primary {
					last.primary, last.reversed = true, current.reversed
					last.source = current.source
				}
				continue
			}
		}
		merged = append(merged, current)
	}
	if len(merged) < len(mc.Cursors) {
		mc.history = nil
	}
	mc.Cursors = mc.Cursors[:0]
	for i, r := range merged {
		c := CursorState{Line: r.end.Line, Col: r.end.Col, id: r.source.id}
		if r.start != r.end {
			c.Sel = selection.Selection{Active: true, Anchor: r.start}
			if r.reversed {
				c.Line, c.Col, c.Sel.Anchor = r.start.Line, r.start.Col, r.end
			}
		}
		sameSelection := c.Sel.Active == r.source.Sel.Active &&
			(!c.Sel.Active || c.Sel.Anchor == r.source.Sel.Anchor)
		if c.Line == r.source.Line && c.Col == r.source.Col && sameSelection {
			c.Goal = r.source.Goal
		}
		if r.primary {
			mc.Primary = i
		}
		mc.Cursors = append(mc.Cursors, c)
	}
}

func comparePosition(a, b selection.Position) int {
	if order := cmp.Compare(a.Line, b.Line); order != 0 {
		return order
	}
	return cmp.Compare(a.Col, b.Col)
}

func (mc *MultiCursor) Deduplicate() {
	if len(mc.Cursors) <= 1 {
		return
	}
	mc.Sort()
	p := mc.Cursors[mc.Primary]
	unique := mc.Cursors[:1]
	for i := 1; i < len(mc.Cursors); i++ {
		prev := unique[len(unique)-1]
		if mc.Cursors[i].Line != prev.Line || mc.Cursors[i].Col != prev.Col {
			unique = append(unique, mc.Cursors[i])
		}
	}
	mc.Cursors = unique
	mc.Primary = 0
	for i, c := range mc.Cursors {
		if c.Line == p.Line && c.Col == p.Col {
			mc.Cursors[i] = p
			mc.Primary = i
			break
		}
	}
}
