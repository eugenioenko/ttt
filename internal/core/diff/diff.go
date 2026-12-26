package diff

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

const cancellationCheckInterval = 1024

type LineKind int

const (
	Blank LineKind = iota
	Context
	Added
	Deleted
	Collapsed
)

type SideLine struct {
	Num  int
	Text string
	Kind LineKind
}

type DiffLine struct {
	Left  SideLine
	Right SideLine
}

type Hunk struct {
	Header string
	Lines  []DiffLine
}

type FileDiff struct {
	Hunks []Hunk
}

func (f *FileDiff) AllLines() []DiffLine {
	var lines []DiffLine
	for i, h := range f.Hunks {
		if i > 0 {
			lines = append(lines, DiffLine{
				Left:  SideLine{Kind: Blank, Text: h.Header},
				Right: SideLine{Kind: Blank, Text: h.Header},
			})
		}
		lines = append(lines, h.Lines...)
	}
	return lines
}

func (f *FileDiff) Stats() (added, deleted int) {
	for _, h := range f.Hunks {
		for _, line := range h.Lines {
			if line.Left.Kind == Deleted {
				deleted++
			}
			if line.Right.Kind == Added {
				added++
			}
		}
	}
	return added, deleted
}

func FullDiffLines(oldLines, newLines []string) []DiffLine {
	lines, _ := FullDiffLinesContext(context.Background(), oldLines, newLines)
	return lines
}

func FullDiffLinesContext(ctx context.Context, oldLines, newLines []string) ([]DiffLine, error) {
	matchA, matchB, err := computeMatchesContext(ctx, oldLines, newLines)
	if err != nil {
		return nil, err
	}
	rows, prevA, prevB := len(matchA), 0, 0
	for m := 0; m <= len(matchA); m++ {
		endA, endB := len(oldLines), len(newLines)
		if m < len(matchA) {
			endA, endB = matchA[m], matchB[m]
		}
		rows += max(endA-prevA, endB-prevB)
		prevA, prevB = endA+1, endB+1
	}
	lines := make([]DiffLine, 0, rows)
	oi, ni := 0, 0
	for m := 0; m <= len(matchA); m++ {
		oEnd, nEnd := len(oldLines), len(newLines)
		if m < len(matchA) {
			oEnd, nEnd = matchA[m], matchB[m]
		}
		for i := 0; oi+i < oEnd || ni+i < nEnd; i++ {
			dl := DiffLine{Left: SideLine{Kind: Blank}, Right: SideLine{Kind: Blank}}
			if oi+i < oEnd {
				dl.Left = SideLine{Num: oi + i + 1, Text: oldLines[oi+i], Kind: Deleted}
			}
			if ni+i < nEnd {
				dl.Right = SideLine{Num: ni + i + 1, Text: newLines[ni+i], Kind: Added}
			}
			lines = append(lines, dl)
		}
		if m == len(matchA) {
			break
		}
		lines = append(lines, DiffLine{
			Left:  SideLine{Num: oEnd + 1, Text: oldLines[oEnd], Kind: Context},
			Right: SideLine{Num: nEnd + 1, Text: newLines[nEnd], Kind: Context},
		})
		oi, ni = oEnd+1, nEnd+1
	}
	return lines, nil
}

// Change replaces old[OldStart:OldEnd] with new[NewStart:NewEnd].
type Change struct {
	OldStart, OldEnd, NewStart, NewEnd int
}

func ChangesContext(ctx context.Context, oldItems, newItems []string) ([]Change, error) {
	matchA, matchB, err := computeMatchesContext(ctx, oldItems, newItems)
	if err != nil {
		return nil, err
	}
	var changes []Change
	prevA, prevB := 0, 0
	for m := 0; m <= len(matchA); m++ {
		endA, endB := len(oldItems), len(newItems)
		if m < len(matchA) {
			endA, endB = matchA[m], matchB[m]
		}
		if prevA < endA || prevB < endB {
			changes = append(changes, Change{prevA, endA, prevB, endB})
		}
		prevA, prevB = endA+1, endB+1
	}
	return changes, nil
}

