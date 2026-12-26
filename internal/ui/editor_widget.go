package ui

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/cursor"
	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/core/fold"
	"github.com/eugenioenko/ttt/v2/internal/core/multicursor"
	"github.com/eugenioenko/ttt/v2/internal/core/selection"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/view"

	"github.com/gdamore/tcell/v3"
)

const maxBracketColorLines = 10_000

type Bookmark struct {
	Icon  rune
	Style term.Style
}

type EditorPaneWidget struct {
	BaseWidget
	lineScratch                      []screenCell
	Buf                              *buffer.Buffer
	Cursor                           *cursor.Cursor
	Viewport                         *view.Viewport
	MouseScrollLines                 int
	hScrollPending                   bool
	Undo                             *undo.UndoStack
	Selection                        *selection.Selection
	CursorX                          int
	CursorY                          int
	TabSize                          int
	UseTabs                          bool
	LineNumbers                      bool
	IndentGuides                     bool
	DisableFirstIndentGuideHighlight bool
	FullLineSelection                bool
	GutterStyle                      string
	markerGutterPadding              int
	LegacyScrollbarGlyphs            bool
	ScrollbarGitMarks                bool
	FoldChevronCollapsed             rune
	FoldChevronExpanded              rune
	WordWrap                         bool
	WordWrapColumn                   int
	WrapWords                        bool
	AutoDedent                       bool
	AutoClosing                      config.AutoClosingSettings
	AutoSurround                     config.AutoSurroundSettings
	autoClosing                      *autoClosingState
	autoClosingPath                  string
	plainText                        bool
	AutoIndent                       bool
	BracketPairColorization          bool
	BracketColorStyles               []term.Style
	Highlighter                      *highlight.Highlighter
	SearchQuery                      string
	SearchOptions                    SearchOptions
	SearchMatches                    []FindMatch
	SearchActive                     int
	lastClickTime                    int64
	lastClickLine                    int
	lastClickCol                     int
	clickCount                       int
	mouseDown                        bool
	scrollbar                        Scrollbar
	hscrollbar                       HScrollbar
	Diagnostics                      []Diagnostic
	Folds                            *fold.State
	snippets                         *snippetStack
	snippetStacks                    func(*buffer.Buffer) []*snippetStack
	pendingSnippetStops              []SnippetStop
	pendingSnippetBuf                *buffer.Buffer
	pendingSnippetRemap              bool
	snippetReplacingRange            bool
	atomicSnippetEdits               int
	OnChange                         func()
	Edit                             EditKind
	bufferDirty                      bool
	Multi                            *multicursor.MultiCursor
	gutterHover                      bool
	gutterHoverLine                  int
	mouseDownX, mouseDownY           int
	PostDragAutoScrollTick           func(generation uint64)
	dragPointerX                     int
	dragPointerY                     int
	autoScrollTimer                  *time.Timer
	autoScrollGeneration             uint64
	maxWidthSeen                     int
	searchByLine                     map[int][]int
	diagByLine                       map[int][]int
	LineChanges                      []diff.LineChangeKind
	BookmarkOverlay                  func(int) (Bookmark, bool)
	Bookmarks                        map[int]Bookmark
	OnBookmarkChange                 func(line int, action string, b Bookmark)
	OnCursorJump                     func(line, col int)
	OnGutterClick                    func(line int) bool
	mergeTextEdit                    func(mergeConflict, int, []string) undo.EditCommand
	ReadOnly                         bool
	bracketColorCache                bracketColorMap
	bracketColorDirty                bool
	bracketMatchCache                bracketMatch
	bracketGen                       int
	rowMap                           []editorRow
	rowMapTop                        int
	rowMapOffset                     int
	links                            editorLinks
	LinkWorkDir                      string
	ControlModifiers                 *tcell.ModMask
	NativeLinks                      bool
	OnOpenURL                        func(string)
	OnOpenFile                       func(string, int, int)
	OnLinkHover                      func(*EditorPaneWidget)
	ResolveFileLinks                 FileLinkResolver
	topRowOffset                     int
	topOffsetLine                    int
	goalContext                      cursorGoalContext
	phantoms                         map[int]int
	phantomGen                       uint64
	conflicts                        map[int]mergeConflict
	conflictHeaders                  []int
	conflictValid                    bool
	conflictIncomplete               bool
	conflictVer                      uint64
	conflictData                     *string
	conflictGen                      uint64
	conflictHover                    [2]int
	conflictPress                    bool
	DiffOverlay                      *DiffOverlay
	diffNumDigits                    int
	// Passive panes draw no active line or bracket match: a diff pane that
	// does not have the keys.
	Passive bool
	// Embedded panes are drawn inside a host that owns scrolling, so they draw
	// no scrollbars of their own.
	Embedded bool
	// NoWrapMargin wraps at the full text width; wrapCols caps it, so the
	// two panes of a split diff wrap at the same column.
	NoWrapMargin    bool
	wrapCols        int
	followingScroll bool
	layoutCache     [4]*rowLayout
	layoutNext      int
	gitChanges      gitChangeIndex

	// revealGapRow asks a diff to open a gap row the cursor jumped onto,
	// where moving onto one normally leaves it collapsed.
	revealGapRow bool

	// maxTextWidthSeen keeps the widest sampled line, so the extent holds when
	// that line scrolls away. previewLineWidths adds the previews of lines that
	// carry them, so removing a preview can lower the extent without rescanning
	// the lines the viewport no longer shows.
	maxTextWidthSeen  int
	previewLineWidths map[int]int
}

