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
	current int
	parent  *snippetSession
}

type snippetStop struct {
	index      int
	start, end selection.Position
}

type snippetStack struct {
	top     *snippetSession
	version uint64
}

func snippetPosLess(a, b selection.Position) bool {
	return a.Line < b.Line || (a.Line == b.Line && a.Col < b.Col)
}

// snippetMove maps one endpoint across an edit that replaced [start, end) with
// inserted. A start endpoint stays before an insertion at the same position; an
// end endpoint grows over it.
func snippetMove(p, start, end, inserted selection.Position, isEnd bool) selection.Position {
	if isEnd {
		if snippetPosLess(p, start) {
			return p
		}
	} else if !snippetPosLess(start, p) {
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

func snippetStopContains(a, b snippetStop) bool {
	return !snippetPosLess(b.start, a.start) && !snippetPosLess(a.end, b.end)
}

func (s *snippetSession) transform(start, end, inserted selection.Position, keepStartIdx int) {
	current := slices.IndexFunc(s.stops, func(st snippetStop) bool { return st.index == s.current })
	orig := slices.Clone(s.stops)
	refIdx := -1
	if keepStartIdx >= 0 && keepStartIdx < len(orig) {
		refIdx = keepStartIdx
	} else if start == end {
		for i := range orig {
			if orig[i].index != s.current {
				continue
			}
			if !snippetPosLess(start, orig[i].start) && !snippetPosLess(orig[i].end, start) {
				refIdx = i
				break
			}
		}
	}
	if start == end {
		var ref snippetStop
		haveRef := refIdx >= 0
		if haveRef {
			ref = orig[refIdx]
		}
		for i := range s.stops {
			st, o := &s.stops[i], orig[i]
			enclosing := i == refIdx
			if !enclosing && haveRef && snippetStopContains(o, ref) {
				// Equal empty ranges are adjacent placeholders, not enclosing ones.
				enclosing = o.start != ref.start || o.end != ref.end || ref.start != ref.end
			}
			if !enclosing && snippetPosLess(o.start, start) && snippetPosLess(start, o.end) {
				enclosing = true
			}
			if enclosing {
				st.start = snippetMove(st.start, start, end, inserted, false)
				st.end = snippetMove(st.end, start, end, inserted, true)
			} else {
				following := snippetPosLess(start, o.end)
				if !following && o.start == start && o.end == start {
					order := refIdx
					if !haveRef {
						order = current
					}
					following = order >= 0 && i > order
				}
				if following {
					st.start = snippetMove(st.start, start, end, inserted, true)
					st.end = snippetMove(st.end, start, end, inserted, true)
				} else {
					st.start = snippetMove(st.start, start, end, inserted, false)
					st.end = snippetMove(st.end, start, end, inserted, false)
				}
			}
			if snippetPosLess(st.end, st.start) {
				st.end = st.start
			}
		}
		return
	}
	for i := range s.stops {
		st := &s.stops[i]
		st.start = snippetMove(st.start, start, end, inserted, false)
		st.end = snippetMove(st.end, start, end, inserted, true)
		if snippetPosLess(st.end, st.start) {
			st.end = st.start
		}
	}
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
	if s != nil && (s.buf != e.Buf || e.snippets.version != e.Buf.Version()) {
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
	s := &snippetSession{buf: e.Buf, parent: e.snippetTop()}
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
	e.snippets.top = s
	e.snippets.version = e.Buf.Version()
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

var closerOpeners = map[rune]rune{')': '(', ']': '[', '}': '{', '"': '"', '\'': '\''}

// snippetSkip reports whether typing r should step over the same character
// that the snippet inserted right after the current placeholder.
func (e *EditorPaneWidget) snippetSkip(r rune) bool {
	s, opener := e.snippetTop(), closerOpeners[r]
	if s == nil || opener == 0 || !e.AutoClosing.SkipClosing {
		return false
	}
	line, col := e.Cursor.Line, e.Cursor.Col
	st, ok := s.stopAtCurrent(selection.Position{Line: line, Col: col})
	runes := []rune(e.Buf.Lines[line])
	if !ok || st.start.Line != line || st.end != (selection.Position{Line: line, Col: col}) || col >= len(runes) || runes[col] != r {
		return false
	}
	typed := string(runes[st.start.Col:col])
	if opener == r {
		typed = strings.ReplaceAll(typed, `\`+string(r), "")
		if autoClosingEscaped(runes, col) || strings.Count(typed, string(r))%2 != 0 {
			return false
		}
	} else if strings.Count(typed, string(opener)) > strings.Count(typed, string(r)) {
		return false
	} else if h := e.autoClosingSyntax(); h != nil {
		if inside, known := h.StringAt(e.Buf, line, col); inside || !known {
			return false
		}
	}
	if z, ok := s.zeroStop(); ok && z.start == (selection.Position{Line: line, Col: col + 1}) {
		// Nothing is left to visit, so the next Tab must indent again.
		e.snippets.top = s.parent
	}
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

// SyncSnippets ends a snippet when the cursor has left it.
func (e *EditorPaneWidget) SyncSnippets() {
	for s := e.snippetTop(); s != nil && !e.cursorInSnippet(s); s = e.snippetTop() {
		e.snippets.top = s.parent
	}
}

func (e *EditorPaneWidget) cursorInSnippet(s *snippetSession) bool {
	start, end := s.bounds()
	cursor := selection.Position{Line: e.Cursor.Line, Col: e.Cursor.Col}
	return !snippetPosLess(cursor, start) && !snippetPosLess(end, cursor)
}

type snippetPlaceholderRef struct {
	session    *snippetSession
	occurrence int
}

func appendSnippetRef(refs []snippetPlaceholderRef, ref snippetPlaceholderRef) []snippetPlaceholderRef {
	for _, r := range refs {
		if r.session == ref.session && r.occurrence == ref.occurrence {
			return refs
		}
	}
	return append(refs, ref)
}

// applyEdit applies cmd and moves every active placeholder across it. When cmd
// edits the current placeholder and that index occurs more than once, the same
// change is applied to the other occurrences. It returns the command to record
// for undo, which may be a batch that includes the mirrored edits.
func (e *EditorPaneWidget) applyEdit(cmd undo.EditCommand) undo.EditCommand {
	s := e.snippetTop()
	if s == nil {
		cmd.Apply(e.Buf)
		return cmd
	}
	before := e.editPosition()
	var refs []snippetPlaceholderRef
	e.applyEditLeaf(cmd, &refs)
	mirrors := e.mirrorSnippetRefs(s, refs)
	if e.snippets != nil {
		e.snippets.version = e.Buf.Version()
	}
	if len(mirrors) == 0 {
		return cmd
	}
	return &undo.BatchCommand{
		Commands:    append([]undo.EditCommand{cmd}, mirrors...),
		Before:      before,
		After:       e.snippetAfterEdit(cmd, mirrors),
		GroupAnchor: runeGroupAnchor(cmd),
	}
}

func runeGroupAnchor(cmd undo.EditCommand) undo.EditCommand {
	switch cmd.(type) {
	case *undo.InsertRuneCommand, *undo.DeleteRuneCommand:
		return cmd
	}
	return nil
}

// applyEditLeaf applies one command and shifts every snippet stop across it
// without mirroring, recording the edited placeholder occurrences for a later
// mirror pass.
func (e *EditorPaneWidget) applyEditLeaf(cmd undo.EditCommand, refs *[]snippetPlaceholderRef) undo.EditCommand {
	s := e.snippetTop()
	if s == nil {
		cmd.Apply(e.Buf)
		return cmd
	}
	start, end, inserted, ok := snippetEditSpan(cmd, e.Buf)
	if !ok {
		e.snippets.top = nil
		cmd.Apply(e.Buf)
		e.snippets.version = e.Buf.Version()
		return cmd
	}
	occurrence := s.currentOccurrence(start, end)
	var ancestors []snippetPlaceholderRef
	for cur := s; cur.parent != nil; cur = cur.parent {
		if occ := cur.parent.currentOccurrence(start, end); occ >= 0 {
			ancestors = append(ancestors, snippetPlaceholderRef{session: cur.parent, occurrence: occ})
		}
	}
	cmd.Apply(e.Buf)
	snippetTransformChain(s, start, end, inserted, s, occurrence)
	e.snippets.version = e.Buf.Version()
	if refs != nil {
		if occurrence >= 0 {
			*refs = appendSnippetRef(*refs, snippetPlaceholderRef{session: s, occurrence: occurrence})
		}
		for _, a := range ancestors {
			*refs = appendSnippetRef(*refs, a)
		}
	}
	return cmd
}

// mirrorSnippetRefs mirrors the final text of every recorded placeholder
// occurrence, active session first and then each ancestor.
func (e *EditorPaneWidget) mirrorSnippetRefs(root *snippetSession, refs []snippetPlaceholderRef) []undo.EditCommand {
	if root == nil || len(refs) == 0 {
		return nil
	}
	var mirrors []undo.EditCommand
	for cur := root; cur != nil; cur = cur.parent {
		for _, ref := range refs {
			if ref.session != cur {
				continue
			}
			st := ref.session.stops[ref.occurrence]
			newText := snippetText(e.Buf, st.start, st.end)
			mirrors = append(mirrors, e.mirrorSnippetPlaceholder(root, ref.session, ref.occurrence, newText)...)
		}
	}
	return mirrors
}

func (e *EditorPaneWidget) editPosition() *undo.EditPosition {
	pos := &undo.EditPosition{
		Cursor: undo.CursorPos{Line: e.Cursor.Line, Col: e.Cursor.Col},
	}
	if e.Selection != nil {
		pos.Selection = *e.Selection
	}
	return pos
}

// snippetAfterEdit records where the user's cursor lands after cmd and its
// mirrored edits, so redo does not derive it from the last mirror command.
func (e *EditorPaneWidget) snippetAfterEdit(cmd undo.EditCommand, mirrors []undo.EditCommand) *undo.EditPosition {
	return e.snippetAfterEditBatch([]undo.EditCommand{cmd}, mirrors)
}

func (e *EditorPaneWidget) snippetAfterEditBatch(originals, mirrors []undo.EditCommand) *undo.EditPosition {
	var pos selection.Position
	have := false
	for _, cmd := range originals {
		if p, ok := snippetCursorAfterCommand(cmd); ok {
			pos, have = p, true
		}
	}
	if !have {
		pos = selection.Position{Line: e.Cursor.Line, Col: e.Cursor.Col}
	}
	for _, mirror := range mirrors {
		start, end, inserted, ok := snippetEditSpan(mirror, e.Buf)
		if !ok {
			continue
		}
		pos = snippetMove(pos, start, end, inserted, false)
	}
	return &undo.EditPosition{Cursor: undo.CursorPos{Line: pos.Line, Col: pos.Col}}
}

func editMirrorCommands(effective, original undo.EditCommand) []undo.EditCommand {
	orig := make(map[undo.EditCommand]bool)
	collectOriginalCommands(original, orig)
	var mirrors []undo.EditCommand
	var walk func(undo.EditCommand)
	walk = func(cmd undo.EditCommand) {
		if batch, ok := cmd.(*undo.BatchCommand); ok {
			for _, child := range batch.Commands {
				walk(child)
			}
			return
		}
		if !orig[cmd] {
			mirrors = append(mirrors, cmd)
		}
	}
	walk(effective)
	return mirrors
}

func snippetCursorAfterCommand(cmd undo.EditCommand) (selection.Position, bool) {
	switch c := cmd.(type) {
	case *autoClosingInsertCommand:
		return selection.Position{Line: c.Line, Col: c.Col + 1}, true
	case *undo.InsertRuneCommand:
		return selection.Position{Line: c.Line, Col: c.Col + 1}, true
	case *undo.InsertStringCommand:
		return selection.Position{Line: c.Line, Col: c.Col + len([]rune(c.Text))}, true
	case *undo.DeleteRuneCommand:
		return selection.Position{Line: c.Line, Col: c.Col}, true
	case *undo.DeleteSelectionCommand:
		return selection.Position{Line: c.StartLine, Col: c.StartCol}, true
	case *undo.SplitLineCommand:
		return selection.Position{Line: c.Line + 1}, true
	case *undo.JoinLineCommand:
		return selection.Position{Line: c.Line - 1, Col: c.PrevLen}, true
	case *undo.PasteCommand:
		lines := strings.Split(c.Text, "\n")
		if len(lines) == 1 {
			return selection.Position{Line: c.Line, Col: c.Col + len([]rune(lines[0]))}, true
		}
		return selection.Position{
			Line: c.Line + len(lines) - 1,
			Col:  len([]rune(lines[len(lines)-1])),
		}, true
	case *undo.ReplaceLinesCommand:
		return selection.Position{Line: c.Start}, true
	default:
		return selection.Position{}, false
	}
}

func (s *snippetSession) stopAtCurrent(pos selection.Position) (snippetStop, bool) {
	if s.current <= 0 {
		return snippetStop{}, false
	}
	for _, st := range s.stops {
		if st.index != s.current {
			continue
		}
		if !snippetPosLess(pos, st.start) && !snippetPosLess(st.end, pos) {
			return st, true
		}
	}
	return snippetStop{}, false
}

func snippetTransformChain(s *snippetSession, start, end, inserted selection.Position, target *snippetSession, keepStartIdx int) {
	for cur := s; cur != nil; cur = cur.parent {
		keep := -1
		if cur == target {
			keep = keepStartIdx
		}
		cur.transform(start, end, inserted, keep)
	}
}

// currentOccurrence returns the index in s.stops of the current placeholder
// occurrence that contains [start, end), or -1.
func (s *snippetSession) currentOccurrence(start, end selection.Position) int {
	if s.current <= 0 {
		return -1
	}
	for i, st := range s.stops {
		if st.index != s.current {
			continue
		}
		if !snippetPosLess(start, st.start) && !snippetPosLess(st.end, end) {
			return i
		}
	}
	return -1
}

func snippetText(buf *buffer.Buffer, start, end selection.Position) string {
	if start.Line < 0 || end.Line >= len(buf.Lines) || snippetPosLess(end, start) {
		return ""
	}
	if start.Line == end.Line {
		runes := []rune(buf.Lines[start.Line])
		sc, ec := min(start.Col, len(runes)), min(end.Col, len(runes))
		if sc >= ec {
			return ""
		}
		return string(runes[sc:ec])
	}
	first := []rune(buf.Lines[start.Line])
	out := append([]rune{}, first[min(start.Col, len(first)):]...)
	for line := start.Line + 1; line < end.Line; line++ {
		out = append(out, '\n')
		if line < len(buf.Lines) {
			out = append(out, []rune(buf.Lines[line])...)
		}
	}
	out = append(out, '\n')
	last := []rune(buf.Lines[end.Line])
	out = append(out, last[:min(end.Col, len(last))]...)
	return string(out)
}

// mirrorSnippetPlaceholder replaces every other occurrence of the placeholder
// at occurrence with text. root is the active top session whose stops must stay
// valid; target is the session that owns occurrence. It returns the applied
// commands.
func (e *EditorPaneWidget) mirrorSnippetPlaceholder(root, target *snippetSession, occurrence int, text string) []undo.EditCommand {
	index := target.stops[occurrence].index
	var targets []int
	for i := range target.stops {
		if i != occurrence && target.stops[i].index == index {
			targets = append(targets, i)
		}
	}
	// Work right to left so earlier edits do not move later targets.
	slices.SortFunc(targets, func(a, b int) int {
		if snippetPosLess(target.stops[b].start, target.stops[a].start) {
			return -1
		}
		if snippetPosLess(target.stops[a].start, target.stops[b].start) {
			return 1
		}
		return 0
	})
	var cmds []undo.EditCommand
	for _, i := range targets {
		start, end := target.stops[i].start, target.stops[i].end
		if snippetText(e.Buf, start, end) == text {
			continue
		}
		for _, cmd := range snippetReplaceCommands(start, end, text, e.Buf) {
			spanStart, spanEnd, spanInserted, ok := snippetEditSpan(cmd, e.Buf)
			if !ok {
				continue
			}
			cmd.Apply(e.Buf)
			snippetTransformChain(root, spanStart, spanEnd, spanInserted, target, i)
			e.shiftSnippetCursor(spanStart, spanEnd, spanInserted)
			cmds = append(cmds, cmd)
		}
	}
	return cmds
}

func snippetReplaceCommands(start, end selection.Position, text string, buf *buffer.Buffer) []undo.EditCommand {
	var cmds []undo.EditCommand
	if snippetPosLess(start, end) {
		cmds = append(cmds, &undo.DeleteSelectionCommand{
			StartLine: start.Line, StartCol: start.Col,
			EndLine: end.Line, EndCol: end.Col,
		})
	}
	if text == "" {
		return cmds
	}
	if !strings.Contains(text, "\n") {
		cmds = append(cmds, &undo.InsertStringCommand{Line: start.Line, Col: start.Col, Text: text})
		return cmds
	}
	suffix := ""
	if end.Line < len(buf.Lines) {
		runes := []rune(buf.Lines[end.Line])
		suffix = string(runes[min(end.Col, len(runes)):])
	}
	cmds = append(cmds, &undo.PasteCommand{Line: start.Line, Col: start.Col, Text: text, Suffix: suffix})
	return cmds
}

func (e *EditorPaneWidget) shiftSnippetCursor(start, end, inserted selection.Position) {
	cur := selection.Position{Line: e.Cursor.Line, Col: e.Cursor.Col}
	if moved := snippetMove(cur, start, end, inserted, false); moved != cur {
		e.Cursor.Line, e.Cursor.Col = moved.Line, moved.Col
	}
	if e.Selection != nil && e.Selection.Active {
		a := e.Selection.Anchor
		if moved := snippetMove(a, start, end, inserted, false); moved != a {
			e.Selection.Anchor = moved
		}
	}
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