func Parse(unified string) FileDiff {
	var fd FileDiff
	lines := strings.Split(strings.TrimSuffix(unified, "\n"), "\n")

	var curHunk *Hunk
	var delBuf []string
	var addBuf []string
	oldNum, newNum := 0, 0
	oldLeft, newLeft := 0, 0

	flush := func() {
		if curHunk == nil {
			delBuf = nil
			addBuf = nil
			return
		}
		maxLen := len(delBuf)
		if len(addBuf) > maxLen {
			maxLen = len(addBuf)
		}
		for i := 0; i < maxLen; i++ {
			dl := DiffLine{}
			if i < len(delBuf) {
				dl.Left = SideLine{Num: oldNum, Text: delBuf[i], Kind: Deleted}
				oldNum++
			} else {
				dl.Left = SideLine{Kind: Blank}
			}
			if i < len(addBuf) {
				dl.Right = SideLine{Num: newNum, Text: addBuf[i], Kind: Added}
				newNum++
			} else {
				dl.Right = SideLine{Kind: Blank}
			}
			curHunk.Lines = append(curHunk.Lines, dl)
		}
		delBuf = nil
		addBuf = nil
	}

	for _, line := range lines {
		// Inside a hunk's counted lines, "--- x" and "+++ x" are a deleted "-- x" and an added "++ x".
		inBody := curHunk != nil && (oldLeft > 0 || newLeft > 0)
		if !inBody && (strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ")) {
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			flush()
			if curHunk != nil {
				fd.Hunks = append(fd.Hunks, *curHunk)
			}
			curHunk = &Hunk{Header: line}
			oldNum, oldLeft, newNum, newLeft = parseHunkHeader(line)
			continue
		}
		if strings.HasPrefix(line, "diff ") || strings.HasPrefix(line, "index ") || strings.HasPrefix(line, "\\ ") {
			continue
		}
		if curHunk == nil {
			continue
		}
		if strings.HasPrefix(line, "-") {
			delBuf = append(delBuf, line[1:])
			oldLeft--
		} else if strings.HasPrefix(line, "+") {
			addBuf = append(addBuf, line[1:])
			newLeft--
		} else {
			flush()
			text := line
			if len(text) > 0 && text[0] == ' ' {
				text = text[1:]
			}
			curHunk.Lines = append(curHunk.Lines, DiffLine{
				Left:  SideLine{Num: oldNum, Text: text, Kind: Context},
				Right: SideLine{Num: newNum, Text: text, Kind: Context},
			})
			oldNum++
			newNum++
			oldLeft--
			newLeft--
		}
	}

	flush()
	if curHunk != nil {
		fd.Hunks = append(fd.Hunks, *curHunk)
	}

	return fd
}

func Generate(oldLines, newLines []string, fileName string) string {
	generated, _ := GenerateContext(context.Background(), oldLines, newLines, fileName)
	return generated
}