func NewEditorPaneWidget(buf *buffer.Buffer, cur *cursor.Cursor, vp *view.Viewport) *EditorPaneWidget {
	return &EditorPaneWidget{
		Buf:               buf,
		Cursor:            cur,
		Viewport:          vp,
		MouseScrollLines:  config.DefaultMouseScrollLines,
		AutoDedent:        true,
		AutoIndent:        true,
		AutoClosing:       config.DefaultAutoClosingSettings(),
		ScrollbarGitMarks: true,
		bracketColorDirty: true,
		conflictHover:     [2]int{-1, -1},
	}
}

func (e *EditorPaneWidget) InvalidateBracketColors() {
	e.bracketColorDirty = true
	e.bracketGen++
}

func (e *EditorPaneWidget) Focusable() bool { return true }

func (e *EditorPaneWidget) GutterWidth() int {
	if e.DiffOverlay.diffGutter() {
		return e.DiffOverlay.gutterWidth()
	}
	if !e.LineNumbers {
		if e.GutterStyle != "minimal" {
			return 1 + e.markerGutterPadding
		}
		return 0
	}
	digits := max(len(strconv.Itoa(len(e.Buf.Lines))), e.diffNumDigits, 2)
	switch e.GutterStyle {
	case "minimal":
		return digits + 1
	case "extended":
		return digits + 5
	default:
		return digits + 3
	}
}

const bookmarkColumn = 0

func (e *EditorPaneWidget) validBookmarkLine(line int) bool {
	return e.Buf != nil && line >= 0 && line < len(e.Buf.Lines)
}

func (e *EditorPaneWidget) SetBookmark(line int, icon rune, style term.Style) {
	if !e.validBookmarkLine(line) {
		return
	}
	if e.Bookmarks == nil {
		e.Bookmarks = make(map[int]Bookmark)
	}
	b := Bookmark{Icon: icon, Style: style}
	e.Bookmarks[line] = b
	e.fireBookmarkChange(line, "set", b)
}

func (e *EditorPaneWidget) GetBookmark(line int) (Bookmark, bool) {
	b, ok := e.Bookmarks[line]
	return b, ok
}

func (e *EditorPaneWidget) RemoveBookmark(line int) {
	if _, ok := e.Bookmarks[line]; !ok {
		return
	}
	delete(e.Bookmarks, line)
	e.fireBookmarkChange(line, "remove", Bookmark{})
}

func (e *EditorPaneWidget) SetAllBookmarks(items map[int]Bookmark) {
	for line := range items {
		if !e.validBookmarkLine(line) {
			delete(items, line)
		}
	}
	e.Bookmarks = items
	e.fireBookmarkChange(-1, "set_all", Bookmark{})
}

func (e *EditorPaneWidget) GetAllBookmarks() map[int]Bookmark {
	return e.Bookmarks
}

func (e *EditorPaneWidget) ClearBookmarks() {
	e.Bookmarks = nil
	e.fireBookmarkChange(-1, "clear", Bookmark{})
}

