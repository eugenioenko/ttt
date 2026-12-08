package ui

import (
	"slices"
	"sort"
	"unsafe"

	"github.com/eugenioenko/ttt/internal/core/buffer"
	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/textwidth"
)

type editorRow struct {
	bookmarkWidth int
	bufLine       int
	startCol      int
	// nextCol is where the following wrapped row of the same line starts, or 0
	// on a line's last row: a word-wrapped row ends before the edge, so drawing
	// must stop there rather than fill the width.
	nextCol int
	phantom int
	// conflict marks a merge-conflict action row drawn above the conflict's
	// header line.
	conflict       bool
	bookmarkAction bool
}

func (r editorRow) isPhantom() bool { return r.phantom >= 0 || r.conflict }

var singleSegment = []int{0}

// rowLayout maps buffer lines to screen rows. Each visible buffer line owns a
// block of rows: the phantom rows anchored before it, then its wrap segments.
// Phantom rows anchored at len(lines) follow the last line.
type rowLayout struct {
	lines    []string
	wrap     bool
	words    bool
	width    int
	tabW     int
	visible  []int
	phantoms map[int]int
	// conflicts holds one action row per conflict, anchored above its header.
	conflicts map[int]mergeConflict
	// notes places an annotation overlay's note rows when folds hide lines.
	notes   map[int][]NoteRow
	labels  map[int]string
	deleted map[int][]diff.SideLine

	key    rowLayoutKey
	index  *rowIndex
	memo   []lineRowsMemo
	endRow int
}

// rowLayoutKey identifies what a cached layout was built from. The buffer
// version covers every edit; the line-slice identity catches a slice assigned
// to Lines without going through the buffer.
type rowLayoutKey struct {
	buf         *buffer.Buffer
	lines       *string
	n           int
	version     uint64
	overlay     *DiffOverlay
	visible     *int
	visN        int
	phantomGen  uint64
	conflictGen uint64
	wrap        bool
	words       bool
	width       int
	tabW        int
}

type lineRowsMemo struct {
	text string
	rows int
}

// rowBlockLines is the target number of entries per chunk of the row index.
const rowBlockLines = 64

// rowChunk covers a contiguous run of entries and holds the rows they take.
type rowChunk struct {
	start int
	count int
	rows  int
	// off caches the running rows of the chunk's own entries, off[0] == 0 and
	// off[count] == rows, so a lookup reads one chunk instead of measuring it.
	// It is dropped whenever the chunk is re-measured.
	off []int32
}

// rowIndex maps entries to screen rows without storing a prefix sum per entry.
// Runs of consecutive entries are grouped into chunks that hold their total
// rows, and a Fenwick tree over the chunk totals answers prefix and row-to-entry
// queries, so the index holds O(entries/rowBlockLines) state and an edit
// re-measures only the chunks it touches. Row counts come from the caller's
// rows function; a chunk a query reads keeps its own running offsets until it
// is re-measured.
type rowIndex struct {
	chunks []rowChunk
	tree   []int // Fenwick over chunk totals, 1-based
}

func newRowIndex(count int, rows func(int) int) *rowIndex {
	x := &rowIndex{}
	for start := 0; start < count; start += rowBlockLines {
		c := rowChunk{start: start, count: min(rowBlockLines, count-start)}
		c.rows = x.rangeRows(c.start, c.count, rows)
		x.chunks = append(x.chunks, c)
	}
	x.rebuild()
	return x
}

func (x *rowIndex) entries() int {
	if len(x.chunks) == 0 {
		return 0
	}
	c := x.chunks[len(x.chunks)-1]
	return c.start + c.count
}

func (x *rowIndex) rebuild() {
	n := len(x.chunks)
	x.tree = make([]int, n+1)
	for i := range n {
		x.tree[i+1] += x.chunks[i].rows
		if p := i + 1 + ((i + 1) & -(i + 1)); p <= n {
			x.tree[p] += x.tree[i+1]
		}
	}
}