func GenerateContext(ctx context.Context, oldLines, newLines []string, fileName string) (string, error) {
	lcs, err := computeLCSContext(ctx, oldLines, newLines)
	if err != nil {
		return "", err
	}

	var hunks []string
	oi, ni, li := 0, 0, 0
	contextLines := 3
	work := 0
	checkCanceled := func() error {
		work++
		if work%cancellationCheckInterval != 0 {
			return nil
		}
		return ctx.Err()
	}

	for oi < len(oldLines) || ni < len(newLines) {
		if err := checkCanceled(); err != nil {
			return "", err
		}
		if li < len(lcs) && oi < len(oldLines) && ni < len(newLines) && oldLines[oi] == lcs[li] && newLines[ni] == lcs[li] {
			oi++
			ni++
			li++
			continue
		}

		hunkOldStart := oi
		hunkNewStart := ni
		ctxStart := hunkOldStart - contextLines
		if ctxStart < 0 {
			ctxStart = 0
		}
		ctxNewStart := hunkNewStart - (hunkOldStart - ctxStart)

		var hunkLines []string
		for i := ctxStart; i < hunkOldStart; i++ {
			if err := checkCanceled(); err != nil {
				return "", err
			}
			hunkLines = append(hunkLines, " "+oldLines[i])
		}

		for oi < len(oldLines) || ni < len(newLines) {
			if err := checkCanceled(); err != nil {
				return "", err
			}
			if li < len(lcs) && oi < len(oldLines) && ni < len(newLines) && oldLines[oi] == lcs[li] && newLines[ni] == lcs[li] {
				peekEnd := 0
				for peekEnd < contextLines*2 && oi+peekEnd < len(oldLines) && ni+peekEnd < len(newLines) && li+peekEnd < len(lcs) &&
					oldLines[oi+peekEnd] == lcs[li+peekEnd] && newLines[ni+peekEnd] == lcs[li+peekEnd] {
					peekEnd++
				}
				if peekEnd >= contextLines*2 || (oi+peekEnd >= len(oldLines) && ni+peekEnd >= len(newLines)) {
					trail := contextLines
					if peekEnd < trail {
						trail = peekEnd
					}
					for i := 0; i < trail; i++ {
						hunkLines = append(hunkLines, " "+oldLines[oi])
						oi++
						ni++
						li++
					}
					break
				}
				hunkLines = append(hunkLines, " "+oldLines[oi])
				oi++
				ni++
				li++
				continue
			}
			if oi < len(oldLines) && (li >= len(lcs) || oldLines[oi] != lcs[li]) {
				hunkLines = append(hunkLines, "-"+oldLines[oi])
				oi++
				continue
			}
			if ni < len(newLines) && (li >= len(lcs) || newLines[ni] != lcs[li]) {
				hunkLines = append(hunkLines, "+"+newLines[ni])
				ni++
				continue
			}
			break
		}

		oldCount := 0
		newCount := 0
		for _, l := range hunkLines {
			if err := checkCanceled(); err != nil {
				return "", err
			}
			if len(l) > 0 {
				switch l[0] {
				case '-':
					oldCount++
				case '+':
					newCount++
				case ' ':
					oldCount++
					newCount++
				}
			}
		}

		header := fmt.Sprintf("@@ -%d,%d +%d,%d @@", ctxStart+1, oldCount, ctxNewStart+1, newCount)
		hunks = append(hunks, header)
		hunks = append(hunks, hunkLines...)
	}

	if len(hunks) == 0 {
		return "", ctx.Err()
	}

	var sb strings.Builder
	sb.WriteString("--- a/" + fileName + "\n")
	sb.WriteString("+++ b/" + fileName + "\n")
	for _, line := range hunks {
		if err := checkCanceled(); err != nil {
			return "", err
		}
		sb.WriteString(line + "\n")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return sb.String(), nil
}

func computeLCS(a, b []string) []string {
	lcs, _ := computeLCSContext(context.Background(), a, b)
	return lcs
}

func parseHunkHeader(header string) (oldStart, oldCount, newStart, newCount int) {
	// @@ -oldStart[,oldCount] +newStart[,newCount] @@; git leaves out a count of 1.
	parts := strings.Fields(header)
	if len(parts) < 3 {
		return 0, 0, 0, 0
	}
	oldStart, oldCount = hunkRange(parts[1], "-")
	newStart, newCount = hunkRange(parts[2], "+")
	return oldStart, oldCount, newStart, newCount
}

func hunkRange(r, sign string) (start, count int) {
	r, ok := strings.CutPrefix(r, sign)
	if !ok {
		return 0, 0
	}
	startText, countText, hasCount := strings.Cut(r, ",")
	start, _ = strconv.Atoi(startText)
	if !hasCount {
		return start, 1
	}
	count, _ = strconv.Atoi(countText)
	return start, count
}