func (e *EditorPaneWidget) fireBookmarkChange(line int, action string, b Bookmark) {
	if e.OnBookmarkChange != nil {
		e.OnBookmarkChange(line, action, b)
	}
}

func (e *EditorPaneWidget) computeMaxLineWidth() int {
	tabW := e.resolveTabSize()
	textMax := e.maxTextWidthSeen
	topLine := e.Viewport.TopLine
	botLine := min(topLine+e.Viewport.Height, len(e.Buf.Lines))
	for i := topLine; i < botLine; i++ {
		lw := bufColToVisualCol(e.Buf.Lines[i], len([]rune(e.Buf.Lines[i])), tabW)
		if lw > textMax {
			textMax = lw
		}
		if ghosts := e.previewsOnLine(i); len(ghosts) > 0 {
			if e.previewLineWidths == nil {
				e.previewLineWidths = map[int]int{}
			}
			for _, ghost := range ghosts {
				if ghost.noExtent {
					continue
				}
				lw += ghost.width(tabW)
			}
			e.previewLineWidths[i] = lw
		}
	}
	e.maxTextWidthSeen = textMax
	e.recomputeMaxWidth()
	return e.maxWidthSeen
}

func (e *EditorPaneWidget) recomputeMaxWidth() {
	maxW := e.maxTextWidthSeen
	for _, w := range e.previewLineWidths {
		if w > maxW {
			maxW = w
		}
	}
	e.maxWidthSeen = maxW
}

// syncPreviewWidths re-measures the lines whose previews changed and lowers the
// extent when the widest one lost them, leaving the rest of the cached widths
// alone.
func (e *EditorPaneWidget) syncPreviewWidths(prev, next *DiffOverlay) {
	seen := map[int]bool{}
	var affected []int
	for _, o := range []*DiffOverlay{prev, next} {
		if o == nil {
			continue
		}
		for line := range o.GhostText {
			if !seen[line] {
				seen[line] = true
				affected = append(affected, line)
			}
		}
	}
	if len(affected) == 0 {
		return
	}
	if e.previewLineWidths == nil {
		e.previewLineWidths = map[int]int{}
	}
	tabW := e.resolveTabSize()
	for _, line := range affected {
		ghosts := e.previewsOnLine(line)
		if len(ghosts) == 0 {
			delete(e.previewLineWidths, line)
			continue
		}
		w := bufColToVisualCol(e.Buf.Lines[line], len([]rune(e.Buf.Lines[line])), tabW)
		for _, ghost := range ghosts {
			if ghost.noExtent {
				continue
			}
			w += ghost.width(tabW)
		}
		e.previewLineWidths[line] = w
	}
	e.recomputeMaxWidth()
	e.clampLeftCol()
}

// resetWidthCache forgets the sampled line widths after the pane's buffer
// changed, since the cached line numbers no longer describe it.
func (e *EditorPaneWidget) resetWidthCache() {
	e.maxWidthSeen = 0
	e.maxTextWidthSeen = 0
	e.previewLineWidths = nil
}

func (e *EditorPaneWidget) clampLeftCol() {
	editorW := e.Viewport.Width
	maxW := e.computeMaxLineWidth()
	if line := e.Cursor.Line; line >= 0 && line < len(e.Buf.Lines) {
		tabW := e.resolveTabSize()
		caret := bufColToVisualCol(e.Buf.Lines[line], e.Cursor.Col, tabW) + ghostShiftBefore(e.previewsOnLine(line), e.Cursor.Col, tabW)
		// The end-of-line caret occupies the cell after the final character.
		maxW = max(maxW, caret+1)
	}
	max := maxW - editorW
	if max < 0 {
		max = 0
	}
	if e.Viewport.LeftCol > max {
		e.Viewport.LeftCol = max
	}
	if e.Viewport.LeftCol < 0 {
		e.Viewport.LeftCol = 0
	}
}

func (e *EditorPaneWidget) RefreshSearch() {
	if e.SearchQuery == "" || e.Buf == nil {
		return
	}
	matches, err := FindInLines(e.Buf.Lines, e.SearchQuery, e.SearchOptions)
	if err != nil {
		return
	}
	e.SearchMatches = matches
	e.SearchActive = min(e.SearchActive, max(len(matches)-1, 0))
	e.buildSearchIndex()
}

