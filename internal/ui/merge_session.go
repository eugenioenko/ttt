package ui

import (
	"slices"
	"sort"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/scm"
)

type mergeChoice uint8

const (
	mergeIncoming mergeChoice = 1 << iota
	mergeCurrent
	mergeReverse
	mergeNeither
	mergeManual
)

type mergeRange struct {
	start, count int
	choice       mergeChoice
	custom       bool
	accepted     []string
}
type mergeBlock struct {
	mergeRange
	original []string
	sides    [2][]string
	anchors  [2]int
}

func (b mergeBlock) includesSide(side int) bool {
	return !b.custom && b.choice&(1<<side) != 0
}

type mergeSession struct {
	buf                  *buffer.Buffer
	version              uint64
	markerSize           int
	syntheticTrailingRow int
	blocks               []mergeBlock
	valid                bool
	labels               [2]string
}

// Input excerpts come from the materialized conflict. Other lines in the
// working copy may already include clean merges and unsaved edits.
func newMergeSession(buf *buffer.Buffer, inputs scm.ConflictInputs) (*mergeSession, [2][]string) {
	var panes [2][]string
	m := &mergeSession{buf: buf, version: buf.Version(), valid: true}
	m.markerSize = inputs.MarkerSize
	if m.markerSize <= 0 {
		m.markerSize = 7
	}
	conflicts, ok := gitConflicts(buf.Lines, m.markerSize)
	if !ok || !inputs.Current.Exists || !inputs.Incoming.Exists {
		return nil, panes
	}
	// SetText can expose a trailing editor row even for unterminated files.
	m.syntheticTrailingRow = -1
	last := len(buf.Lines) - 1
	if last > 0 && buf.Lines[last] == "" && buf.ShowTrailingNewline && !buf.InsertFinalNewline &&
		!strings.HasSuffix(inputs.Base.Content, "\n") && !strings.HasSuffix(inputs.Current.Content, "\n") &&
		!strings.HasSuffix(inputs.Incoming.Content, "\n") {
		m.syntheticTrailingRow = last
	}
	at := 0
	for _, c := range conflicts {
		i := c.start
		original, custom := c.originalLines(buf.Lines)
		b := mergeBlock{mergeRange: mergeRange{start: i, count: c.end - i + 1, custom: custom}, original: original}
		b.sides = [2][]string{slices.Clone(buf.Lines[c.separator+1 : c.end]), slices.Clone(buf.Lines[i+1 : c.currentEnd()])}
		for side := range panes {
			panes[side] = append(panes[side], buf.Lines[at:i]...)
			b.anchors[side] = len(panes[side])
			panes[side] = append(panes[side], b.sides[side]...)
			// An empty side needs a real gutter row to accept the deletion.
			if len(b.sides[side]) == 0 {
				panes[side] = append(panes[side], "")
			}
		}
		if len(m.blocks) == 0 {
			m.labels = [2]string{strings.TrimSpace(strings.TrimLeft(buf.Lines[c.end], ">")), strings.TrimSpace(strings.TrimLeft(buf.Lines[i], "<"))}
		}
		m.blocks = append(m.blocks, b)
		at = c.end + 1
	}
	for side := range panes {
		panes[side] = append(panes[side], buf.Lines[at:]...)
	}
	panes[0] = m.sourceLines(0, panes[0], inputs.Incoming.Content)
	panes[1] = m.sourceLines(1, panes[1], inputs.Current.Content)
	return m, panes
}

type deleteMergeTrailingRow struct {
	undo.DeleteLineCommand
	session *mergeSession
}

func (s *mergeSession) deleteTrailingRow() undo.EditCommand {
	return &deleteMergeTrailingRow{DeleteLineCommand: undo.DeleteLineCommand{Idx: s.syntheticTrailingRow}, session: s}
}

func (c *deleteMergeTrailingRow) Undo(buf *buffer.Buffer) {
	c.DeleteLineCommand.Undo(buf)
	c.session.sync()
	c.session.syntheticTrailingRow = c.Idx
}

func (m *mergeSession) moveTrailingRow(c buffer.Change) {
	if c.Start+c.Removed <= m.syntheticTrailingRow {
		m.syntheticTrailingRow += c.Added - c.Removed
	} else if c.Start <= m.syntheticTrailingRow {
		m.syntheticTrailingRow = -1
	}
}

