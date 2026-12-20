package buffer

import "time"

type IndentInfo struct {
	UseTabs bool
	Size    int
}

func DetectIndent(lines []string) IndentInfo {
	tabs := 0
	spaces := 0
	diffs := make(map[int]int)
	limit := len(lines)
	if limit > 200 {
		limit = 200
	}
	prevIndent := 0
	for i := 0; i < limit; i++ {
		line := lines[i]
		if len(line) == 0 {
			continue
		}
		indent := 0
		isTabs := false
		for _, r := range line {
			if r == '\t' {
				isTabs = true
				indent++
			} else if r == ' ' {
				indent++
			} else {
				break
			}
		}
		if indent == 0 {
			prevIndent = 0
			continue
		}
		if isTabs {
			tabs++
		} else {
			spaces++
		}
		diff := indent - prevIndent
		if diff < 0 {
			diff = -diff
		}
		if diff > 0 && diff <= 8 {
			diffs[diff]++
		}
		prevIndent = indent
	}
	if tabs > spaces {
		return IndentInfo{UseTabs: true}
	}
	bestSize := 0
	bestCount := 0
	for size, count := range diffs {
		// Map order is random, so break a tie by size: the smaller step, which
		// also fits the larger one (2 and 4 -> 2), but never a one-space step
		// over a real one, as " * " doc comment lines make those.
		if count > bestCount || (count == bestCount && tieRank(size) < tieRank(bestSize)) {
			bestSize = size
			bestCount = count
		}
	}
	if bestSize == 0 {
		return IndentInfo{}
	}
	return IndentInfo{Size: bestSize}
}

func tieRank(size int) int {
	if size == 1 {
		return 9
	}
	return size
}

// Buffer represents a text buffer with line-based storage.
type Buffer struct {
	Lines                  []string
	Dirty                  bool
	InsertFinalNewline     bool
	ShowTrailingNewline    bool
	TrimTrailingWhitespace bool
	UTF8BOM                bool   // file signature, excluded from Lines
	LineEnding             string // "\n" (LF) or "\r\n" (CRLF); defaults to "\n"
	// savedLineEnding is LineEnding as last loaded or saved. Changing the line
	// ending is not on the undo stack, so undo alone cannot tell it apart.
	savedLineEnding string
	// ReadOnlyOnDisk must be checked before saving: SaveFile renames over the
	// target, which succeeds on a read-only file in a writable directory.
	ReadOnlyOnDisk bool

	// diskModTime and diskSize record the state of the file on disk the last
	// time we loaded or saved it, so we can detect external modifications
	// before overwriting. diskInfoSet is false for buffers never backed by a
	// file on disk (e.g. a new untitled buffer).
	diskModTime time.Time
	diskSize    int64
	diskInfoSet bool

	log changeLog
}

func (b *Buffer) ClampLine(line int) int {
	if line < 0 {
		return 0
	}
	if line >= len(b.Lines) {
		return len(b.Lines) - 1
	}
	return line
}

func (b *Buffer) ClampPosition(line, col int) (int, int) {
	line = b.ClampLine(line)
	return line, min(max(0, col), len([]rune(b.Lines[line])))
}

// InsertRune inserts a rune at the given line and column.
func (b *Buffer) InsertRune(line, col int, r rune) {
	if line < 0 || line >= len(b.Lines) {
		return
	}
	l := b.Lines[line]
	if col < 0 || col > len([]rune(l)) {
		return
	}
	runes := []rune(l)
	runes = append(runes[:col], append([]rune{r}, runes[col:]...)...)
	b.SetLine(line, string(runes))
	b.Dirty = true
}

// DeleteRune deletes a rune at the given line and column.
func (b *Buffer) DeleteRune(line, col int) {
	if line < 0 || line >= len(b.Lines) {
		return
	}
	l := b.Lines[line]
	runes := []rune(l)
	if col < 0 || col >= len(runes) {
		return
	}
	runes = append(runes[:col], runes[col+1:]...)
	b.SetLine(line, string(runes))
	b.Dirty = true
}

// InsertLine inserts a new line at the given index.
func (b *Buffer) InsertLine(idx int, text string) {
	if idx < 0 || idx > len(b.Lines) {
		return
	}
	b.Splice(idx, 0, text)
	b.Dirty = true
}

// DeleteLine deletes the line at the given index.
func (b *Buffer) DeleteLine(idx int) {
	if idx < 0 || idx >= len(b.Lines) {
		return
	}
	b.Splice(idx, 1)
	b.Dirty = true
}

// LineEndingChanged reports whether LineEnding differs from the file as last
// loaded or saved.
func (b *Buffer) LineEndingChanged() bool {
	return effectiveLineEnding(b.LineEnding) != effectiveLineEnding(b.savedLineEnding)
}

func effectiveLineEnding(eol string) string {
	if eol == "" {
		return "\n"
	}
	return eol
}