func (e *EditorPaneWidget) searchMatchAt(line, col int) int {
	if e.searchByLine == nil {
		// In-file previews arrive in position order. Looking up visible cells
		// directly avoids rebuilding a whole-file index after each batch.
		i := sort.Search(len(e.SearchMatches), func(i int) bool {
			m := e.SearchMatches[i]
			return m.Line > line || (m.Line == line && m.Col+m.Len > col)
		})
		if i < len(e.SearchMatches) {
			m := e.SearchMatches[i]
			if m.Line == line && m.Col <= col {
				return i
			}
		}
		return -1
	}
	for _, i := range e.searchByLine[line] {
		m := e.SearchMatches[i]
		if m.Col <= col && col < m.Col+m.Len {
			return i
		}
	}
	return -1
}

func (e *EditorPaneWidget) buildSearchIndex() {
	e.searchByLine = make(map[int][]int, len(e.SearchMatches))
	for i, m := range e.SearchMatches {
		e.searchByLine[m.Line] = append(e.searchByLine[m.Line], i)
	}
}

func (e *EditorPaneWidget) buildDiagIndex() {
	e.diagByLine = make(map[int][]int)
	for i, d := range e.Diagnostics {
		for line := d.StartLine; line <= d.EndLine; line++ {
			e.diagByLine[line] = append(e.diagByLine[line], i)
		}
	}
}

func (e *EditorPaneWidget) hasFolds() bool {
	return !e.WordWrap && e.Folds != nil && e.Folds.HasCollapsedFolds()
}

func (e *EditorPaneWidget) ensureTopLineVisible() {
	if e.Folds == nil {
		return
	}
	if r := e.Folds.ContainingFold(e.Viewport.TopLine); r != nil {
		e.Viewport.TopLine = r.StartLine
	}
}

func (e *EditorPaneWidget) screenToBufferLine(y int) int {
	return e.rowAt(y).bufLine
}

func (e *EditorPaneWidget) DiagnosticAt(line, col int) *Diagnostic {
	for i := range e.Diagnostics {
		d := &e.Diagnostics[i]
		if line < d.StartLine || line > d.EndLine {
			continue
		}
		if line == d.StartLine && col < d.StartCol {
			continue
		}
		if line == d.EndLine && col >= d.EndCol {
			continue
		}
		return d
	}
	return nil
}

func (e *EditorPaneWidget) exec(cmd undo.EditCommand) {
	if e.atomicSnippetEdits == 0 {
		e.syncSnippetStacksForBuffer()
	}
	version, prevLines := e.Buf.Version(), len(e.Buf.Lines)
	e.applyAutoClosingEdit(cmd)
	if undo.IsNoop(cmd) {
		return
	}
	if e.Undo != nil {
		e.Undo.Push(cmd)
	}
	e.bufferDirty = true
	e.refreshFoldsAfterEdit(version, prevLines)
}

const asyncFoldLines = 50_000

func (e *EditorPaneWidget) refreshFoldsAfterEdit(version uint64, prevLines int) {
	if e.remapFolds(version) || len(e.Buf.Lines) != prevLines {
		e.refreshFolds()
	}
}

func (e *EditorPaneWidget) remapFolds(version uint64) bool {
	if e.Folds == nil || !e.Folds.HasCollapsedFolds() || version == e.Buf.Version() {
		return false
	}
	shifted := false
	if !e.Buf.ChangesSince(version, func(c buffer.Change) {
		if c.Removed != c.Added {
			e.Folds.ShiftCollapsed(c.Start, c.Removed, c.Added)
			shifted = true
		}
	}) {
		e.Folds.ExpandAll()
		return true
	}
	return shifted
}

func (e *EditorPaneWidget) refreshFolds() {
	if e.Folds == nil {
		return
	}
	buf := e.Buf
	// Collapsed folds hide lines, so they need ranges that match the edit now.
	if len(buf.Lines) < asyncFoldLines || e.Folds.HasCollapsedFolds() {
		e.Folds.SetRanges(fold.ComputeIndentRanges(buf.Lines))
		return
	}
	e.Folds.MarkStale(func() []fold.Range { return fold.ComputeIndentRanges(buf.Lines) })
}

