package ui

import (
	"slices"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
)

// SnippetStop is one placeholder occurrence in an accepted snippet. Positions
// are buffer positions; End is exclusive.
type SnippetStop struct {
	Index               int
	StartLine, StartCol int
	EndLine, EndCol     int
}

type snippetSession struct {
	buf     *buffer.Buffer
	stops   []snippetStop
	texts   []string
	current int
	parent  *snippetSession
}

type snippetStop struct {
	index         int
	start, end    selection.Position
	preserveRange bool
}

type snippetStack struct {
	top     *snippetSession
	version uint64
}

func snippetPosLess(a, b selection.Position) bool {
	return a.Line < b.Line || (a.Line == b.Line && a.Col < b.Col)
}

func snippetRangeText(lines []string, start, end selection.Position) string {
	if start.Line < 0 || end.Line < 0 || start.Line >= len(lines) || end.Line >= len(lines) || snippetPosLess(end, start) {
		return ""
	}
	if start.Line == end.Line {
		runes := []rune(lines[start.Line])
		sc, ec := min(max(start.Col, 0), len(runes)), min(max(end.Col, 0), len(runes))
		if ec < sc {
			ec = sc
		}
		return string(runes[sc:ec])
	}
	var b strings.Builder
	startRunes := []rune(lines[start.Line])
	sc := min(max(start.Col, 0), len(startRunes))
	b.WriteString(string(startRunes[sc:]))
	for line := start.Line + 1; line < end.Line; line++ {
		b.WriteByte('\n')
		b.WriteString(lines[line])
	}
	b.WriteByte('\n')
	endRunes := []rune(lines[end.Line])
	ec := min(max(end.Col, 0), len(endRunes))
	b.WriteString(string(endRunes[:ec]))
	return b.String()
}

// snippetMove maps one endpoint across an edit that replaced [start, end) with
// inserted. A start endpoint moves past an insertion at the same position; an
// end endpoint grows over it.
func snippetMove(p, start, end, inserted selection.Position, isEnd bool) selection.Position {
	if isEnd {
		if snippetPosLess(p, start) {
			return p
		}
	} else if snippetPosLess(p, start) {
		return p
	}
	if !snippetPosLess(p, end) {
		if p.Line == end.Line {
			p.Col -= end.Col
			p.Col += inserted.Col
			if inserted.Line == 0 {
				p.Col += start.Col
			}
		}
		p.Line += start.Line + inserted.Line - end.Line
		return p
	}
	if isEnd {
		if inserted.Line == 0 {
			return selection.Position{Line: start.Line, Col: start.Col + inserted.Col}
		}
		return selection.Position{Line: start.Line + inserted.Line, Col: inserted.Col}
	}
	return start
}

func (s *snippetSession) transform(start, end, inserted selection.Position, growActive bool) {
	if snippetPosLess(start, end) {
		keepStops := make([]snippetStop, 0, len(s.stops))
		keepTexts := make([]string, 0, len(s.texts))
		for i, st := range s.stops {
			remove := st.index != s.current && !st.preserveRange && i < len(s.texts) && s.texts[i] != "" &&
				!snippetPosLess(st.start, start) && !snippetPosLess(end, st.end)
			if remove {
				remove = false
				for j, enclosing := range s.stops {
					if i == j {
						continue
					}
					strictlyEnclosed := !snippetPosLess(st.start, enclosing.start) &&
						!snippetPosLess(enclosing.end, st.end) &&
						(enclosing.start != st.start || enclosing.end != st.end)
					equalNested := snippetSameRange(st, enclosing) && enclosing.index < st.index
					if !strictlyEnclosed && !equalNested {
						continue
					}
					remove = j < len(s.texts) && s.texts[j] != "" &&
						!snippetPosLess(enclosing.start, start) &&
						!snippetPosLess(end, enclosing.end)
					if remove {
						break
					}
				}
			}
			if remove {
				continue
			}
			keepStops = append(keepStops, st)
			if i < len(s.texts) {
				keepTexts = append(keepTexts, s.texts[i])
			}
		}
		s.stops = keepStops
		s.texts = keepTexts
	}
	original := append([]snippetStop(nil), s.stops...)
	for i := range s.stops {
		st := &s.stops[i]
		prevStart := st.start
		wasDeletedPeerRange := !growActive && i < len(s.texts) && s.texts[i] != "" &&
			st.start == st.end
		retainStart := st.preserveRange || wasDeletedPeerRange || (growActive && st.index == s.current)
		if !retainStart && growActive && prevStart == start {
			for j, other := range original {
				if j > i && other.start == prevStart && other.index == s.current && snippetStopContains(*st, other) {
					retainStart = true
					break
				}
			}
		}
		st.start = snippetMove(st.start, start, end, inserted, false)
		if prevStart == start && retainStart {
			st.start = prevStart
		}
		st.end = snippetMove(st.end, start, end, inserted, true)
		if snippetPosLess(st.end, st.start) {
			st.end = st.start
		}
	}
}