func (x *rowIndex) add(k, delta int) {
	for i := k + 1; i < len(x.tree); i += i & -i {
		x.tree[i] += delta
	}
}

// chunkOf is the chunk holding entry i, or the last chunk when i is past it.
func (x *rowIndex) chunkOf(i int) int {
	lo, hi := 0, len(x.chunks)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if x.chunks[mid].start <= i {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return max(lo-1, 0)
}

// chunkPrefix is the rows of the chunks before k.
func (x *rowIndex) chunkPrefix(k int) int {
	rows := 0
	for i := k; i > 0; i -= i & -i {
		rows += x.tree[i]
	}
	return rows
}

func (x *rowIndex) rangeRows(start, count int, rows func(int) int) int {
	total := 0
	for e := start; e < start+count; e++ {
		total += rows(e)
	}
	return total
}

func (x *rowIndex) total() int { return x.chunkPrefix(len(x.chunks)) }

// offsets is the chunk's running rows, built on first use after a measure.
func (x *rowIndex) offsets(k int, rows func(int) int) []int32 {
	c := &x.chunks[k]
	if c.off != nil {
		return c.off
	}
	c.off = make([]int32, c.count+1)
	for j := 0; j < c.count; j++ {
		c.off[j+1] = c.off[j] + int32(rows(c.start+j))
	}
	return c.off
}

// prefix is the rows of the entries before i.
func (x *rowIndex) prefix(i int, rows func(int) int) int {
	if i <= 0 || len(x.chunks) == 0 {
		return 0
	}
	if i >= x.entries() {
		return x.total()
	}
	k := x.chunkOf(i)
	off := x.offsets(k, rows)
	return x.chunkPrefix(k) + int(off[i-x.chunks[k].start])
}

// find is the entry holding row abs and the rows into it abs falls, or false
// when abs is past the last entry.
func (x *rowIndex) find(abs int, rows func(int) int) (int, int, bool) {
	bit := 1
	for bit*2 <= len(x.chunks) {
		bit *= 2
	}
	pos, rem := 0, abs
	for ; bit > 0; bit >>= 1 {
		if next := pos + bit; next <= len(x.chunks) && x.tree[next] <= rem {
			pos = next
			rem -= x.tree[next]
		}
	}
	if pos >= len(x.chunks) {
		return 0, 0, false
	}
	c := x.chunks[pos]
	off := x.offsets(pos, rows)
	e := sort.Search(c.count, func(j int) bool { return int(off[j+1]) > rem })
	if e >= c.count {
		return 0, 0, false
	}
	return c.start + e, rem - int(off[e]), true
}

// refresh re-measures the chunks the edited entries at [lo, hi) belong to. The
// chunk ending at lo shrinks when the entries there are removed, and a splice
// can leave the chunk that held the end of the edit starting at hi.
func (x *rowIndex) refresh(lo, hi int, rows func(int) int) {
	if len(x.chunks) == 0 {
		return
	}
	first := x.chunkOf(max(lo-1, 0))
	last := first
	for ; last < len(x.chunks) && x.chunks[last].start <= hi; last++ {
	}
	grown := false
	for k := first; k < last; k++ {
		if x.chunks[k].count > 2*rowBlockLines {
			grown = true
			break
		}
	}
	if grown {
		x.rechunk(first, last, rows)
		return
	}
	for k := first; k < last; k++ {
		x.measure(k, rows)
	}
}

func (x *rowIndex) measure(k int, rows func(int) int) {
	c := &x.chunks[k]
	total := x.rangeRows(c.start, c.count, rows)
	if total != c.rows {
		x.add(k, total-c.rows)
		c.rows = total
	}
	c.off = nil
}

// rechunk re-measures the chunks in [first, last) and splits the ones that grew
// past twice the block size.
func (x *rowIndex) rechunk(first, last int, rows func(int) int) {
	out := make([]rowChunk, 0, len(x.chunks)+2)
	start := 0
	for k, c := range x.chunks {
		if k >= first && k < last {
			c.off = nil
			if c.count > 2*rowBlockLines {
				for c.count > 0 {
					size := min(c.count, rowBlockLines)
					out = append(out, rowChunk{start: start, count: size, rows: x.rangeRows(start, size, rows)})
					start += size
					c.count -= size
				}
				continue
			}
		}
		c.start = start
		start += c.count
		if k >= first && k < last {
			c.rows = x.rangeRows(c.start, c.count, rows)
		}
		out = append(out, c)
	}
	x.chunks = out
	x.rebuild()
}

// splice records the removal of the entries at [at, at+removed) and the
// insertion of added entries there. Chunks after the splice keep their entries,
// so only the chunks it touches lose their totals: they are left for refresh,
// which must run before the index is queried again.
func (x *rowIndex) splice(at, removed, added int) {
	if len(x.chunks) == 0 {
		if added > 0 {
			x.chunks = []rowChunk{{count: added}}
			x.rebuild()
		}
		return
	}
	old := x.chunks
	kept := old[:0]
	start := 0
	j := x.chunkOf(at)
	removedEnd := at + removed
	for k := range old {
		c := old[k]
		if k >= j && c.start < removedEnd {
			c.count -= min(removedEnd, c.start+c.count) - max(c.start, at)
		}
		if k == j {
			c.count += added
		}
		if c.count <= 0 {
			continue
		}
		c.start = start
		start += c.count
		kept = append(kept, c)
	}
	x.chunks = kept
	x.rebuild()
}

func (e *EditorPaneWidget) rowLayout(width int) *rowLayout {
	if width < 1 {
		width = 1
	}
	e.syncDiffOverlay()
	n := len(e.Buf.Lines)
	var visible []int
	folds, hidden := e.hasFolds(), e.DiffOverlay.hasHidden()
	switch {
	case folds && hidden:
		for _, line := range e.Folds.VisibleLines(n) {
			if !e.DiffOverlay.hidden(line) {
				visible = append(visible, line)
			}
		}
		if visible == nil {
			visible = []int{}
		}
	case folds:
		visible = e.Folds.VisibleLines(n)
	case hidden:
		visible = e.DiffOverlay.visibleLines(n)
	}
	// Read conflicts before the key: detecting them can bump conflictGen.
	conflicts := e.conflictBlocks()
	key := rowLayoutKey{
		buf:         e.Buf,
		lines:       unsafe.SliceData(e.Buf.Lines),
		n:           n,
		version:     e.Buf.Version(),
		overlay:     e.DiffOverlay,
		visible:     unsafe.SliceData(visible),
		visN:        len(visible),
		phantomGen:  e.phantomGen,
		conflictGen: e.conflictGen,
		wrap:        e.WordWrap,
		tabW:        e.resolveTabSize(),
	}
	if e.WordWrap {
		key.width = width
		key.words = e.WrapWords
	}
	for _, c := range e.layoutCache {
		if c != nil && c.key == key {
			return c
		}
	}
	for _, c := range e.layoutCache {
		if c != nil && c.advance(key, e.Buf) {
			return c
		}
	}
	l := &rowLayout{
		lines:   e.Buf.Lines,
		wrap:    e.WordWrap,
		words:   key.words,
		width:   width,
		tabW:    key.tabW,
		visible: visible,
		key:     key,
	}
	if len(e.phantoms) > 0 {
		l.phantoms = e.phantoms
	}
	l.conflicts = conflicts
	if o := e.DiffOverlay; o != nil && o.annotate && visible != nil && len(o.Notes) > 0 {
		l.phantoms, l.notes = foldedNotes(o.Notes, visible, n)
	}
	if e.DiffOverlay != nil {
		l.labels = e.DiffOverlay.Labels
		l.deleted = e.DiffOverlay.Deleted
	}
	slot := 0
	for i, c := range e.layoutCache {
		if c == nil {
			slot = i
			break
		}
		if c.key.wrap == key.wrap && c.key.words == key.words && c.key.width == key.width && c.key.tabW == key.tabW {
			l.memo = c.memo
			slot = i
			break
		}
		if i == len(e.layoutCache)-1 {
			slot = e.layoutNext
			e.layoutNext = (e.layoutNext + 1) % len(e.layoutCache)
		}
	}
	e.layoutCache[slot] = l
	return l
}

func (e *EditorPaneWidget) setPhantoms(p map[int]int) {
	e.phantoms = p
	e.phantomGen++
}

// lineRows is how many rows a wrapped line takes, reusing the count from the
// previous layout when the line's text is unchanged; a line shifted by an
// insert or delete is found at its old index offset by the line delta.
func (l *rowLayout) lineRows(line int, prev []lineRowsMemo, delta int) int {
	text := l.lines[line]
	for _, i := range [2]int{line, line - delta} {
		if i >= 0 && i < len(prev) && prev[i].rows > 0 && len(prev[i].text) == len(text) && unsafe.StringData(prev[i].text) == unsafe.StringData(text) {
			l.memo[line] = prev[i]
			return prev[i].rows
		}
	}
	rows := wrapLineVisualRows(text, l.width, l.tabW, l.words)
	l.memo[line] = lineRowsMemo{text: text, rows: rows}
	return rows
}

// rowsOf is the rows a line's block takes, text plus phantom rows.
func (l *rowLayout) rowsOf(line int, prev []lineRowsMemo, delta int) int {
	rows := l.phantomRows(line)
	if l.wrap && !l.hasLabel(line) {
		return rows + l.lineRows(line, prev, delta)
	}
	return rows + 1
}

// entryRows is the index's measure for entry i. Only layouts without a visible
// list are advanced, and there an entry is a buffer line; a folded layout is
// measured once and rebuilt instead.
func (l *rowLayout) entryRows(i int) int { return l.rowsOf(l.visLine(i), l.memo, 0) }

// ensure builds the entry-to-row index once per layout.
func (l *rowLayout) ensure() {
	if l.index != nil {
		return
	}
	prev := l.memo
	if l.wrap {
		l.memo = make([]lineRowsMemo, l.n())
	}
	delta := l.n() - len(prev)
	l.index = newRowIndex(l.visibleCount(), func(i int) int {
		return l.rowsOf(l.visLine(i), prev, delta)
	})
	l.endRow = l.index.total() + l.phantomRows(l.n())
}

func (e *EditorPaneWidget) layout() *rowLayout {
	return e.rowLayout(e.Viewport.Width)
}

func (l *rowLayout) n() int { return len(l.lines) }

func (l *rowLayout) identity() bool { return !l.wrap && l.phantoms == nil && l.conflicts == nil }

func sameInputs(a, b rowLayoutKey) bool {
	a.lines, a.n, a.version = nil, 0, 0
	b.lines, b.n, b.version = nil, 0, 0
	return a == b
}

// advance brings an ensured layout up to date with the buffer edits made
// since it was built, re-measuring only the edited lines. It reports false
// when the edits cannot be replayed and the layout must be rebuilt. Non-buffer
// rows move with edits only through a diff overlay, which shifts their anchors
// as it replays the same edits; without one a layout with any is rebuilt.
func (l *rowLayout) advance(key rowLayoutKey, buf *buffer.Buffer) bool {
	if l.index == nil || l.visible != nil || (l.phantoms != nil && key.overlay == nil) || l.conflicts != nil || key.visible != nil || key.version <= l.key.version || !sameInputs(l.key, key) {
		return false
	}
	n := len(l.lines)
	lo, hi := n, 0
	ok := true
	replayed := buf.ChangesSince(l.key.version, func(c buffer.Change) {
		if !ok {
			return
		}
		if c.Start < 0 || c.Start+c.Removed > n {
			ok = false
			return
		}
		lo, hi = spliceRange(lo, hi, c)
		if c.Added != c.Removed {
			l.index.splice(c.Start, c.Removed, c.Added)
			if l.wrap {
				l.memo = slices.Replace(l.memo, c.Start, c.Start+c.Removed, make([]lineRowsMemo, c.Added)...)
			}
		}
		n += c.Added - c.Removed
	})
	if !replayed || !ok || n != len(buf.Lines) {
		l.index, l.memo = nil, nil
		return false
	}
	l.lines = buf.Lines
	l.key = key
	l.restart(lo, min(hi, n))
	return true
}

// spliceRange grows the edited range [lo, hi) of earlier changes to cover c,
// moving it to the line numbers after c. A deletion dirties the line that
// takes the removed lines' place, whose row count is no longer known.
func spliceRange(lo, hi int, c buffer.Change) (int, int) {
	end := c.Start + max(c.Added, 1)
	if lo >= hi {
		return c.Start, end
	}
	move := func(p int) int {
		switch {
		case p <= c.Start:
			return p
		case p >= c.Start+c.Removed:
			return p + c.Added - c.Removed
		}
		return c.Start + c.Added
	}
	return min(move(lo), c.Start), max(move(hi), end)
}

// restart re-measures the lines in [lo, hi) after their rows changed.
func (l *rowLayout) restart(lo, hi int) {
	n := l.n()
	hi = min(hi, n)
	lo = min(lo, hi)
	l.index.refresh(lo, hi, l.entryRows)
	l.endRow = l.index.total() + l.phantomRows(n)
}

// hasLabel reports a gap line, which shows its label on a single row.
func (l *rowLayout) hasLabel(line int) bool {
	_, ok := l.labels[line]
	return ok
}

// textRows is how many rows a buffer line's text wraps into, phantoms aside.
func (l *rowLayout) textRows(line int) int {
	if !l.wrap || line < 0 || line >= l.n() || l.hasLabel(line) {
		return 1
	}
	l.ensure()
	if line < len(l.memo) && l.memo[line].rows > 0 {
		return l.memo[line].rows
	}
	return len(l.segments(line))
}

func (l *rowLayout) segments(line int) []int {
	if l.hasLabel(line) {
		return singleSegment
	}
	if l.wrap && line >= 0 && line < l.n() {
		return wrapLineSegments(l.lines[line], l.width, l.tabW, l.words)
	}
	return singleSegment
}

// phantomSegments is where each wrapped row of the k-th phantom row anchored
// at line starts: deleted lines wrap like buffer lines, fillers never do.
func (l *rowLayout) phantomSegments(line, k int) []int {
	block := l.deleted[line]
	if !l.wrap || k >= len(block) {
		return singleSegment
	}
	return wrapLineSegments(block[k].Text, l.width, l.tabW, l.words)
}

// conflictRows is 1 for a line that opens a merge conflict, which draws an
// action row above its marker.
func (l *rowLayout) conflictRows(line int) int {
	if _, ok := l.conflicts[line]; ok {
		return 1
	}
	return 0
}

func (l *rowLayout) phantomRows(line int) int {
	n := l.phantoms[line]
	rows := l.conflictRows(line)
	if !l.wrap || n == 0 {
		return rows + n
	}
	for k := 0; k < n; k++ {
		rows += len(l.phantomSegments(line, k))
	}
	return rows
}

func (l *rowLayout) phantomAt(line, offset int) (editorRow, bool) {
	if l.conflictRows(line) > 0 {
		if offset == 0 {
			return editorRow{bufLine: line, phantom: -1, conflict: true}, true
		}
		offset--
	}
	for k := 0; k < l.phantoms[line]; k++ {
		segs := l.phantomSegments(line, k)
		if offset < len(segs) {
			return editorRow{bufLine: line, startCol: segs[offset], nextCol: nextSegment(segs, offset), phantom: k}, true
		}
		offset -= len(segs)
	}
	return editorRow{}, false
}

func (l *rowLayout) blockRows(line int) int {
	rows := l.phantomRows(line)
	if line < l.n() {
		rows += len(l.segments(line))
	}
	return rows
}

func (l *rowLayout) visibleCount() int {
	if l.visible == nil {
		return l.n()
	}
	return len(l.visible)
}

func (l *rowLayout) visIndex(line int) int {
	if l.visible == nil {
		return line
	}
	if line >= l.n() {
		return len(l.visible) + line - l.n()
	}
	i := sort.SearchInts(l.visible, line)
	if i < len(l.visible) && l.visible[i] == line {
		return i
	}
	if i > 0 {
		return i - 1
	}
	return 0
}

func (l *rowLayout) visLine(i int) int {
	if l.visible == nil {
		return i
	}
	if i < len(l.visible) {
		return l.visible[i]
	}
	return l.n() + i - len(l.visible)
}

func (l *rowLayout) visibleLine(line int) int {
	if l.visible != nil && line < l.n() && len(l.visible) > 0 {
		return l.visible[l.visIndex(line)]
	}
	return line
}

func (l *rowLayout) startRow(line int) int {
	if l.identity() {
		return l.visIndex(line)
	}
	if line > l.n() {
		return l.startRow(l.n()) + l.phantomRows(l.n()) + line - l.n() - 1
	}
	l.ensure()
	return l.index.prefix(min(l.visIndex(line), l.visibleCount()), l.entryRows)
}

func (l *rowLayout) total() int {
	if l.identity() {
		return l.visibleCount()
	}
	l.ensure()
	return l.endRow
}

func (l *rowLayout) rowOf(line, col int) (row, screenCol int) {
	line = l.visibleLine(line)
	if line >= l.n() {
		return l.total(), 0
	}
	row = l.startRow(line) + l.phantomRows(line)
	if !l.wrap {
		return row, 0
	}
	runes := []rune(l.lines[line])
	segs := l.segments(line)
	segIdx := 0
	for i := len(segs) - 1; i >= 0; i-- {
		if col >= segs[i] {
			segIdx = i
			break
		}
	}
	for i := segs[segIdx]; i < col && i < len(runes); i++ {
		if runes[i] == '\t' {
			screenCol = ((screenCol / l.tabW) + 1) * l.tabW
		} else {
			screenCol += textwidth.Rune(runes[i])
		}
	}
	return row + segIdx, screenCol
}

func (l *rowLayout) lastVisibleLine() int {
	if l.visibleCount() == 0 {
		return 0
	}
	return l.visLine(l.visibleCount() - 1)
}

func (l *rowLayout) rowToTop(abs int) (line, offset int) {
	if abs <= 0 || l.n() == 0 {
		return 0, 0
	}
	if l.identity() {
		if abs >= l.visibleCount() {
			abs = l.visibleCount() - 1
		}
		return l.visLine(abs), 0
	}
	l.ensure()
	if i, off, ok := l.index.find(abs, l.entryRows); ok {
		return l.visLine(i), off
	}
	last := l.lastVisibleLine()
	if abs < l.index.total()+l.phantomRows(l.n()) {
		return last, abs - l.startRow(last)
	}
	return last, 0
}

func (l *rowLayout) maxOffset(line int) int {
	rows := l.blockRows(line)
	if line == l.lastVisibleLine() {
		rows += l.phantomRows(l.n())
	}
	return rows
}

func (l *rowLayout) rows(topLine, offset, h int) []editorRow {
	return l.appendRows(make([]editorRow, 0, h), topLine, offset, h)
}

func (l *rowLayout) appendRows(out []editorRow, topLine, offset, h int) []editorRow {
	if h <= 0 {
		return out
	}
	if topLine < 0 {
		topLine = 0
	}
	if offset < 0 || offset >= l.maxOffset(topLine) {
		offset = 0
	}
	skip := offset
	emit := func(r editorRow) bool {
		if skip > 0 {
			skip--
			return false
		}
		out = append(out, r)
		return len(out) >= h
	}
	emitBlock := func(line int) bool {
		if l.conflictRows(line) > 0 && emit(editorRow{bufLine: line, phantom: -1, conflict: true}) {
			return true
		}
		for k := 0; k < l.phantoms[line]; k++ {
			segs := l.phantomSegments(line, k)
			for i, seg := range segs {
				if emit(editorRow{bufLine: line, startCol: seg, nextCol: nextSegment(segs, i), phantom: k}) {
					return true
				}
			}
		}
		if line >= l.n() {
			return false
		}
		segs := l.segments(line)
		for i, seg := range segs {
			if emit(editorRow{bufLine: line, startCol: seg, nextCol: nextSegment(segs, i), phantom: -1}) {
				return true
			}
		}
		return false
	}
	for i := l.visIndex(topLine); i < l.visibleCount(); i++ {
		if emitBlock(l.visLine(i)) {
			return out
		}
	}
	if emitBlock(l.n()) {
		return out
	}
	past := l.n()
	if topLine > past {
		past = topLine
	}
	for len(out) < h {
		out = append(out, editorRow{bufLine: past, phantom: -1})
		past++
	}
	return out
}

func (l *rowLayout) rowInBlock(line, offset int) editorRow {
	ph := l.phantomRows(line)
	if offset < ph {
		r, _ := l.phantomAt(line, offset)
		return r
	}
	segs := l.segments(line)
	idx := offset - ph
	if idx >= len(segs) {
		if line == l.lastVisibleLine() {
			if r, ok := l.phantomAt(l.n(), idx-len(segs)); ok {
				return r
			}
		}
		idx = len(segs) - 1
	}
	return editorRow{bufLine: line, startCol: segs[idx], nextCol: nextSegment(segs, idx), phantom: -1}
}

func nextSegment(segs []int, i int) int {
	if i+1 < len(segs) {
		return segs[i+1]
	}
	return 0
}

func (e *EditorPaneWidget) topOffset() int {
	if e.topOffsetLine != e.Viewport.TopLine {
		return 0
	}
	return e.topRowOffset
}

func (e *EditorPaneWidget) setTopRow(l *rowLayout, abs int) {
	if abs < 0 {
		abs = 0
	}
	e.Viewport.TopLine, e.topRowOffset = l.rowToTop(abs)
	e.topOffsetLine = e.Viewport.TopLine
}

func (e *EditorPaneWidget) topRow(l *rowLayout) int {
	return l.startRow(e.Viewport.TopLine) + e.topOffset()
}

func (e *EditorPaneWidget) rowAt(y int) editorRow {
	if y >= 0 && y < len(e.rowMap) && e.rowMapTop == e.Viewport.TopLine && e.rowMapOffset == e.topOffset() {
		return e.rowMap[y]
	}
	l := e.layout()
	if l.identity() && l.visible == nil {
		return editorRow{bufLine: e.Viewport.TopLine + y, phantom: -1}
	}
	abs := e.topRow(l) + y
	if abs < 0 {
		abs = 0
	}
	if abs >= l.total() {
		return editorRow{bufLine: l.n() + abs - l.total(), phantom: -1}
	}
	line, off := l.rowToTop(abs)
	return l.rowInBlock(line, off)
}

// foldedNotes moves each note to the next visible line after the line it
// belongs to, so a folded line keeps its note below the fold, and drops the
// notes of hidden lines. It returns the phantom counts and note rows by
// anchor.
func foldedNotes(notes map[int][]NoteRow, visible []int, n int) (map[int]int, map[int][]NoteRow) {
	phantoms := map[int]int{}
	placed := map[int][]NoteRow{}
	for anchor, rows := range notes {
		i, ok := slices.BinarySearch(visible, anchor-1)
		if !ok {
			continue
		}
		next := n
		if i+1 < len(visible) {
			next = visible[i+1]
		}
		phantoms[next] = len(rows)
		placed[next] = rows
	}
	if len(phantoms) == 0 {
		return nil, placed
	}
	return phantoms, placed
}