func (e *EditorPaneWidget) ExecCommand(cmd undo.EditCommand) { e.exec(cmd) }

// ApplyPluginEdit moves active snippet stops across a plugin edit before it
// changes the buffer. It reports whether the buffer changed.
func (e *EditorPaneWidget) ApplyPluginEdit(cmd undo.EditCommand) bool {
	if batch, ok := cmd.(*undo.BatchCommand); ok {
		changed := false
		for _, child := range batch.Commands {
			if e.ApplyPluginEdit(child) {
				changed = true
			}
		}
		return changed
	}
	start, end, inserted, validSpan := snippetEditSpan(cmd, e.Buf)
	pendingRemap := e.pendingSnippetRemap && e.pendingSnippetBuf == e.Buf && !e.snippetReplacingRange
	if validSpan && !pendingRemap && e.snippetTop() != nil {
		e.remapCursorSelectionForSnippetEdit(start, end, inserted)
	}
	version := e.Buf.Version()
	e.transformSnippetsFor(cmd)
	cmd.Apply(e.Buf)
	return e.Buf.Version() != version
}

// MarkBufferDirty marks the editor buffer for a change notification.
func (e *EditorPaneWidget) MarkBufferDirty() {
	e.bufferDirty = true
}

func (e *EditorPaneWidget) undoSelectionPosition() *undo.EditPosition {
	if e.Selection == nil || !e.Selection.Active {
		return nil
	}
	return &undo.EditPosition{
		Cursor:    undo.CursorPos{Line: e.Cursor.Line, Col: e.Cursor.Col},
		Selection: *e.Selection,
	}
}

// EditKind is how the text reported by OnChange was changed.
type EditKind int

const (
	EditOther EditKind = iota
	EditTyped
	EditBackspace
)

func (e *EditorPaneWidget) FlushOnChange() {
	defer func() { e.Edit = EditOther }()
	if e.bufferDirty {
		e.SyncSnippets()
		e.bufferDirty = false
		e.resetWidthCache()
		e.bracketColorDirty = true
		e.bracketGen++
		if e.Highlighter != nil {
			e.Highlighter.SyncBuffer(e.Buf)
		}
		prevRemap := e.pendingSnippetRemap
		e.pendingSnippetRemap = e.pendingSnippetBuf == e.Buf && len(e.pendingSnippetStops) > 0
		if e.OnChange != nil {
			e.OnChange()
		}
		e.pendingSnippetRemap = prevRemap
	}
}

func (e *EditorPaneWidget) deleteSelection() {
	if e.Selection == nil || !e.Selection.Active {
		return
	}
	if e.Undo != nil {
		e.Undo.BreakGroup()
	}
	start, end := e.Selection.Range(e.Cursor.Line, e.Cursor.Col)
	cmd := &undo.DeleteSelectionCommand{
		StartLine: start.Line, StartCol: start.Col,
		EndLine: end.Line, EndCol: end.Col,
	}
	e.exec(cmd)
	e.Cursor.Line = start.Line
	e.Cursor.Col = start.Col
	e.Selection.Clear()
}

func (e *EditorPaneWidget) replaceSelection(cmds ...undo.EditCommand) {
	if e.Selection == nil || !e.Selection.Active {
		return
	}
	start, end := e.Selection.Range(e.Cursor.Line, e.Cursor.Col)
	all := make([]undo.EditCommand, 0, 1+len(cmds))
	all = append(all, &undo.DeleteSelectionCommand{
		StartLine: start.Line, StartCol: start.Col,
		EndLine: end.Line, EndCol: end.Col,
	})
	all = append(all, cmds...)
	if e.Undo != nil {
		e.Undo.BreakGroup()
	}
	e.exec(&undo.BatchCommand{Commands: all})
	if e.Undo != nil {
		e.Undo.ContinueGroup()
	}
	e.Cursor.Line = start.Line
	e.Cursor.Col = start.Col
	e.Selection.Clear()
}

func (e *EditorPaneWidget) startOrExtendSelection(shift bool) {
	if e.Selection == nil {
		return
	}
	if shift {
		if !e.Selection.Active {
			e.Selection.Start(e.Cursor.Line, e.Cursor.Col)
		}
	} else {
		e.Selection.Clear()
	}
}

