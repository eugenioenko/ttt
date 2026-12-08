package textwidth

import (
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
)

// Mode is how the terminal advances the cursor over a grapheme cluster such as
// a consonant and its vowel sign. Terminals disagree, so with
// appearance.detectGraphemeWidth it is measured at startup.
type Mode int32

const (
	// Off keeps the layout that does not depend on the terminal: per-rune
	// surfaces draw one rune per cell and grapheme surfaces one grapheme.
	Off Mode = iota
	// PerCharacter terminals advance by each character's own width.
	PerCharacter
	// Clusters terminals draw a whole grapheme cluster in the columns of its
	// first character, including a conjunct joined by a virama.
	Clusters
	// ClustersWithoutConjuncts terminals cluster, but start a new cluster at a
	// consonant that follows a virama.
	ClustersWithoutConjuncts
)

var mode atomic.Int32

func SetMode(m Mode) {
	mode.Store(int32(m))
}

func CurrentMode() Mode {
	return Mode(mode.Load())
}

func (m Mode) String() string {
	switch m {
	case PerCharacter:
		return "per character"
	case Clusters:
		return "clusters"
	case ClustersWithoutConjuncts:
		return "clusters without conjuncts"
	}
	return "off"
}

// CellIterator yields the cells a grapheme surface draws: whole graphemes,
// split where the measured terminal starts a new cell inside one.
type CellIterator struct {
	graphemes displaywidth.Graphemes[string]
	rest      string
	value     string
	width     int
	mode      Mode
}

func (c *CellIterator) Next() bool {
	if c.rest == "" {
		if !c.graphemes.Next() {
			return false
		}
		c.value, c.width = c.graphemes.Value(), c.graphemes.Width()
		if c.mode == Off || c.mode == Clusters {
			return true
		}
		c.rest = c.value
	}
	end := conjunctPieceEnd(c.rest)
	if c.mode == PerCharacter {
		end = spacingPieceEnd(c.rest)
	}
	if end == len(c.rest) && len(c.rest) == len(c.graphemes.Value()) {
		c.rest = ""
		return true
	}
	c.value, c.rest = c.rest[:end], c.rest[end:]
	c.width = options.String(c.value)
	return true
}

func (c *CellIterator) Value() string {
	return c.value
}

func (c *CellIterator) Width() int {
	return c.width
}

// MayJoin is a cheap filter for JoinsCell: whether a cell starting with next can
// belong to the grapheme of a cell ending with prev.
func MayJoin(prev, next rune) bool {
	if next < 0x300 {
		return false
	}
	if CurrentMode() == PerCharacter {
		return options.Rune(next) == 0
	}
	return unicode.In(next, unicode.Mn, unicode.Mc, unicode.Me, unicode.Cf) ||
		(next >= 0x1F3FB && next <= 0x1F3FF) ||
		unicode.Is(unicode.Mn, prev) || prev == '‍'
}

// JoinsCell reports whether the text of a cell must be drawn inside the cell
// before it. The terminal attaches such text to the previous character wherever
// the cursor is: zero-width runes on every terminal, and on a clustering
// terminal every rune that continues the grapheme. The join must not change
// the width of the cell it joins.
func JoinsCell(prev, next string) bool {
	joined := prev + next
	if options.String(joined) != options.String(prev) {
		return false
	}
	switch CurrentMode() {
	case Off:
		return false
	case PerCharacter:
		return options.String(next) == 0
	case ClustersWithoutConjuncts:
		last, _ := utf8.DecodeLastRuneInString(prev)
		first, _ := utf8.DecodeRuneInString(next)
		if isVirama(last) && unicode.IsLetter(first) {
			return false
		}
	}
	g := options.StringGraphemes(joined)
	return g.Next() && len(g.Value()) == len(joined)
}

// StartsWithSpacingMark reports whether s begins with a spacing combining mark,
// which a clustering terminal draws with no width when it has nothing to join.
func StartsWithSpacingMark(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.Is(unicode.Mc, r)
}

// spacingPieceEnd ends the first piece of a grapheme at the next character a
// per-character terminal advances for. Hangul vowel and final jamo have no
// width of their own there, and terminals draw a regional indicator pair as
// one flag even without clustering.
func spacingPieceEnd(s string) int {
	first, end := utf8.DecodeRuneInString(s)
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		if options.Rune(r) != 0 && !isConjoiningJamo(r) && !(isRegionalIndicator(first) && isRegionalIndicator(r)) {
			break
		}
		end += size
	}
	return end
}

// conjunctPieceEnd ends the first piece of a grapheme at a consonant that
// follows a virama.
func conjunctPieceEnd(s string) int {
	prev, end := utf8.DecodeRuneInString(s)
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		if isVirama(prev) && unicode.IsLetter(r) {
			break
		}
		prev = r
		end += size
	}
	return end
}

// isVirama reports the Indic_Conjunct_Break=Linker viramas that join conjuncts.
func isVirama(r rune) bool {
	switch r {
	case 0x094D, 0x09CD, 0x0ACD, 0x0B4D, 0x0C4D, 0x0D4D:
		return true
	}
	return false
}

func isConjoiningJamo(r rune) bool {
	return (r >= 0x1160 && r <= 0x11FF) || (r >= 0xD7B0 && r <= 0xD7FF)
}

func isRegionalIndicator(r rune) bool {
	return r >= 0x1F1E6 && r <= 0x1F1FF
}