func (s *snippetSession) refreshTexts(lines []string) {
	s.texts = make([]string, len(s.stops))
	for i, st := range s.stops {
		s.texts[i] = snippetRangeText(lines, st.start, st.end)
	}
}

func (s *snippetSession) rangesValid(lines []string) bool {
	if len(s.stops) != len(s.texts) {
		return false
	}
	for _, st := range s.stops {
		if st.start.Line < 0 || st.end.Line < 0 || st.start.Line >= len(lines) || st.end.Line >= len(lines) ||
			snippetPosLess(st.end, st.start) {
			return false
		}
		if st.start.Col < 0 || st.start.Col > len([]rune(lines[st.start.Line])) ||
			st.end.Col < 0 || st.end.Col > len([]rune(lines[st.end.Line])) {
			return false
		}
	}
	return true
}

func (s *snippetSession) positiveIndexes() []int {
	var out []int
	for _, st := range s.stops {
		if st.index > 0 && !slices.Contains(out, st.index) {
			out = append(out, st.index)
		}
	}
	slices.Sort(out)
	return out
}

func (s *snippetSession) primaryStop(index int) (snippetStop, bool) {
	var best snippetStop
	found := false
	for _, st := range s.stops {
		if st.index != index {
			continue
		}
		if !found || snippetPosLess(st.start, best.start) {
			best, found = st, true
		}
	}
	return best, found
}

func (s *snippetSession) zeroStop() (snippetStop, bool) {
	for _, st := range s.stops {
		if st.index == 0 {
			return st, true
		}
	}
	return snippetStop{}, false
}

func (s *snippetSession) snippetEnd() selection.Position {
	var end selection.Position
	set := false
	for _, st := range s.stops {
		if !set || snippetPosLess(end, st.end) {
			end, set = st.end, true
		}
	}
	return end
}

func (s *snippetSession) bounds() (selection.Position, selection.Position) {
	var start, end selection.Position
	set := false
	for _, st := range s.stops {
		if !set || snippetPosLess(st.start, start) {
			start = st.start
		}
		if !set || snippetPosLess(end, st.end) {
			end = st.end
		}
		set = true
	}
	if !set {
		start, end = selection.Position{}, selection.Position{}
	}
	return start, end
}

func (e *EditorPaneWidget) snippetTop() *snippetSession {
	if e.snippets == nil {
		return nil
	}
	s := e.snippets.top
	if s != nil && s.buf != e.Buf {
		e.snippets.top = nil
		return nil
	}
	return s
}

func (e *EditorPaneWidget) SnippetActive() bool {
	return e.snippetTop() != nil
}

// StartSnippet makes stops active after a snippet completion. An existing
// session becomes the parent of the new one, so accepting a completion inside
// a placeholder nests.
func (e *EditorPaneWidget) StartSnippet(stops []SnippetStop) {
	if e.Buf == nil {
		return
	}
	hasPositive := false
	for _, st := range stops {
		if st.Index > 0 {
			hasPositive = true
			break
		}
	}
	if !hasPositive {
		return
	}
	if e.snippets == nil {
		e.snippets = &snippetStack{}
	}
	parent := e.snippets.top
	if parent != nil && parent.buf != e.Buf {
		parent = nil
	}
	s := &snippetSession{buf: e.Buf, parent: parent}
	for _, st := range stops {
		s.stops = append(s.stops, snippetStop{
			index: st.Index,
			start: selection.Position{Line: st.StartLine, Col: st.StartCol},
			end:   selection.Position{Line: st.EndLine, Col: st.EndCol},
		})
		if st.Index > 0 && (s.current == 0 || st.Index < s.current) {
			s.current = st.Index
		}
	}
	s.refreshTexts(e.Buf.Lines)
	e.snippets.top = s
	e.snippets.version = e.Buf.Version()
}