func (e *EditorPaneWidget) pasteText(text string) {
	if e.isMultiActive() {
		e.multiPasteText(text)
		return
	}
	if e.Selection != nil && e.Selection.Active {
		e.deleteSelection()
	}
	e.Cursor.Line = e.Buf.ClampLine(e.Cursor.Line)
	lines := strings.Split(text, "\n")
	if len(lines) == 1 {
		e.exec(&undo.InsertStringCommand{Line: e.Cursor.Line, Col: e.Cursor.Col, Text: lines[0]})
		e.Cursor.Col += len([]rune(lines[0]))
	} else {
		currentLine := []rune(e.Buf.Lines[e.Cursor.Line])
		col := min(e.Cursor.Col, len(currentLine))
		suffix := string(currentLine[col:])
		e.exec(&undo.PasteCommand{
			Line:   e.Cursor.Line,
			Col:    col,
			Text:   text,
			Suffix: suffix,
		})
		e.Cursor.Line += len(lines) - 1
		e.Cursor.Col = len([]rune(lines[len(lines)-1]))
	}
	e.clampCursor()
	e.scrollViewport()
}

func (e *EditorPaneWidget) HandleEvent(ev tcell.Event) EventResult {
	if mev, ok := ev.(*tcell.EventMouse); ok {
		result := e.handleMouse(mev)
		e.SyncSnippets()
		return result
	}
	e.observeLinkInput(ev)
	if kev, ok := ev.(*tcell.EventKey); ok {
		result := e.handleKey(kev)
		e.SyncSnippets()
		return result
	}
	return EventIgnored
}

func (e *EditorPaneWidget) selectWord(line, col int) {
	if e.Selection == nil || line < 0 || line >= len(e.Buf.Lines) {
		return
	}
	runes := []rune(e.Buf.Lines[line])
	if len(runes) == 0 {
		return
	}
	if col >= len(runes) {
		col = len(runes) - 1
	}
	isWord := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
	}
	start, end := col, col
	if isWord(runes[col]) {
		for start > 0 && isWord(runes[start-1]) {
			start--
		}
		for end < len(runes)-1 && isWord(runes[end+1]) {
			end++
		}
	}
	end++
	e.Selection.Start(line, start)
	e.Cursor.Line = line
	e.Cursor.Col = end
}

func (e *EditorPaneWidget) selectLine(line int) {
	if e.Selection == nil {
		return
	}
	e.Selection.Start(line, 0)
	if line < len(e.Buf.Lines)-1 {
		e.Cursor.Line = line + 1
		e.Cursor.Col = 0
	} else {
		e.Cursor.Line = line
		e.Cursor.Col = len([]rune(e.Buf.Lines[line]))
	}
}

func (e *EditorPaneWidget) resolveTabSize() int {
	if e.TabSize > 0 {
		return e.TabSize
	}
	return 4
}

func (e *EditorPaneWidget) IndentUnit() string {
	if e.UseTabs {
		return "\t"
	}
	return strings.Repeat(" ", e.resolveTabSize())
}

func (e *EditorPaneWidget) dedentForCloser() {
	runes := []rune(e.Buf.Lines[e.Cursor.Line])
	col := min(e.Cursor.Col, len(runes))
	for i := range col {
		if runes[i] != ' ' && runes[i] != '\t' {
			return
		}
	}
	remove := leadingIndentWidth(e.Buf.Lines[e.Cursor.Line], e.resolveTabSize())
	if remove <= 0 || remove > col {
		return
	}
	e.exec(&undo.DeleteSelectionCommand{
		StartLine: e.Cursor.Line, StartCol: 0,
		EndLine: e.Cursor.Line, EndCol: remove,
	})
	e.Cursor.Col -= remove
	if e.Cursor.Col < 0 {
		e.Cursor.Col = 0
	}
}

func (e *EditorPaneWidget) clampCursor() {
	e.Cursor.Line = e.Buf.ClampLine(e.Cursor.Line)
	if e.Cursor.Col < 0 {
		e.Cursor.Col = 0
	}
}

