package ui

import (
	"slices"
	"strconv"
	"strings"
)

// A saved draft occupies the optional diff3 section. Current and Incoming
// stay in their standard locations for other editors and Git merge tools.
const mergeDraftLabel = " ttt:edited-result"

func (c mergeConflict) currentEnd() int {
	if c.base >= 0 {
		return c.base
	}
	return c.separator
}

// When a base already exists, keep its original label and lines at the end
// of the draft section. Its size lets a draft contain the same delimiter.
func (c mergeConflict) draft(lines []string) (draft []string, originalBase []string, ok bool) {
	if c.base < 0 {
		return nil, nil, false
	}
	header := lines[c.base]
	width := gitMarkerWidth(header)
	label := header[width:]
	if label == mergeDraftLabel {
		return lines[c.base+1 : c.separator], nil, true
	}
	size, tagged := strings.CutPrefix(label, mergeDraftLabel+" base-lines=")
	n, err := strconv.Atoi(size)
	if !tagged || err != nil || n < 0 || n >= c.separator-c.base-1 {
		return nil, nil, false
	}
	at := c.separator - n - 1
	prefix := strings.Repeat("%", width)
	suffix, found := strings.CutPrefix(lines[at], prefix)
	if !found || (suffix != "" && suffix[0] != ' ') {
		return nil, nil, false
	}
	base := []string{header[:width] + suffix}
	return lines[c.base+1 : at], append(base, lines[at+1:c.separator]...), true
}

func (c mergeConflict) resultLines(lines []string) []string {
	if draft, _, ok := c.draft(lines); ok {
		return draft
	}
	return lines[c.start+1 : c.currentEnd()]
}

func (c mergeConflict) withDraft(lines, current, incoming, draft []string, width int) []string {
	marked := []string{lines[c.start]}
	marked = append(marked, current...)
	header := strings.Repeat("|", width) + mergeDraftLabel
	if c.base >= 0 {
		header += " base-lines=" + strconv.Itoa(c.separator-c.base-1)
	}
	marked = append(marked, header)
	marked = append(marked, draft...)
	if c.base >= 0 {
		marked = append(marked, strings.Repeat("%", width)+lines[c.base][width:])
		marked = append(marked, lines[c.base+1:c.separator]...)
	}
	marked = append(marked, lines[c.separator])
	marked = append(marked, incoming...)
	return append(marked, lines[c.end])
}

func (c mergeConflict) originalLines(lines []string) ([]string, bool) {
	_, base, ok := c.draft(lines)
	if !ok {
		return slices.Clone(lines[c.start : c.end+1]), false
	}
	original := slices.Clone(lines[c.start:c.base])
	original = append(original, base...)
	return append(original, lines[c.separator:c.end+1]...), true
}