// SetPendingSnippetStops records stops for a snippet that will start after
// edits that may mirror parent placeholders.
func (e *EditorPaneWidget) SetPendingSnippetStops(stops []SnippetStop) {
	if len(stops) == 0 {
		e.pendingSnippetStops = nil
		e.pendingSnippetBuf = nil
		return
	}
	e.pendingSnippetStops = slices.Clone(stops)
	e.pendingSnippetBuf = e.Buf
}

// StartPendingSnippet registers the pending stops after mirror edits moved them.
func (e *EditorPaneWidget) StartPendingSnippet() {
	stops := e.pendingSnippetStops
	e.pendingSnippetStops = nil
	e.pendingSnippetBuf = nil
	e.pendingSnippetRemap = false
	if len(stops) > 0 {
		e.StartSnippet(stops)
	}
}

// EndSnippet ends every active snippet. It returns true when a snippet was
// active.
func (e *EditorPaneWidget) EndSnippet() bool {
	if e.snippetTop() == nil {
		return false
	}
	e.snippets.top = nil
	return true
}

func (e *EditorPaneWidget) focusSnippetStop(s *snippetSession, index int) {
	st, ok := s.primaryStop(index)
	if !ok {
		return
	}
	s.current = index
	if e.Selection != nil {
		if snippetPosLess(st.start, st.end) {
			e.Selection.Start(st.start.Line, st.start.Col)
		} else {
			e.Selection.Clear()
		}
	}
	e.Cursor.Line = st.end.Line
	e.Cursor.Col = st.end.Col
	e.clampCursor()
	e.scrollViewport()
}

func (e *EditorPaneWidget) placeSnippetCursor(pos selection.Position) {
	if e.Selection != nil {
		e.Selection.Clear()
	}
	e.Cursor.Line = pos.Line
	e.Cursor.Col = pos.Col
	e.clampCursor()
	e.scrollViewport()
}

func (e *EditorPaneWidget) snippetNext() bool {
	s := e.snippetTop()
	if s == nil {
		return false
	}
	for _, idx := range s.positiveIndexes() {
		if idx > s.current {
			e.focusSnippetStop(s, idx)
			return true
		}
	}
	if z, ok := s.zeroStop(); ok {
		e.placeSnippetCursor(z.start)
	} else {
		e.placeSnippetCursor(s.snippetEnd())
	}
	e.completeSnippet()
	return true
}

func (e *EditorPaneWidget) snippetPrevious() bool {
	s := e.snippetTop()
	if s == nil {
		return false
	}
	var prev int
	for _, idx := range s.positiveIndexes() {
		if idx < s.current {
			prev = idx
		}
	}
	if prev != 0 {
		e.focusSnippetStop(s, prev)
	} else if st, ok := s.primaryStop(s.current); ok {
		e.focusSnippetStop(s, st.index)
	}
	return true
}

// completeSnippet finishes the active session and continues in its parent, if
// the snippet was accepted inside an outer placeholder.
func (e *EditorPaneWidget) completeSnippet() {
	s := e.snippetTop()
	if s == nil {
		return
	}
	parent := s.parent
	e.snippets.top = parent
	if parent != nil {
		e.snippetNext()
	}
}

func (e *EditorPaneWidget) validateSnippet() {
	for {
		s := e.snippetTop()
		if s == nil {
			return
		}
		if e.cursorInSnippet(s) {
			return
		}
		e.snippets.top = s.parent
		// The cursor left an inner snippet but may still be in its parent.
	}
}

func (e *EditorPaneWidget) cursorInSnippet(s *snippetSession) bool {
	start, end := s.bounds()
	cursor := selection.Position{Line: e.Cursor.Line, Col: e.Cursor.Col}
	return !snippetPosLess(cursor, start) && !snippetPosLess(end, cursor)
}

// SyncSnippets updates mirrored placeholders after edits and ends a snippet
// when the cursor has left it.
func (e *EditorPaneWidget) SyncSnippets() {
	e.syncSnippets()
	e.validateSnippet()
}

func (e *EditorPaneWidget) syncSnippets() {
	if e.snippetTop() == nil || e.Buf == nil || e.snippets.version == e.Buf.Version() {
		return
	}
	e.syncSnippetStack(e.snippets)
}

