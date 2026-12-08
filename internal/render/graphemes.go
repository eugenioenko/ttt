package render

import (
	"unicode/utf8"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
)

// joinGraphemes moves each cell that continues the grapheme of the cell before
// it into that cell and leaves a blank in its column. Surfaces lay text out one
// rune per cell, but the terminal joins a combining mark or, on a clustering
// terminal, a spacing vowel sign to the character before it no matter where the
// cursor is, so drawing it in its own cell shifts the rest of the row.
func joinGraphemes(row []term.Cell) {
	cluster := textwidth.CurrentMode() != textwidth.PerCharacter
	anchor := -1
	for x := range row {
		c := &row[x]
		if c.Ch < 0x300 && c.Text == "" {
			anchor = x
			if c.Ch == 0 {
				anchor = -1
			}
			continue
		}
		if anchor >= 0 && row[anchor].Direct == c.Direct && textwidth.MayJoin(lastRune(row[anchor]), c.Ch) {
			prev, next := cellText(row[anchor]), cellText(*c)
			if textwidth.JoinsCell(prev, next) {
				row[anchor].Text = prev + next
				c.Ch, c.Text = ' ', ""
				continue
			}
		}
		anchor = x
		if cluster && textwidth.StartsWithSpacingMark(cellText(*c)) {
			c.Text = " " + cellText(*c)
			c.Ch = ' '
		}
	}
}

func cellText(c term.Cell) string {
	if c.Text != "" {
		return c.Text
	}
	return string(c.Ch)
}

func lastRune(c term.Cell) rune {
	if c.Text == "" {
		return c.Ch
	}
	r, _ := utf8.DecodeLastRuneInString(c.Text)
	return r
}