func (e *EditorPaneWidget) diffHiddenRange(line int) (gapLine, end int, ok bool) {
	o := e.DiffOverlay
	if !o.hasHidden() {
		return 0, 0, false
	}
	i := sort.Search(len(o.Hidden), func(i int) bool { return o.Hidden[i].end >= line })
	if i < len(o.Hidden) && o.Hidden[i].start <= line {
		return o.Hidden[i].start - 1, o.Hidden[i].end, true
	}
	return 0, 0, false
}

func (e *EditorPaneWidget) clampCursorCol() {
	if lineLen := len([]rune(e.Buf.Lines[e.Cursor.Line])); e.Cursor.Col > lineLen {
		e.Cursor.Col = lineLen
	}
}

func (e *EditorPaneWidget) skipHiddenLineDown() {
	if _, end, ok := e.diffHiddenRange(e.Cursor.Line); ok {
		e.Cursor.Line = e.Buf.ClampLine(end + 1)
		e.clampCursorCol()
	}
	e.skipFoldDown()
}

func (e *EditorPaneWidget) skipHiddenLineUp() {
	if gapLine, _, ok := e.diffHiddenRange(e.Cursor.Line); ok {
		e.Cursor.Line = e.Buf.ClampLine(gapLine)
		e.clampCursorCol()
	}
	e.skipFoldUp()
}

func (e *EditorPaneWidget) skipFoldDown() {
	if e.Folds == nil {
		return
	}
	moved := false
	for r := e.Folds.ContainingFold(e.Cursor.Line); r != nil; r = e.Folds.ContainingFold(e.Cursor.Line) {
		if r.EndLine+1 >= len(e.Buf.Lines) {
			e.skipFoldUp()
			return
		}
		e.Cursor.Line = r.EndLine + 1
		moved = true
	}
	if moved {
		e.clampCursorCol()
	}
}

func (e *EditorPaneWidget) skipFoldUp() {
	if e.Folds == nil {
		return
	}
	moved := false
	for r := e.Folds.ContainingFold(e.Cursor.Line); r != nil; r = e.Folds.ContainingFold(e.Cursor.Line) {
		e.Cursor.Line = r.StartLine
		moved = true
	}
	if moved {
		e.clampCursorCol()
	}
}

func (e *EditorPaneWidget) EnsureCursorVisible() {
	e.skipHiddenLineDown()
	e.scrollViewport()
}

func (e *EditorPaneWidget) ExpandFoldContaining(line int) {
	if e.Folds != nil {
		if r := e.Folds.ContainingFold(line); r != nil {
			e.Folds.Expand(r.StartLine)
		}
	}
}

func (e *EditorPaneWidget) expandFoldAtCursor() {
	if e.Folds == nil {
		return
	}
	if e.Folds.IsCollapsed(e.Cursor.Line) {
		e.Folds.Expand(e.Cursor.Line)
	}
}

func (e *EditorPaneWidget) scrollViewport() {
	e.scrollViewportTo(e.Cursor.Line, e.Cursor.Col)
}

// cursorInViewport reports whether the caret is inside the visible text area,
// counting the inline previews before it that shift it sideways.
func (e *EditorPaneWidget) cursorInViewport() bool {
	l := e.layout()
	row, _ := l.rowOf(e.Cursor.Line, e.Cursor.Col)
	top := e.topRow(l)
	if row < top || row >= top+e.Viewport.Height {
		return false
	}
	if e.WordWrap || e.Viewport.Width <= 0 {
		return true
	}
	line := e.Buf.ClampLine(e.Cursor.Line)
	tabW := e.resolveTabSize()
	col := bufColToVisualCol(e.Buf.Lines[line], e.Cursor.Col, tabW) +
		ghostShiftBefore(e.previewsOnLine(line), e.Cursor.Col, tabW)
	leftCol := e.rowLeftCol(line)
	return col >= leftCol && col < leftCol+e.Viewport.Width
}

func (e *EditorPaneWidget) scrollViewportTo(line, col int) {
	e.scrollViewportToRange(line, col, col)
}