func (e *EditorPaneWidget) syncSnippetStack(stack *snippetStack) {
	if stack == nil || stack.top == nil || stack.top.buf != e.Buf || stack.version == e.Buf.Version() {
		return
	}
	for s := stack.top; s != nil; s = s.parent {
		if s.buf != e.Buf || !s.rangesValid(e.Buf.Lines) {
			continue
		}
		e.syncSnippetSession(s)
		s.refreshTexts(e.Buf.Lines)
	}
	stack.version = e.Buf.Version()
}

// syncSnippetStacksForBuffer flushes deferred mirror edits for every snippet
// view of the buffer before a new edit starts.
func (e *EditorPaneWidget) syncSnippetStacksForBuffer() {
	if e.Buf == nil {
		return
	}
	for _, stack := range e.allSnippetStacks() {
		e.syncSnippetStack(stack)
	}
}

// SyncPendingSnippets flushes pending mirror edits before a caller captures
// positions from the buffer.
func (e *EditorPaneWidget) SyncPendingSnippets() {
	e.syncSnippetStacksForBuffer()
}

// BeginAtomicSnippetEdit synchronizes pending mirrors, then keeps edits in the
// group from synchronizing the buffer between their commands.
func (e *EditorPaneWidget) BeginAtomicSnippetEdit() {
	e.syncSnippetStacksForBuffer()
	e.atomicSnippetEdits++
}

func (e *EditorPaneWidget) EndAtomicSnippetEdit() {
	if e.atomicSnippetEdits > 0 {
		e.atomicSnippetEdits--
	}
}

func (e *EditorPaneWidget) syncSnippetSession(s *snippetSession) {
	if !s.rangesValid(e.Buf.Lines) {
		return
	}
	resolved := make(map[int]bool)
	for {
		var changed []int
		for i := range s.stops {
			if resolved[s.stops[i].index] {
				continue
			}
			if snippetRangeText(e.Buf.Lines, s.stops[i].start, s.stops[i].end) != s.texts[i] {
				changed = append(changed, i)
			}
		}
		if len(changed) == 0 {
			return
		}
		primary := changed[0]
		if len(changed) > 1 {
			primary = -1
			for _, candidate := range changed {
				contained := true
				for _, other := range changed {
					if candidate == other {
						continue
					}
					if !snippetStopContains(s.stops[other], s.stops[candidate]) &&
						!snippetSameRange(s.stops[other], s.stops[candidate]) {
						contained = false
						break
					}
				}
				if contained {
					primary = candidate
					break
				}
			}
			if primary < 0 {
				return
			}
		}

		idx := s.stops[primary].index
		newText := snippetRangeText(e.Buf.Lines, s.stops[primary].start, s.stops[primary].end)
		var others []int
		for i := range s.stops {
			if i != primary && s.stops[i].index == idx {
				others = append(others, i)
			}
		}
		// Apply later occurrences first so earlier ranges stay valid.
		slices.SortFunc(others, func(a, b int) int {
			if snippetPosLess(s.stops[a].start, s.stops[b].start) {
				return 1
			}
			if snippetPosLess(s.stops[b].start, s.stops[a].start) {
				return -1
			}
			return 0
		})
		for _, i := range others {
			st := s.stops[i]
			if snippetRangeText(e.Buf.Lines, st.start, st.end) == newText {
				continue
			}
			s.stops[i].preserveRange = true
			e.replaceSnippetRange(st.start, st.end, newText)
		}
		resolved[idx] = true
	}
}

func snippetStopContains(outer, inner snippetStop) bool {
	if snippetPosLess(inner.start, outer.start) || snippetPosLess(outer.end, inner.end) {
		return false
	}
	return outer.start != inner.start || outer.end != inner.end
}

func snippetSameRange(a, b snippetStop) bool {
	return a.start == b.start && a.end == b.end
}

