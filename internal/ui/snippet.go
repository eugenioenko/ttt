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
	peers   map[int]*snippetSession
	cursor  int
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

func (s *snippetSession) transform(start, end, inserted selection.Position, owner int) {
	for _, peer := range s.peers {
		peer.transform(start, end, inserted, owner)
	}
	// At a shared boundary, the copy to the left stays put when the
	// right cursor inserts. A copy to the right moves as a whole.
	if start == end && owner >= 0 && s.cursor < owner {
		return
	}
	current := slices.IndexFunc(s.stops, func(st snippetStop) bool { return st.index == s.current })
	for i := range s.stops {
		st := &s.stops[i]
		// A stop touching the end of the one being typed in must move along,
		// or Tab would go back to before the typed text.
		follows := start == end && st.start == start && (i > current || owner >= 0 && s.cursor > owner)
		st.start = snippetMove(st.start, start, end, inserted, follows)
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
	e.StartSnippets([][]SnippetStop{stops})
}

// StartSnippets keeps a separate set of stops for each cursor in document order.
func (e *EditorPaneWidget) StartSnippets(sets [][]SnippetStop) {
	if e.Buf == nil {
		return
	}
	primary := 0
	if len(sets) > 1 {
		primary = e.Multi.Primary
	}
	s := newSnippetSession(sets[primary], primary)
	if s.current == 0 {
		return
	}
	if len(sets) > 1 {
		s.peers = make(map[int]*snippetSession, len(sets)-1)
		for i, stops := range sets {
			if i != primary {
				s.peers[i] = newSnippetSession(stops, i)
			}
		}
	}
	if e.snippets == nil {
		e.snippets = &snippetStack{}
	}
	s.buf, s.parent = e.Buf, e.snippetTop()
	e.snippets.top = s
	e.snippets.version = e.Buf.Version()
}

func newSnippetSession(stops []SnippetStop, cursor int) *snippetSession {
	s := &snippetSession{cursor: cursor}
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
	return s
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
	if s.peers != nil {
		e.syncToMulti()
		for i, peer := range s.peers {
			peer.current = index
			st, _ := peer.primaryStop(index)
			c := &e.Multi.Cursors[i]
			c.Line, c.Col = st.end.Line, st.end.Col
			c.Sel.Clear()
			if snippetPosLess(st.start, st.end) {
				c.Sel.Start(st.start.Line, st.start.Col)
			}
		}
	}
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
	if s.peers != nil {
		e.focusSnippetStop(s, 0)
	} else if z, ok := s.zeroStop(); ok {
		e.placeSnippetCursor(z.start)
	} else {
		e.placeSnippetCursor(s.snippetEnd())
	}
	e.completeSnippet()
	return true
}

var closerOpeners = map[rune]rune{')': '(', ']': '[', '}': '{', '"': '"', '\'': '\''}

func (e *EditorPaneWidget) snippetSkip(r rune) bool {
	s := e.snippetTop()
	line, col := e.Cursor.Line, e.Cursor.Col
	if !e.canSkipSnippetCloser(s, line, col, r) {
		return false
	}
	if s.atFinalStop(line, col+1) {
		e.snippets.top = s.parent
	}
	return true
}

func (s *snippetSession) forCursor(i int) *snippetSession {
	if i == s.cursor {
		return s
	}
	return s.peers[i]
}

func (e *EditorPaneWidget) allAtFinalStop(s *snippetSession) bool {
	for i, c := range e.Multi.Cursors {
		if !s.forCursor(i).atFinalStop(c.Line, c.Col) {
			return false
		}
	}
	return true
}

func (s *snippetSession) atFinalStop(line, col int) bool {
	z, ok := s.zeroStop()
	return ok && z.start == (selection.Position{Line: line, Col: col})
}

func (e *EditorPaneWidget) canSkipSnippetCloser(s *snippetSession, line, col int, r rune) bool {
	opener := closerOpeners[r]
	if s == nil || opener == 0 || !e.AutoClosing.SkipClosing {
		return false
	}
	st, ok := s.primaryStop(s.current)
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
	if s.peers != nil {
		if !e.isMultiActive() || len(e.Multi.Cursors) != len(s.peers)+1 {
			return false
		}
		for i, peer := range s.peers {
			c := e.Multi.Cursors[i]
			if !peer.contains(selection.Position{Line: c.Line, Col: c.Col}) {
				return false
			}
		}
	}
	return s.contains(selection.Position{Line: e.Cursor.Line, Col: e.Cursor.Col})
}

func (s *snippetSession) contains(cursor selection.Position) bool {
	start, end := s.bounds()
	return !snippetPosLess(cursor, start) && !snippetPosLess(end, cursor)
}

// applyEdit applies cmd to the buffer and moves every active placeholder
// across it.
func (e *EditorPaneWidget) applyEdit(cmd undo.EditCommand, owner int) {
	s := e.snippetTop()
	if s == nil {
		cmd.Apply(e.Buf)
		return
	}
	if !s.follow(cmd, e.Buf, owner) {
		e.snippets.top = nil
	}
	cmd.Apply(e.Buf)
	e.snippets.version = e.Buf.Version()
}

func (s *snippetSession) follow(cmd undo.EditCommand, buf *buffer.Buffer, owner int) bool {
	start, end, inserted, ok := snippetEditSpan(cmd, buf)
	if !ok {
		return false
	}
	for cur := s; cur != nil; cur = cur.parent {
		cursor := -1
		if cur.peers != nil {
			cursor = owner
		}
		cur.transform(start, end, inserted, cursor)
	}
	return true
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