func (m *mergeSession) sync() {
	if m.version == m.buf.Version() {
		return
	}
	if !m.buf.ChangesSince(m.version, func(c buffer.Change) {
		m.moveTrailingRow(c)
		for i := range m.blocks {
			b := &m.blocks[i]
			end := b.start + b.count
			switch {
			case c.Start+c.Removed <= b.start && c.Start < b.start:
				b.start += c.Added - c.Removed
			case c.Start >= end:
			case c.Start >= b.start && c.Start+c.Removed <= end:
				b.count += c.Added - c.Removed
				b.custom = true
			default:
				// An edit crossing a boundary has no unique owner. Preserve
				// the edited text and require reopening before another choice.
				m.valid = false
			}
		}
	}) {
		m.valid = false
	}
	m.version = m.buf.Version()
	if !m.valid {
		return
	}
	for i := range m.blocks {
		b := &m.blocks[i]
		if b.custom && b.choice != 0 {
			b.custom = !slices.Equal(m.buf.Lines[b.start:b.start+b.count], b.accepted)
		}
	}
}
func (m *mergeSession) remaining() int {
	m.sync()
	n := 0
	for _, b := range m.blocks {
		if b.choice == 0 || b.custom {
			n++
		}
	}
	return n
}
func (m *mergeSession) replacement(i int, choice mergeChoice) []string {
	b := m.blocks[i]
	switch choice {
	case 0:
		return slices.Clone(b.original)
	case mergeManual:
		lines := m.buf.Lines[b.start : b.start+b.count]
		if c, ok := gitConflictAt(lines, 0, m.markerSize); ok && c.end == len(lines)-1 {
			return slices.Clone(c.resultLines(lines))
		}
		return slices.Clone(lines)
	}
	var lines []string
	for k := range 2 {
		side := k
		if choice&mergeReverse != 0 {
			side = 1 - k
		}
		if choice&(1<<side) != 0 {
			lines = append(lines, b.sides[side]...)
		}
	}
	return lines
}

type mergeEdit struct {
	session            *mergeSession
	block              int
	before, after      mergeRange
	oldLines, newLines []string
}

func (c *mergeEdit) replace(buf *buffer.Buffer, remove int, lines []string, state mergeRange) {
	m := c.session
	m.sync()
	buf.Splice(state.start, remove, lines...)
	m.moveTrailingRow(buffer.Change{Start: state.start, Removed: remove, Added: len(lines)})
	buf.Dirty = true
	m.blocks[c.block].mergeRange = state
	for j := c.block + 1; j < len(m.blocks); j++ {
		m.blocks[j].start += len(lines) - remove
	}
	m.version = buf.Version()
}
func (c *mergeEdit) Apply(buf *buffer.Buffer) { c.replace(buf, len(c.oldLines), c.newLines, c.after) }
func (c *mergeEdit) Undo(buf *buffer.Buffer)  { c.replace(buf, len(c.newLines), c.oldLines, c.before) }

func (m *mergeSession) edit(i int, choice mergeChoice) undo.EditCommand {
	m.sync()
	if !m.valid || i < 0 || i >= len(m.blocks) {
		return nil
	}
	return m.replaceBlock(i, choice, m.fileBlockLines(m.blocks[i], m.replacement(i, choice)))
}

func (s *mergeSession) editAll(choice mergeChoice) (*undo.BatchCommand, bool) {
	linesFor := func(b mergeBlock) []string {
		switch choice {
		case mergeIncoming:
			return b.sides[0]
		case mergeCurrent:
			return b.sides[1]
		default:
			return b.original
		}
	}
	lineCount := len(s.buf.Lines)
	confirm := false
	for _, b := range s.blocks {
		lineCount += len(linesFor(b)) - b.count
		confirm = confirm || b.custom || b.choice == mergeManual
	}
	var edits []undo.EditCommand
	for i := len(s.blocks) - 1; i >= 0; i-- {
		b := s.blocks[i]
		lines := linesFor(b)
		if lineCount == 0 && i == len(s.blocks)-1 {
			lines = []string{""}
		}
		if b.choice == choice && !b.custom && slices.Equal(s.buf.Lines[b.start:b.start+b.count], lines) {
			continue
		}
		edits = append(edits, s.replaceBlock(i, choice, lines))
	}
	if len(edits) == 0 {
		return nil, false
	}
	return &undo.BatchCommand{Commands: edits}, confirm
}

func (m *mergeSession) replaceBlock(i int, choice mergeChoice, lines []string) undo.EditCommand {
	b := m.blocks[i]
	after := mergeRange{start: b.start, count: len(lines), choice: choice, accepted: lines}
	return &mergeEdit{session: m, block: i, before: b.mergeRange, after: after, oldLines: slices.Clone(m.buf.Lines[b.start : b.start+b.count]), newLines: lines}
}

func (m *mergeSession) fileBlockLines(b mergeBlock, lines []string) []string {
	if len(lines) == 0 && b.count == len(m.buf.Lines) {
		return []string{""}
	}
	return lines
}

func (g *EditorGroupWidget) mergeTextEdit(c mergeConflict, side int, replacement []string) undo.EditCommand {
	m := g.MergeEditor()
	if m == nil || m.session.buf != g.Editor.Buf {
		return nil
	}
	s := m.session
	s.sync()
	if !s.valid {
		return nil
	}
	for i, b := range s.blocks {
		if b.start != c.start || b.count != c.end-c.start+1 {
			continue
		}
		choice := [...]mergeChoice{mergeCurrent, mergeIncoming, mergeCurrent | mergeIncoming | mergeReverse}[side]
		if !slices.Equal(replacement, s.fileBlockLines(b, s.replacement(i, choice))) {
			choice = mergeManual
		}
		return s.replaceBlock(i, choice, s.fileBlockLines(b, replacement))
	}
	return nil
}

func (m *mergeSession) sourceBlock(side, line int) (int, bool) {
	i := sort.Search(len(m.blocks), func(i int) bool { return m.blocks[i].anchors[side] > line }) - 1
	return i, i >= 0 && line < m.blocks[i].anchors[side]+max(1, len(m.blocks[i].sides[side]))
}