func (e *EditorPaneWidget) scrollViewportToRange(line, startCol, endCol int) {
	e.ExpandFoldContaining(line)
	l := e.layout()
	targetCol := endCol
	if endCol > startCol {
		targetCol = endCol - 1
	}
	curRow, _ := l.rowOf(line, targetCol)
	top := e.topRow(l)
	effHeight := e.Viewport.Height
	if !e.Embedded && !e.WordWrap && effHeight > 1 && e.Viewport.Width > 0 {
		tabW := e.resolveTabSize()
		if line >= 0 && line < len(e.Buf.Lines) {
			if bufColToVisualCol(e.Buf.Lines[line], len([]rune(e.Buf.Lines[line])), tabW)+e.previewsWidth(line) > e.Viewport.Width {
				if e.Viewport.LeftCol == 0 && e.maxWidthSeen <= e.Viewport.Width {
					effHeight--
				}
			}
		}
	}
	if curRow < top {
		e.setTopRow(l, curRow)
	}
	if curRow >= top+effHeight {
		e.setTopRow(l, curRow-effHeight+1)
	}
	e.scrollViewportColumns(line, startCol, endCol)
}

func (e *EditorPaneWidget) ShouldTrackCursorColumn() bool {
	return !e.Passive && !e.followingScroll && !e.WordWrap && e.Viewport.Width > 0 && e.cursorInViewport()
}

func (e *EditorPaneWidget) RevealCursorColumn() {
	left := e.Viewport.LeftCol
	e.scrollViewportColumns(e.Cursor.Line, e.Cursor.Col, e.Cursor.Col)
	if e.Viewport.LeftCol < left {
		e.clampLeftCol()
	}
}

func (e *EditorPaneWidget) scrollViewportColumns(line, startCol, endCol int) {
	if e.WordWrap {
		e.Viewport.LeftCol = 0
		return
	}
	line = e.Buf.ClampLine(line)
	if e.Viewport.Width <= 0 {
		e.hScrollPending = true
		return
	}
	// A fixed-offset row (collapsed diff label) is drawn at column 0 whatever
	// LeftCol is, so it never needs to scroll the viewport: keeping the offset
	// preserves the horizontal position of the rows around it.
	if e.DiffOverlay.kind(line) == diff.Collapsed {
		return
	}
	tabW := e.resolveTabSize()
	ghosts := e.previewsOnLine(line)
	visStart := bufColToVisualCol(e.Buf.Lines[line], startCol, tabW) + ghostShiftBefore(ghosts, startCol, tabW)
	visEnd := bufColToVisualCol(e.Buf.Lines[line], endCol, tabW) + ghostShiftBefore(ghosts, endCol, tabW)
	leftCol := e.rowLeftCol(line)
	if visEnd-leftCol >= e.Viewport.Width {
		e.Viewport.LeftCol = visEnd - e.Viewport.Width + 1
	}
	if visStart < e.Viewport.LeftCol {
		e.Viewport.LeftCol = visStart
	}
}

func (e *EditorPaneWidget) scrollUp(n int) {
	l := e.layout()
	e.setTopRow(l, e.topRow(l)-n)
}

func (e *EditorPaneWidget) scrollDown(n int) {
	l := e.layout()
	newTop := e.topRow(l) + n
	if total := l.total(); newTop >= total {
		newTop = total - 1
	}
	e.setTopRow(l, newTop)
}

// ScrollRows moves the cursor and viewport by delta screen rows. The cursor
// keeps its screen row unless a file edge stops it, so the view follows Vim's
// Ctrl+D rather than scrolling away from the caret.
func (e *EditorPaneWidget) ScrollRows(delta int) {
	l := e.layout()
	top := e.topRow(l)
	before, _ := l.rowOf(e.Cursor.Line, e.Cursor.Col)
	e.moveCursorRows(delta)
	after, _ := l.rowOf(e.Cursor.Line, e.Cursor.Col)
	top += after - before
	if maxTop := l.total() - e.Viewport.Height; maxTop >= 0 && top > maxTop {
		top = maxTop
	}
	e.setTopRow(l, top)
	e.scrollViewport()
}

func (e *EditorPaneWidget) SmartHome() {
	runes := []rune(e.Buf.Lines[e.Cursor.Line])
	firstNonSpace := 0
	for firstNonSpace < len(runes) && (runes[firstNonSpace] == ' ' || runes[firstNonSpace] == '\t') {
		firstNonSpace++
	}
	if e.Cursor.Col == firstNonSpace {
		e.Cursor.Col = 0
	} else {
		e.Cursor.Col = firstNonSpace
	}
	e.clampCursor()
	e.scrollViewport()
}