func (e *EditorPaneWidget) replaceSnippetRange(start, end selection.Position, text string) {
	e.markSnippetReplaceTargets(start, end)
	defer e.clearSnippetReplaceTargets()
	e.snippetReplacingRange = true
	defer func() { e.snippetReplacingRange = false }()
	if snippetPosLess(start, end) {
		del := &undo.DeleteSelectionCommand{
			StartLine: start.Line, StartCol: start.Col,
			EndLine: end.Line, EndCol: end.Col,
		}
		e.applyAutoClosingEdit(del)
		if e.Undo != nil {
			e.Undo.AppendToTop(del)
		}
	}
	if text != "" {
		lines := strings.Split(text, "\n")
		if len(lines) == 1 {
			cmd := &undo.InsertStringCommand{Line: start.Line, Col: start.Col, Text: lines[0]}
			e.applyAutoClosingEdit(cmd)
			if e.Undo != nil {
				e.Undo.AppendToTop(cmd)
			}
		} else {
			suffix := ""
			if start.Line >= 0 && start.Line < len(e.Buf.Lines) {
				runes := []rune(e.Buf.Lines[start.Line])
				col := min(max(start.Col, 0), len(runes))
				suffix = string(runes[col:])
			}
			cmd := &undo.PasteCommand{Line: start.Line, Col: start.Col, Text: text, Suffix: suffix}
			e.applyAutoClosingEdit(cmd)
			if e.Undo != nil {
				e.Undo.AppendToTop(cmd)
			}
		}
	}
	e.remapAfterSnippetReplace(start, end, text)
}

func (e *EditorPaneWidget) remapPendingSnippetStops(start, end, inserted selection.Position) {
	e.remapCursorSelectionForSnippetEdit(start, end, inserted)
	for i := range e.pendingSnippetStops {
		st := &e.pendingSnippetStops[i]
		startPos := snippetMove(selection.Position{Line: st.StartLine, Col: st.StartCol}, start, end, inserted, false)
		endPos := snippetMove(selection.Position{Line: st.EndLine, Col: st.EndCol}, start, end, inserted, true)
		if snippetPosLess(endPos, startPos) {
			endPos = startPos
		}
		st.StartLine, st.StartCol = startPos.Line, startPos.Col
		st.EndLine, st.EndCol = endPos.Line, endPos.Col
	}
}

func (e *EditorPaneWidget) remapCursorSelectionForSnippetEdit(start, end, inserted selection.Position) {
	mapPos := func(p selection.Position, isEnd bool) selection.Position {
		return snippetMove(p, start, end, inserted, isEnd)
	}
	if e.Cursor != nil {
		cursor := mapPos(selection.Position{Line: e.Cursor.Line, Col: e.Cursor.Col}, e.Selection != nil && e.Selection.Active)
		e.Cursor.Line, e.Cursor.Col = cursor.Line, cursor.Col
	}
	if e.Selection != nil && e.Selection.Active {
		e.Selection.Anchor = mapPos(e.Selection.Anchor, false)
	}
}

func (e *EditorPaneWidget) markSnippetReplaceTargets(start, end selection.Position) {
	for _, stack := range e.allSnippetStacks() {
		for cur := stack.top; cur != nil; cur = cur.parent {
			for i := range cur.stops {
				if cur.stops[i].preserveRange {
					return
				}
			}
		}
	}
	for _, stack := range e.allSnippetStacks() {
		for cur := stack.top; cur != nil; cur = cur.parent {
			for i := range cur.stops {
				st := &cur.stops[i]
				if st.start == start && st.end == end {
					st.preserveRange = true
				}
			}
		}
	}
}

func (e *EditorPaneWidget) clearSnippetReplaceTargets() {
	for _, stack := range e.allSnippetStacks() {
		for cur := stack.top; cur != nil; cur = cur.parent {
			for i := range cur.stops {
				cur.stops[i].preserveRange = false
			}
		}
	}
}

