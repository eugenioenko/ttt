package fold

import "sort"

type Range struct {
	StartLine int
	EndLine   int
}

type State struct {
	ranges    []Range
	collapsed map[int]bool
	pending   func() []Range
	stale     bool
	gen       int

	dirty            bool
	cachedTotalLines int
	cachedVisible    []int
	cachedBufToVis   map[int]int
}

func NewState() *State {
	return &State{
		collapsed: make(map[int]bool),
		dirty:     true,
	}
}

func (s *State) SetRanges(ranges []Range) {
	sort.Slice(ranges, func(i, j int) bool {
		return ranges[i].StartLine < ranges[j].StartLine
	})
	keep := make(map[int]bool)
	for _, r := range ranges {
		if s.collapsed[r.StartLine] {
			keep[r.StartLine] = true
		}
	}
	s.ranges = ranges
	s.collapsed = keep
	s.pending = nil
	s.stale = false
	s.dirty = true
}

// SetPending defers computing the ranges until Resolve, unless SetRanges
// supplies them first. Until then the state has no ranges.
func (s *State) SetPending(compute func() []Range) {
	s.ranges = nil
	s.pending = compute
	s.stale = false
	s.gen++
	s.dirty = true
}

// MarkStale is SetPending that keeps the current ranges until Resolve or
// SetRanges replaces them, so fold markers stay put while a recompute is
// pending after an edit.
func (s *State) MarkStale(compute func() []Range) {
	s.pending = compute
	s.stale = true
	s.gen++
}

func (s *State) Pending() bool {
	return s.pending != nil
}

func (s *State) Stale() bool {
	return s.pending != nil && s.stale
}

// Generation changes with every SetPending and MarkStale, so a result
// computed for one can be told apart from a later one.
func (s *State) Generation() int {
	return s.gen
}

func (s *State) Resolve() {
	if s.pending != nil {
		s.SetRanges(s.pending())
	}
}

func (s *State) Toggle(line int) {
	for _, r := range s.ranges {
		if r.StartLine == line {
			if s.collapsed[line] {
				delete(s.collapsed, line)
			} else {
				s.collapsed[line] = true
			}
			s.dirty = true
			return
		}
	}
	for _, r := range s.ranges {
		if line > r.StartLine && line <= r.EndLine && s.collapsed[r.StartLine] {
			delete(s.collapsed, r.StartLine)
			s.dirty = true
			return
		}
	}
}

func (s *State) Expand(line int) {
	for i := len(s.ranges) - 1; i >= 0; i-- {
		r := s.ranges[i]
		if r.StartLine <= line && line <= r.EndLine && s.collapsed[r.StartLine] {
			delete(s.collapsed, r.StartLine)
			s.dirty = true
			return
		}
	}
}

func (s *State) Collapse(line int) {
	for i := len(s.ranges) - 1; i >= 0; i-- {
		r := s.ranges[i]
		if r.StartLine <= line && line <= r.EndLine {
			if !s.collapsed[r.StartLine] {
				s.collapsed[r.StartLine] = true
				s.dirty = true
			}
			return
		}
	}
}

func (s *State) CollapseAll() {
	for _, r := range s.ranges {
		s.collapsed[r.StartLine] = true
	}
	s.dirty = true
}

func (s *State) ExpandAll() {
	s.collapsed = make(map[int]bool)
	s.dirty = true
}

func (s *State) RemapCollapsed(fn func(line int) int) {
	remapped := make(map[int]bool, len(s.collapsed))
	for line := range s.collapsed {
		if moved := fn(line); moved >= 0 {
			remapped[moved] = true
		}
	}
	s.collapsed = remapped
	s.dirty = true
}

// ShiftCollapsed maps headers through a line-count change before SetRanges.
// A splice cannot identify which replacement line came from a removed header.
func (s *State) ShiftCollapsed(start, removed, added int) {
	if removed == added || !s.HasCollapsedFolds() {
		return
	}
	s.RemapCollapsed(func(line int) int {
		switch {
		case line < start:
			return line
		case line < start+removed:
			return -1
		default:
			return line + added - removed
		}
	})
}

func (s *State) IsCollapsed(startLine int) bool {
	return s.collapsed[startLine]
}

func (s *State) HasCollapsedFolds() bool {
	return len(s.collapsed) > 0
}

func (s *State) FoldAt(line int) *Range {
	i := sort.Search(len(s.ranges), func(i int) bool { return s.ranges[i].StartLine >= line })
	if i < len(s.ranges) && s.ranges[i].StartLine == line {
		return &s.ranges[i]
	}
	return nil
}

func (s *State) ContainingFold(line int) *Range {
	for i := len(s.ranges) - 1; i >= 0; i-- {
		r := &s.ranges[i]
		if line > r.StartLine && line <= r.EndLine && s.collapsed[r.StartLine] {
			return r
		}
	}
	return nil
}

func (s *State) rebuild(totalLines int) {
	if !s.dirty && s.cachedVisible != nil && s.cachedTotalLines == totalLines {
		return
	}
	visible := make([]int, 0, totalLines)
	bufToVis := make(map[int]int, totalLines)

	i := 0
	for i < totalLines {
		bufToVis[i] = len(visible)
		visible = append(visible, i)
		if s.collapsed[i] {
			if r := s.FoldAt(i); r != nil {
				for skip := i + 1; skip <= r.EndLine && skip < totalLines; skip++ {
					bufToVis[skip] = -1
				}
				i = r.EndLine + 1
				continue
			}
		}
		i++
	}

	s.cachedTotalLines = totalLines
	s.cachedVisible = visible
	s.cachedBufToVis = bufToVis
	s.dirty = false
}

func (s *State) VisibleLines(totalLines int) []int {
	s.rebuild(totalLines)
	return s.cachedVisible
}

func (s *State) BufferToVisible(bufLine int) int {
	if s.cachedBufToVis == nil {
		return bufLine
	}
	if v, ok := s.cachedBufToVis[bufLine]; ok {
		return v
	}
	return -1
}

func (s *State) VisibleToBuffer(visIdx int) int {
	if s.cachedVisible == nil || visIdx < 0 || visIdx >= len(s.cachedVisible) {
		return visIdx
	}
	return s.cachedVisible[visIdx]
}

func (s *State) VisibleLineCount(totalLines int) int {
	s.rebuild(totalLines)
	return len(s.cachedVisible)
}

func (s *State) IsLineHidden(line int) bool {
	return s.ContainingFold(line) != nil
}