func (e *EditorPaneWidget) remapAfterSnippetReplace(start, end selection.Position, text string) {
	insertedEnd := start
	if text != "" {
		lines := strings.Split(text, "\n")
		if len(lines) == 1 {
			insertedEnd.Col += len([]rune(lines[0]))
		} else {
			insertedEnd.Line += len(lines) - 1
			insertedEnd.Col = len([]rune(lines[len(lines)-1]))
		}
	}
	mapPos := func(p selection.Position) selection.Position {
		if !snippetPosLess(start, p) {
			return p
		}
		if snippetPosLess(p, end) {
			return start
		}
		if p.Line == end.Line {
			return selection.Position{Line: insertedEnd.Line, Col: insertedEnd.Col + p.Col - end.Col}
		}
		return selection.Position{Line: p.Line + insertedEnd.Line - end.Line, Col: p.Col}
	}
	cursor := mapPos(selection.Position{Line: e.Cursor.Line, Col: e.Cursor.Col})
	e.Cursor.Line, e.Cursor.Col = cursor.Line, cursor.Col
	if e.Selection != nil && e.Selection.Active {
		e.Selection.Anchor = mapPos(e.Selection.Anchor)
	}
	if e.Undo != nil {
		var sel selection.Selection
		if e.Selection != nil {
			sel = *e.Selection
		}
		e.Undo.SetTopAfter(undo.EditPosition{
			Cursor:    undo.CursorPos{Line: e.Cursor.Line, Col: e.Cursor.Col},
			Selection: sel,
		})
	}
	for i := range e.pendingSnippetStops {
		st := &e.pendingSnippetStops[i]
		startPos := mapPos(selection.Position{Line: st.StartLine, Col: st.StartCol})
		endPos := mapPos(selection.Position{Line: st.EndLine, Col: st.EndCol})
		st.StartLine, st.StartCol = startPos.Line, startPos.Col
		st.EndLine, st.EndCol = endPos.Line, endPos.Col
	}
}

// transformSnippetsFor moves every active placeholder across one edit.
func (e *EditorPaneWidget) transformSnippetsFor(cmd undo.EditCommand) {
	start, end, inserted, ok := snippetEditSpan(cmd, e.Buf)
	if ok && e.pendingSnippetRemap && e.pendingSnippetBuf == e.Buf && !e.snippetReplacingRange {
		e.remapPendingSnippetStops(start, end, inserted)
	}
	stacks := e.allSnippetStacks()
	if len(stacks) == 0 {
		return
	}
	if !ok {
		for _, stack := range stacks {
			if stack.top != nil && stack.top.buf == e.Buf {
				stack.top = nil
			}
		}
		return
	}
	for _, stack := range stacks {
		growActive := stack == e.snippets
		for cur := stack.top; cur != nil; cur = cur.parent {
			if cur.buf == e.Buf {
				cur.transform(start, end, inserted, growActive)
			}
		}
	}
}

func (e *EditorPaneWidget) allSnippetStacks() []*snippetStack {
	var stacks []*snippetStack
	seen := map[*snippetStack]bool{}
	add := func(s *snippetStack) {
		if s == nil || seen[s] {
			return
		}
		seen[s] = true
		stacks = append(stacks, s)
	}
	add(e.snippets)
	if e.snippetStacks != nil {
		for _, s := range e.snippetStacks(e.Buf) {
			add(s)
		}
	}
	return stacks
}

func snippetEditSpan(cmd undo.EditCommand, buf *buffer.Buffer) (start, end, inserted selection.Position, ok bool) {
	switch c := cmd.(type) {
	case *autoClosingInsertCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		inserted = selection.Position{Col: len([]rune(c.Text))}
	case *undo.InsertRuneCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		inserted = selection.Position{Col: 1}
	case *undo.InsertStringCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		lines := strings.Split(c.Text, "\n")
		if len(lines) == 1 {
			inserted = selection.Position{Col: len([]rune(lines[0]))}
		} else {
			inserted = selection.Position{Line: len(lines) - 1, Col: len([]rune(lines[len(lines)-1]))}
		}
	case *undo.DeleteRuneCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = selection.Position{Line: c.Line, Col: c.Col + 1}
	case *undo.DeleteSelectionCommand:
		start = selection.Position{Line: c.StartLine, Col: c.StartCol}
		end = selection.Position{Line: c.EndLine, Col: c.EndCol}
	case *undo.SplitLineCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		inserted = selection.Position{Line: 1}
	case *undo.JoinLineCommand:
		if c.Line <= 0 || c.Line >= len(buf.Lines) {
			return start, end, inserted, false
		}
		start = selection.Position{Line: c.Line - 1, Col: len([]rune(buf.Lines[c.Line-1]))}
		end = selection.Position{Line: c.Line, Col: 0}
	case *undo.PasteCommand:
		start = selection.Position{Line: c.Line, Col: c.Col}
		end = start
		lines := strings.Split(c.Text, "\n")
		if len(lines) == 1 {
			inserted = selection.Position{Col: len([]rune(lines[0]))}
		} else {
			inserted = selection.Position{Line: len(lines) - 1, Col: len([]rune(lines[len(lines)-1]))}
		}
	default:
		return start, end, inserted, false
	}
	return start, end, inserted, true
}
