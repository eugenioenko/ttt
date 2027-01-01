package ui

import (
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"strconv"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/core/multicursor"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
)

type indentGuideBlankSpan struct {
	start, end, width int
}

type whitespaceCell uint8

const (
	wsNone whitespaceCell = iota
	wsSpace
	wsTab
	wsTabPad
)

func isWhitespaceRune(r rune) bool { return r == ' ' || r == '\t' }

func trailingWhitespaceStart(line []rune) int {
	i := len(line)
	for i > 0 && isWhitespaceRune(line[i-1]) {
		i--
	}
	return i
}

// shouldRenderWhitespace decides whether the whitespace at col draws a marker.
// Boundary hides only a single space between two non-whitespace runes.
func shouldRenderWhitespace(mode string, line []rune, col int, inSelection bool, trailingStart int) bool {
	switch mode {
	case config.WhitespaceAll:
		return true
	case config.WhitespaceSelection:
		return inSelection
	case config.WhitespaceTrailing:
		return col >= trailingStart
	case config.WhitespaceBoundary:
		if col < 0 || col >= len(line) {
			return false
		}
		return !(line[col] == ' ' &&
			col > 0 && !isWhitespaceRune(line[col-1]) &&
			col+1 < len(line) && !isWhitespaceRune(line[col+1]))
	default:
		return false
	}
}

func whitespaceMarker(ws whitespaceCell) rune {
	switch ws {
	case wsSpace:
		return '·'
	case wsTab:
		return '→'
	}
	return ' '
}

func indentGuideIndent(line string, tabWidth int) (width, runes int, blank bool) {
	blank = true
	for _, ch := range line {
		switch ch {
		case ' ':
			width++
		case '\t':
			width = ((width / tabWidth) + 1) * tabWidth
		default:
			blank = false
			return width, runes, blank
		}
		runes++
	}
	return width, runes, blank
}

// indentGuideMaxScanLines bounds the blank-run scan: a side further than this
// from any non-blank line counts as unresolved and contributes indent 0.
// Without the bound a file that is mostly blank lines made every frame scan
// the whole run (see #1429).
const indentGuideMaxScanLines = 512

func indentGuideBlankWidth(lines []string, line, tabWidth int, spans *[]indentGuideBlankSpan) int {
	for _, span := range *spans {
		if line >= span.start && line <= span.end {
			return span.width
		}
	}

	start, end := line, line
	above, below := 0, 0
	aboveFound, belowFound := false, false
	lowest := max(line-indentGuideMaxScanLines, 0)
	for start > lowest {
		width, _, blank := indentGuideIndent(lines[start-1], tabWidth)
		if !blank {
			above = width
			aboveFound = true
			break
		}
		start--
	}
	highest := min(line+indentGuideMaxScanLines, len(lines)-1)
	for end < highest {
		width, _, blank := indentGuideIndent(lines[end+1], tabWidth)
		if !blank {
			below = width
			belowFound = true
			break
		}
		end++
	}

	// Cache only the lines whose own bounded scan resolves to the same width.
	// A blank run can be longer than the scan bound, so the span scanned from
	// one line can reach past the point where that line's nearest non-blank
	// neighbour drops out of the window; carrying the width across those lines
	// would draw guides that a direct scan of the line would not.
	lo, hi := line, line
	if aboveFound {
		lo = start
	}
	if belowFound {
		hi = end
	}

	addSpan := func(from, to, width int) {
		if from <= to {
			*spans = append(*spans, indentGuideBlankSpan{start: from, end: to, width: width})
		}
	}
	switch {
	case aboveFound && belowFound:
		// Each side only holds within indentGuideMaxScanLines of its
		// neighbour, so the run splits into at most three spans.
		aboveEnd := start - 1 + indentGuideMaxScanLines
		belowStart := end + 1 - indentGuideMaxScanLines
		addSpan(lo, min(hi, belowStart-1), above)
		addSpan(max(lo, belowStart), min(hi, aboveEnd), max(above, below))
		addSpan(max(lo, aboveEnd+1), hi, below)
		return max(above, below)
	case aboveFound:
		addSpan(lo, hi, above)
		return above
	case belowFound:
		addSpan(lo, hi, below)
		return below
	default:
		addSpan(line, line, 0)
		return 0
	}
}

// activeIndentGuide returns the indentation level of the block containing line
// and the line range that block spans. The level is the deepest tab stop above
// the line's own indentation, so a line indented eight columns belongs to the
// block whose guide sits at four.
func activeIndentGuide(lines []string, line, tabWidth int) (level, start, end int, ok bool) {
	if line < 0 || line >= len(lines) || tabWidth <= 0 {
		return 0, 0, 0, false
	}
	width, _, blank := indentGuideIndent(lines[line], tabWidth)
	if blank {
		var spans []indentGuideBlankSpan
		width = indentGuideBlankWidth(lines, line, tabWidth, &spans)
	}
	if width <= 0 {
		return 0, 0, 0, false
	}
	level = ((width - 1) / tabWidth) * tabWidth

	lowest := max(line-indentGuideMaxScanLines, 0)
	start = lowest
	for i := line - 1; i >= lowest; i-- {
		if w, _, b := indentGuideIndent(lines[i], tabWidth); !b && w <= level {
			start = i + 1
			break
		}
	}
	highest := min(line+indentGuideMaxScanLines, len(lines)-1)
	end = highest
	for i := line + 1; i <= highest; i++ {
		if w, _, b := indentGuideIndent(lines[i], tabWidth); !b && w <= level {
			end = i - 1
			break
		}
	}
	return level, start, end, true
}

func (e *EditorPaneWidget) Render(surface Surface) {
	e.syncDiffOverlay()
	if e.Highlighter != nil && e.Buf != nil {
		e.Highlighter.SyncBuffer(e.Buf)
	}
	w, h := surface.Size()

	totalLines := len(e.Buf.Lines)
	gutterW := e.GutterWidth()

	maxLineW := e.computeMaxLineWidth()
	tabW := e.resolveTabSize()
	activeGuideLevel, activeGuideStart, activeGuideEnd, hasActiveGuide := -1, -1, -1, false
	if e.IndentGuides && !e.Passive {
		activeGuideLevel, activeGuideStart, activeGuideEnd, hasActiveGuide = activeIndentGuide(e.Buf.Lines, e.Cursor.Line, tabW)
	}

	editorW := w - gutterW
	showHScrollbar := !e.Embedded && !e.WordWrap && maxLineW > editorW
	if showHScrollbar {
		h--
	}

	if e.hasFolds() {
		e.ensureTopLineVisible()
	}
	// Note rows count toward the scrollbar, so wrap them before deciding it;
	// they wrap again below if the scrollbar narrows the text.
	if e.DiffOverlay.wrapNotes(e.wrapTextWidth(max(editorW, 1)), false) {
		e.SetDiffOverlay(e.DiffOverlay)
	}
	visibleCount := e.rowLayout(e.wrapTextWidth(max(editorW, 1))).total()

	showScrollbar := e.needsScrollbar(visibleCount, h, e.wrapTextWidth(max(editorW-1, 1)))
	if showScrollbar {
		editorW--
		if !showHScrollbar && !e.Embedded && !e.WordWrap && maxLineW > editorW {
			showHScrollbar = true
			h--
		}
	}
	editorW = e.wrapTextWidth(max(editorW, 1))

	revealRow := showHScrollbar && h > 0 && h < e.Viewport.Height && !e.Passive && !e.followingScroll && e.cursorInViewport()
	revealColumns := !e.Passive && !e.followingScroll && !e.WordWrap && editorW < e.Viewport.Width && e.cursorInViewport()
	if e.Viewport.Width != editorW {
		if e.WordWrap && !e.Embedded && e.WordWrapColumn > 0 && e.Viewport.Width > 0 {
			previous := e.layout()
			row, _ := previous.rowOf(e.Cursor.Line, e.Cursor.Col)
			top := e.topRow(previous)
			e.hScrollPending = e.hScrollPending || (row >= top && row < top+e.Viewport.Height)
		}
	}
	e.Viewport.Width = editorW
	e.Viewport.Height = h
	if revealRow {
		layout := e.layout()
		row, _ := layout.rowOf(e.Cursor.Line, e.Cursor.Col)
		if row >= e.topRow(layout)+h {
			e.setTopRow(layout, row-h+1)
		}
	}
	if revealColumns {
		e.scrollViewportColumns(e.Cursor.Line, e.Cursor.Col, e.Cursor.Col)
	}
	if e.DiffOverlay.wrapNotes(editorW, false) {
		e.SetDiffOverlay(e.DiffOverlay)
	}
	if e.Viewport.TopLine >= totalLines {
		// A restored scroll position can outlive the lines it referred to.
		layout := e.layout()
		caretRow, _ := layout.rowOf(e.Cursor.Line, e.Cursor.Col)
		lastPageTop := max(layout.total()-h, 0)
		e.setTopRow(layout, min(lastPageTop, caretRow))
	}
	if e.hScrollPending {
		e.hScrollPending = false
		e.scrollViewport()
	}

	layout := e.layout()
	visibleCount = layout.total()
	if e.WordWrap {
		e.Viewport.LeftCol = 0
		showScrollbar = e.needsScrollbar(visibleCount, h, editorW)
	}

	sel := e.Selection
	hasSel := sel != nil && sel.Active

	multiActive := e.isMultiActive()
	var allCursors []multicursor.CursorState
	if multiActive {
		e.syncToMulti()
		allCursors = e.Multi.Cursors
	}

	hasSearch := len(e.SearchMatches) > 0

	matchLine, matchCol, hasMatch := e.findMatchingBracket()
	hasMatch = hasMatch && !e.Passive

	if e.Viewport.TopLine < 0 {
		e.Viewport.TopLine = 0
	}

	var bracketColors bracketColorMap
	if e.BracketPairColorization && len(e.Buf.Lines) <= maxBracketColorLines {
		if e.bracketColorDirty {
			e.bracketColorCache = e.computeBracketColors()
			e.bracketColorDirty = false
		}
		bracketColors = e.bracketColorCache
	}

	if off := e.topOffset(); off > 0 && off >= layout.maxOffset(e.Viewport.TopLine) {
		e.topRowOffset = 0
	}
	e.rowMap = layout.appendRows(e.rowMap[:0], e.Viewport.TopLine, e.topOffset(), h)
	e.rowMapTop = e.Viewport.TopLine
	e.rowMapOffset = e.topOffset()
	e.noteHits = e.noteHits[:0]
	decorateLinks := e.beginLinkFrame()
	topRow := e.topRow(layout)
	var indentGuideSpans []indentGuideBlankSpan

	// A pane narrowed to a shared wrap width leaves columns past its text
	// that the row loop does not draw.
	textEnd := w
	if showScrollbar {
		textEnd--
	}
	for y := 0; y < h; y++ {
		for x := gutterW + editorW; x < textEnd; x++ {
			surface.SetCell(x, y, term.Cell{Ch: ' '})
		}
	}

	for y := 0; y < h; y++ {
		row := e.rowMap[y]
		e.rowMap[y].bookmarkWidth = min(1, gutterW)
		lineIdx := row.bufLine
		segStartCol := row.startCol
		isWrapContinuation := segStartCol > 0

		if row.conflict {
			e.renderConflictRow(surface, y, gutterW, editorW, row.bufLine)
			continue
		}
		if row.isPhantom() {
			e.renderPhantomRow(surface, y, gutterW, editorW, row, layout)
			continue
		}
		if label, ok := e.DiffOverlay.label(lineIdx); ok && lineIdx < totalLines && !isWrapContinuation {
			e.renderGapRow(surface, y, gutterW, editorW, lineIdx, label)
			continue
		}

		if gutterW > 0 && e.DiffOverlay.diffGutter() {
			e.renderDiffGutterRow(surface, y, gutterW, lineIdx, isWrapContinuation)
		} else if gutterW > 0 {
			gutterStyle := term.StyleLineNumber
			if lineIdx < totalLines && lineIdx == e.Cursor.Line && !e.Passive {
				gutterStyle = term.StyleActiveLine
			}
			bookmarkBg := gutterStyle
			diffKind := diff.Context
			if lineIdx < totalLines && !isWrapContinuation {
				diffKind = e.DiffOverlay.kind(lineIdx)
			}
			if e.DiffOverlay != nil && (diffKind == diff.Added || diffKind == diff.Deleted) {
				num := 0
				if e.LineNumbers {
					num = lineIdx + 1
				}
				if bg := e.renderEditorDiffGutter(surface, y, gutterW, num, diffKind, gutterStyle).bg; bg != 0 {
					bookmarkBg = bg
				}
			} else if !e.LineNumbers || (e.WordWrap && isWrapContinuation) {
				for i := range gutterW {
					surface.SetCell(i, y, term.Cell{Ch: ' ', Style: gutterStyle})
				}
			} else {
				num := 0
				if lineIdx < totalLines {
					num = lineIdx + 1
				}
				e.rowMap[y].bookmarkWidth = e.drawGutterNumber(surface, y, gutterW, num, term.Cell{Style: gutterStyle})
			}
			if e.Folds != nil && !e.WordWrap && lineIdx < totalLines && !isWrapContinuation {
				if fr := e.Folds.FoldAt(lineIdx); fr != nil {
					chevronCol := gutterW - 2
					collapsedCh, expandedCh := e.FoldChevronCollapsed, e.FoldChevronExpanded
					if collapsedCh == 0 {
						collapsedCh = icons.Rune(icons.ChevronRight)
					}
					if expandedCh == 0 {
						expandedCh = icons.Rune(icons.ChevronDown)
					}
					if e.GutterStyle == "minimal" {
						chevronCol = gutterW - 1
					}
					if e.Folds.IsCollapsed(lineIdx) {
						surface.SetCell(chevronCol, y, term.Cell{Ch: collapsedCh, Style: gutterStyle})
					} else if e.gutterHover {
						surface.SetCell(chevronCol, y, term.Cell{Ch: expandedCh, Style: gutterStyle})
					}
				}
			}
			if !e.DiffOverlay.isDiff() && lineIdx < totalLines && lineIdx < len(e.LineChanges) && !isWrapContinuation {
				change := e.LineChanges[lineIdx]
				if change != diff.LineUnchanged {
					var ch rune
					var style term.Style
					switch change {
					case diff.LineAdded:
						ch = '▎'
						style = term.StyleGutterAdded
					case diff.LineModified:
						ch = '▎'
						style = term.StyleGutterModified
					case diff.LineDeleted:
						ch = icons.PlainChevronDown
						style = term.StyleGutterDeleted
					}
					surface.SetCell(0, y, term.Cell{Ch: ch, Style: style})
				}
			}
			if lineIdx < totalLines && !isWrapContinuation {
				b, ok := e.Bookmarks[lineIdx]
				if e.BookmarkOverlay != nil {
					if overlay, exists := e.BookmarkOverlay(lineIdx); exists {
						b, ok = overlay, true
						e.rowMap[y].bookmarkAction = e.OnGutterClick != nil
					}
				}
				if ok {
					surface.SetCell(bookmarkColumn, y, term.Cell{Ch: b.Icon, Style: b.Style, BgStyle: bookmarkBg})
				}
			}
		}

		if lineIdx < totalLines {
			segmentByte := 0
			if e.WordWrap {
				segmentByte = runeByteOffset(e.Buf.Lines[lineIdx], segStartCol)
			}
			segmentVisualCol := 0
			if e.IndentGuides && e.WordWrap {
				segmentVisualCol = bufColToVisualCol(e.Buf.Lines[lineIdx], segStartCol, tabW)
			}
			var syntaxSpans []highlight.Span
			var lineRunes []rune
			trailingStart := 0
			if e.RenderWhitespace != "" && e.RenderWhitespace != config.WhitespaceOff {
				lineRunes = []rune(e.Buf.Lines[lineIdx])
				if e.RenderWhitespace == config.WhitespaceTrailing {
					trailingStart = trailingWhitespaceStart(lineRunes)
				}
			}
			diffFg, diffFgOverride, diffFgFull := e.diffLineFg(lineIdx)
			if !diffFgOverride {
				if whole, ok := e.DiffOverlay.syntaxAt(lineIdx, e.Buf.Lines[lineIdx]); ok {
					syntaxSpans = whole
				} else if e.Highlighter != nil {
					syntaxSpans = e.Highlighter.HighlightLineAt(e.Buf.Lines, lineIdx)
				}
			}

			isCollapsedLine := e.Folds != nil && e.Folds.IsCollapsed(lineIdx)
			suffix := ""
			if isCollapsedLine && !isWrapContinuation {
				suffix = " ⋯"
			}

			startCol, leftCol := 0, e.rowLeftCol(lineIdx)
			if e.WordWrap {
				startCol = segStartCol
			}
			lineBg := e.diffLineBg(lineIdx)
			var textEffect term.Style
			if lineBg == term.StyleHide || lineBg == term.StyleReverse {
				textEffect, lineBg = lineBg, term.StyleDefault
			}
			var conflictBg term.Style
			if len(layout.conflicts) > 0 {
				conflictBg = e.conflictLineStyle(lineIdx)
				if conflictBg != term.StyleDefault {
					lineBg = conflictBg
				}
			}
			var lineSpans, lineFgSpans []ColSpan
			if e.DiffOverlay != nil {
				lineSpans = e.DiffOverlay.Spans[lineIdx]
				lineFgSpans = e.DiffOverlay.FgSpans[lineIdx]
			}
			segment := rowText(e.Buf.Lines[lineIdx], segmentByte, row)
			ghosts := e.ghostTextsAt(row, editorW)
			screenCells, contentEnd := e.renderLineSegmentToScreen(segment, syntaxSpans, suffix, startCol, tabW, leftCol, editorW, ghosts)
			var ghostCells []ghostRange
			if e.IndentGuides || multiActive {
				ghostCells = ghostRanges(ghosts, segment, startCol, tabW, leftCol)
			}
			newlineX := -1
			if row.nextCol == 0 {
				newlineX = contentEnd
			}
			indentWidth, indentRunes, blankLine := 0, 0, false
			if e.IndentGuides {
				indentWidth, indentRunes, blankLine = indentGuideIndent(e.Buf.Lines[lineIdx], tabW)
				if blankLine {
					indentWidth = indentGuideBlankWidth(e.Buf.Lines, lineIdx, tabW, &indentGuideSpans)
				}
			}
			var lineBrackets []bracketColorEntry
			if bracketColors != nil && lineIdx < len(bracketColors) {
				lineBrackets = bracketColors[lineIdx]
			}
			nativeLinks := e.nativeLinksForRow(lineIdx, segmentByte, screenCells)
			var nativeLink term.Hyperlink
			linkFirst := len(e.links.cells)
			linkWindow := editorLinkWindow{line: lineIdx}
			for x := 0; x < editorW; x++ {
				colIdx := screenCells[x].bufCol
				ch := screenCells[x].ch
				style := screenCells[x].style
				inText := screenCells[x].byteLen > 0
				if diffFgFull || (diffFgOverride && inText) {
					style = diffFg
				}

				for _, bc := range lineBrackets {
					if bc.col == colIdx {
						style = bc.style
						break
					}
				}

				if len(lineFgSpans) > 0 && inText {
					if fg := spanStyle(lineFgSpans, colIdx); fg != 0 {
						style = fg
					}
				}

				if hasSearch {
					if mi := e.searchMatchAt(lineIdx, colIdx); mi >= 0 {
						style = term.StyleSearchMatch
						if mi == e.SearchActive {
							style = term.StyleSearchActive
						}
					}
				}
				isSearchHighlight := style == term.StyleSearchActive || style == term.StyleSearchMatch
				bgStyle := term.Style(0)
				inAnySel := false
				selCol, selectable := colIdx, true
				if !e.FullLineSelection {
					// Padding past the text is never selected, except the one
					// cell standing for the line's newline (Contains with -1).
					selCol = screenCells[x].runeCol
					selectable = selCol >= 0 || x == newlineX
				}
				if selectable && multiActive {
					for _, mc := range allCursors {
						if mc.Sel.Active && mc.Sel.Contains(lineIdx, selCol, mc.Line, mc.Col) {
							bgStyle = term.StyleSelection
							inAnySel = true
							break
						}
					}
				} else if selectable && hasSel && sel.Contains(lineIdx, selCol, e.Cursor.Line, e.Cursor.Col) {
					bgStyle = term.StyleSelection
					inAnySel = true
				}
				if !inAnySel {
					isCursorLine := false
					if multiActive {
						for _, mc := range allCursors {
							if mc.Line == lineIdx {
								isCursorLine = true
								break
							}
						}
					} else {
						isCursorLine = lineIdx == e.Cursor.Line && !e.Passive
					}
					if isCursorLine && !isSearchHighlight {
						bgStyle = term.StyleActiveLine
					}
				}
				hide := false
				if !inAnySel && !isSearchHighlight {
					if lineBg != 0 {
						bgStyle = lineBg
					}
					hide = inText && textEffect == term.StyleHide
					if inText && textEffect == term.StyleReverse {
						bgStyle = term.StyleReverse
					}
				}
				if len(lineSpans) > 0 && inText && !inAnySel && !isSearchHighlight {
					if spanBg := spanStyle(lineSpans, colIdx); spanBg != 0 {
						hide = spanBg == term.StyleHide
						if !hide {
							bgStyle = spanBg
						}
					}
				}
				if hasMatch && ((lineIdx == e.Cursor.Line && colIdx == e.Cursor.Col) ||
					(lineIdx == matchLine && colIdx == matchCol)) {
					bgStyle = term.StyleBracketMatch
				}
				if multiActive {
					cursorCol := colIdx
					if x == newlineX && suffix == "" {
						cursorCol = startCol + utf8.RuneCountInString(segment)
					}
					for _, ghostCell := range ghostCells {
						if x == ghostCell.start {
							cursorCol = ghostCell.col
							break
						}
					}
					for _, ghostCell := range ghostCells {
						if x != ghostCell.start && cursorCol == ghostCell.col {
							cursorCol = -1
							break
						}
					}
					for _, mc := range allCursors {
						if mc.Line == lineIdx && mc.Col == cursorCol {
							style = term.StyleReverse
							bgStyle = 0
							break
						}
					}
				}
				ulStyle := e.diagStyleAt(lineIdx, colIdx)
				cell := term.Cell{Ch: ch, Style: style, BgStyle: bgStyle, UlStyle: ulStyle}
				if bgStyle == term.StyleReverse {
					cell.BgStyle, cell.Attrs = conflictBg, term.CellAttrReverse
				}
				if hide {
					cell.Attrs |= term.CellAttrHide
				}
				markedWS := false
				if ws := screenCells[x].ws; ws != wsNone && inText && !hide && cell.Style != term.StyleReverse &&
					textwidth.Rune(whitespaceMarker(ws)) == 1 &&
					shouldRenderWhitespace(e.RenderWhitespace, lineRunes, colIdx, inAnySel, trailingStart) {
					cell.Ch = whitespaceMarker(ws)
					markedWS = true
					if !isSearchHighlight {
						cell.Style = term.StyleWhitespace
					}
				}
				if e.IndentGuides && !markedWS && !isSearchHighlight && cell.Style != term.StyleReverse && (blankLine || (screenCells[x].bufCol >= 0 && screenCells[x].bufCol < indentRunes)) {
					visualCol := leftCol + x
					if e.WordWrap {
						visualCol = segmentVisualCol + x
					}
					inGhost := false
					for _, ghostCell := range ghostCells {
						if x >= ghostCell.end {
							visualCol -= ghostCell.end - ghostCell.start
						} else if x >= ghostCell.start {
							inGhost = true
						}
					}
					if !inGhost && visualCol < indentWidth && visualCol%tabW == 0 {
						cell.Ch = '│'
						cell.Style = term.StyleIndentGuide
						if hasActiveGuide && visualCol == activeGuideLevel && lineIdx >= activeGuideStart && lineIdx <= activeGuideEnd && !(e.DisableFirstIndentGuideHighlight && visualCol == 0) {
							cell.Style = term.StyleIndentGuideActive
						}
					}
				}
				// Wide continuations inherit the leader's link, including its hidden state.
				if screenCells[x].bufCol >= 0 || screenCells[x].runeCol < 0 {
					nativeLink = term.Hyperlink{}
					if !hide && screenCells[x].width > 0 {
						for _, link := range nativeLinks {
							if !link.IsFile && colIdx >= link.StartCol && colIdx < link.EndCol {
								nativeLink = link.Link
								break
							}
						}
					}
				}
				cell.Link = nativeLink
				surface.SetCell(gutterW+x, y, cell)
				if decorateLinks && inText && !hide && screenCells[x].width > 0 {
					if len(e.links.cells) == linkFirst {
						linkWindow.col = colIdx
						linkWindow.start = segmentByte + screenCells[x].byteCol
					}
					linkWindow.end = segmentByte + screenCells[x].byteCol + screenCells[x].byteLen
					for dx := 0; dx < screenCells[x].width; dx++ {
						if dx > 0 {
							cell.Ch = ' '
						}
						e.links.cells = append(e.links.cells, editorLinkCell{linkPoint{gutterW + x + dx, y}, colIdx, cell})
					}
				}
			}
			if decorateLinks {
				e.links.finishRow(linkWindow, linkFirst)
			}
		} else {
			for x := 0; x < editorW; x++ {
				surface.SetCell(gutterW+x, y, term.Cell{Ch: ' '})
			}
		}
	}

	if decorateLinks {
		e.renderLinks(surface)
	}
	scrollbarCol := w - 1
	if showHScrollbar {
		scrollbarCol = w - 1
	}
	if showScrollbar {
		r := e.GetRect()
		e.scrollbar.X = r.X + scrollbarCol
		e.scrollbar.Y = r.Y
		e.scrollbar.Height = h
		e.scrollbar.TotalItems = visibleCount + h - 1
		e.scrollbar.TopItem = topRow
		e.scrollbar.Marks = nil
		if e.scrollMarksEnabled() {
			e.scrollbar.Marks = e.gitScrollMarks(layout)
		}
		e.scrollbar.LegacyGlyphs = e.LegacyScrollbarGlyphs
		e.scrollbar.Render(surface, scrollbarCol, 0)
	} else {
		e.scrollbar.Height = 0
	}

	if showHScrollbar {
		r := e.GetRect()
		trackW := editorW
		e.hscrollbar.X = r.X + gutterW
		e.hscrollbar.Y = r.Y + h
		e.hscrollbar.Width = trackW
		e.hscrollbar.TotalCols = maxLineW
		e.hscrollbar.LeftCol = e.Viewport.LeftCol
		e.hscrollbar.Render(surface, gutterW, h)
	} else {
		e.hscrollbar.Width = 0
	}

	r := e.GetRect()
	if !e.WordWrap {
		e.Cursor.Line = e.Buf.ClampLine(e.Cursor.Line)
	}
	curRow, curScreenCol := layout.rowOf(e.Cursor.Line, e.Cursor.Col)
	if !e.WordWrap {
		curScreenCol = bufColToVisualCol(e.Buf.Lines[e.Cursor.Line], e.Cursor.Col, tabW) - e.rowLeftCol(e.Cursor.Line)
	}
	curScreenCol += e.ghostShiftAtRow(layout, curRow, e.Cursor.Col)
	e.CursorX = curScreenCol + gutterW + r.X
	e.CursorY = curRow - topRow + r.Y
}

// embeddedTextWidth is the text width Render gives an Embedded pane drawn at
// width w, so a host can lay the pane out before drawing it.
func (e *EditorPaneWidget) embeddedTextWidth(w int) int {
	return e.wrapTextWidth(max(w-e.GutterWidth(), 1))
}

func (e *EditorPaneWidget) needsScrollbar(total, h, narrowW int) bool {
	if e.Embedded {
		return false
	}
	// Hiding the scrollbar mid-drag would drop the drag when the thumb reaches the top.
	return total > h || e.scrollbar.IsDragging() || e.holdScrollbar || e.scrolledFromTop(narrowW)
}

// scrolledFromTop needs the text width beside a scrollbar: a wrapped line can
// have more rows there than at full width, so its last rows would look stale.
func (e *EditorPaneWidget) scrolledFromTop(narrowW int) bool {
	top, offset := e.Viewport.TopLine, e.topOffset()
	if top < 0 || top >= len(e.Buf.Lines) || (top == 0 && offset <= 0) {
		return false
	}
	if e.DiffOverlay.wrapNotes(narrowW, false) {
		e.SetDiffOverlay(e.DiffOverlay)
	}
	l := e.rowLayout(narrowW)
	return l.startRow(top) > 0 || (offset > 0 && offset < l.maxOffset(top))
}

func (e *EditorPaneWidget) wrapTextWidth(editorW int) int {
	if !e.WordWrap {
		return editorW
	}
	w := editorW
	if !e.NoWrapMargin && editorW > 4 {
		switch e.GutterStyle {
		case "minimal":
			w--
		case "extended":
			w -= 3
		default:
			w -= 2
		}
	}
	if e.wrapCols > 0 && w > e.wrapCols {
		w = e.wrapCols
	}
	if e.WordWrapColumn > 0 {
		w = min(w, e.WordWrapColumn)
	}
	return w
}

// rowLeftCol is the horizontal scroll offset text on the line is drawn at.
// Collapsed diff rows start at column 0: their label is never scrolled.
func (e *EditorPaneWidget) rowLeftCol(line int) int {
	if e.WordWrap || e.DiffOverlay.kind(line) == diff.Collapsed {
		return 0
	}
	return e.Viewport.LeftCol
}

func (e *EditorPaneWidget) diagStyleAt(line, col int) term.Style {
	indices, ok := e.diagByLine[line]
	if !ok {
		return 0
	}
	for _, i := range indices {
		d := e.Diagnostics[i]
		if line == d.StartLine && col < d.StartCol {
			continue
		}
		if line == d.EndLine && col >= d.EndCol {
			continue
		}
		if d.Style != 0 {
			return d.Style
		}
		switch d.Severity {
		case DiagError:
			return term.StyleDiagError
		case DiagWarning:
			return term.StyleDiagWarning
		case DiagInformation:
			return term.StyleDiagInfo
		case DiagHint:
			return term.StyleDiagHint
		default:
			return term.StyleDiagError
		}
	}
	return 0
}

type screenCell struct {
	ch     rune
	style  term.Style
	ws     whitespaceCell
	bufCol int
	// runeCol is the buffer column of the rune covering the cell, including
	// a fullwidth rune's second column, or -1 past the text.
	runeCol          int
	byteCol, byteLen int
	width            int
}

// The returned slice is reused by the next call.
func rowText(line string, startByte int, r editorRow) string {
	text := line[startByte:]
	if r.nextCol > 0 {
		return text[:runeByteOffset(text, r.nextCol-r.startCol)]
	}
	return text
}

type ghostText struct {
	col  int
	text string
	// noExtent keeps a hint from widening the editor's horizontal scroll
	// extent: it is clipped at the pane edge like the cursor line's decoration.
	noExtent bool
	hover    string
}

func (g ghostText) width(tabW int) int {
	return bufColToVisualCol(g.text, len(g.text), tabW)
}

func (g ghostText) screenRange(segment string, startCol, tabW, leftCol int) (int, int) {
	start := bufColToVisualCol(segment, g.col-startCol, tabW) - leftCol
	return start, start + g.width(tabW)
}

// previewsOnLine returns the inline previews drawn on the line's own row, or
// nil where no preview is drawn.
func (e *EditorPaneWidget) previewsOnLine(line int) []ghostText {
	if e.DiffOverlay == nil || e.DiffOverlay.stale || line < 0 || line >= len(e.Buf.Lines) ||
		(e.Folds != nil && e.Folds.IsCollapsed(line)) {
		return nil
	}
	return e.DiffOverlay.GhostText[line]
}

// previewsWidth is how many columns the line's previews add to it.
func (e *EditorPaneWidget) previewsWidth(line int) int {
	ghosts := e.previewsOnLine(line)
	if len(ghosts) == 0 {
		return 0
	}
	tabW := e.resolveTabSize()
	total := 0
	for _, ghost := range ghosts {
		if ghost.noExtent {
			continue
		}
		total += ghost.width(tabW)
	}
	return total
}

// ghostTextsAt returns the inline previews drawn on row, in column order,
// within the row's text width. Wrapped rows are laid out from the buffer text
// alone, so a preview that overflowed one would push source characters past
// it and hide them: the next row does not carry them. Such a preview is
// dropped instead, from the first one that no longer fits.
func (e *EditorPaneWidget) ghostTextsAt(row editorRow, width int) []ghostText {
	if row.isPhantom() {
		return nil
	}
	ghosts := e.previewsOnLine(row.bufLine)
	if len(ghosts) == 0 {
		return nil
	}
	var visible []ghostText
	for _, ghost := range ghosts {
		if ghost.col < row.startCol || (row.nextCol > 0 && ghost.col >= row.nextCol) {
			continue
		}
		visible = append(visible, ghost)
	}
	if !e.WordWrap || len(visible) == 0 {
		return visible
	}
	tabW := e.resolveTabSize()
	line := e.Buf.Lines[row.bufLine]
	used := wrapTextWidth(rowText(line, runeByteOffset(line, row.startCol), row), tabW)
	for i, ghost := range visible {
		if ghost.noExtent {
			continue
		}
		used += ghost.width(tabW)
		if used > width {
			return visible[:i]
		}
	}
	return visible
}

// GhostHintAt reports the tooltip attached to an inline preview under the
// pointer. Only previews with a hover payload are hit.
func (e *EditorPaneWidget) GhostHintAt(mx, my int) (string, HitRegion, bool) {
	r := e.GetRect()
	gutterW := e.GutterWidth()
	if e.Buf == nil || mx < r.X+gutterW || mx >= r.X+r.W || my < r.Y || my >= r.Y+r.H {
		return "", HitRegion{}, false
	}
	row := e.rowAt(my - r.Y)
	ghosts := e.ghostTextsAt(row, e.Viewport.Width)
	if len(ghosts) == 0 {
		return "", HitRegion{}, false
	}
	tabW := e.resolveTabSize()
	startCol, leftCol := 0, e.Viewport.LeftCol
	segmentByte := 0
	if e.WordWrap {
		startCol, leftCol = row.startCol, 0
		segmentByte = runeByteOffset(e.Buf.Lines[row.bufLine], startCol)
	}
	segment := rowText(e.Buf.Lines[row.bufLine], segmentByte, row)
	for i, span := range ghostRanges(ghosts, segment, startCol, tabW, leftCol) {
		start := max(r.X+gutterW, r.X+gutterW+span.start)
		end := min(r.X+r.W, r.X+gutterW+span.end)
		if ghosts[i].hover != "" && mx >= start && mx < end {
			return ghosts[i].hover, HitRegion{X: start, Y: my, W: end - start}, true
		}
	}
	return "", HitRegion{}, false
}

func (e *EditorPaneWidget) ghostShiftAtRow(l *rowLayout, row, col int) int {
	r := l.rowInBlock(l.rowToTop(row))
	return ghostShiftBefore(e.ghostTextsAt(r, e.Viewport.Width), col, l.tabW)
}

// ghostShiftBefore is how far the previews anchored before col push the text
// at col to the right.
func ghostShiftBefore(ghosts []ghostText, col, tabW int) int {
	shift := 0
	for _, ghost := range ghosts {
		if ghost.col >= col {
			break
		}
		shift += ghost.width(tabW)
	}
	return shift
}

type ghostRange struct {
	start, end int
	col        int
}

// ghostRanges maps the previews to the columns they occupy on screen, each
// shifted by the previews drawn before it.
func ghostRanges(ghosts []ghostText, segment string, startCol, tabW, leftCol int) []ghostRange {
	if len(ghosts) == 0 {
		return nil
	}
	ranges := make([]ghostRange, 0, len(ghosts))
	shift := 0
	for _, ghost := range ghosts {
		start, end := ghost.screenRange(segment, startCol, tabW, leftCol)
		start, end = start+shift, end+shift
		ranges = append(ranges, ghostRange{start: start, end: end, col: ghost.col})
		shift += end - start
	}
	return ranges
}

func (e *EditorPaneWidget) renderLineSegmentToScreen(text string, spans []highlight.Span, suffix string, startCol, tabW, leftCol, width int, ghosts []ghostText) ([]screenCell, int) {
	if cap(e.lineScratch) < width {
		e.lineScratch = make([]screenCell, width)
	}
	cells := e.lineScratch[:width]
	for i := range cells {
		cells[i] = screenCell{ch: ' ', style: term.StyleDefault, bufCol: -1, runeCol: -1}
	}
	visCol := 0
	bufCol := startCol
	shift := 0
	byteCol := 0
	ghostIdx := 0
	for {
		for ghostIdx < len(ghosts) && ghosts[ghostIdx].col == bufCol {
			start := visCol + shift - leftCol
			for _, ch := range ghosts[ghostIdx].text {
				x := visCol + shift - leftCol
				cw := textwidth.Rune(ch)
				if x >= width || x+cw > width {
					if ghosts[ghostIdx].noExtent && byteCol == len(text) {
						return cells, start
					}
					return cells, -1
				}
				if x >= 0 {
					cells[x] = screenCell{ch: ch, style: term.StyleMuted, bufCol: -1, runeCol: -1, width: cw}
				}
				shift += cw
			}
			ghostIdx++
		}
		if byteCol == len(text) || visCol+shift-leftCol >= width {
			break
		}
		ch, byteLen := utf8.DecodeRuneInString(text[byteCol:])
		style := term.StyleDefault
		for _, sp := range spans {
			if bufCol >= sp.Start && bufCol < sp.End {
				style = sp.Style
				break
			}
		}
		c := screenCell{ch: ch, style: style, bufCol: bufCol, runeCol: bufCol, byteCol: byteCol, byteLen: byteLen, width: 1}
		if ch == ' ' {
			c.ws = wsSpace
		}
		if ch == '\t' {
			c.ch = ' '
			nextStop := ((visCol / tabW) + 1) * tabW
			first := true
			for visCol < nextStop {
				sx := visCol + shift - leftCol
				cc := c
				cc.ws = wsTabPad
				if first {
					cc.ws = wsTab
					first = false
				}
				if sx >= 0 && sx < width {
					cells[sx] = cc
				}
				visCol++
			}
		} else {
			cw := textwidth.Rune(ch)
			c.width = cw
			sx := visCol + shift - leftCol
			if sx >= 0 && sx < width {
				if cw > 1 && sx == width-1 {
					// The rune's second column falls outside the pane; drawing
					// it would bleed over the scrollbar or border, so pad.
					c.ch, c.width = ' ', 0
					cells[sx] = c
				} else {
					cells[sx] = c
				}
			}
			// A fullwidth rune's second column keeps the blank the cell array
			// was initialised with. The terminal never draws that cell — the
			// rune itself covers it — so it needs no content of its own.
			for dx := 1; dx < cw; dx++ {
				if sx+dx >= 0 && sx+dx < width {
					cells[sx+dx].runeCol = bufCol
				}
			}
			visCol += cw
		}
		byteCol += byteLen
		bufCol++
	}
	if byteCol < len(text) {
		return cells, -1
	}
	for _, ch := range suffix {
		x := visCol - leftCol
		cw := textwidth.Rune(ch)
		if x+cw > width {
			return cells, -1
		}
		if x >= 0 {
			cells[x] = screenCell{ch: ch, style: term.StyleLineNumber, bufCol: bufCol, runeCol: bufCol, width: cw}
		}
		visCol += cw
		bufCol++
	}
	return cells, visCol + shift - leftCol
}

// drawGutterNumber writes the gutter's number column for num (0 leaves it
// blank) without building a string.
func (e *EditorPaneWidget) drawGutterNumber(surface Surface, y, gutterW, num int, cell term.Cell) int {
	var buf [20]byte
	digits := buf[:0]
	if num > 0 {
		digits = strconv.AppendInt(digits, int64(num), 10)
	}
	before, after := e.gutterNumberPadding(gutterW, len(digits))
	x := 0
	put := func(ch rune) {
		cell.Ch = ch
		surface.SetCell(x, y, cell)
		x++
	}
	for range before {
		put(' ')
	}
	for _, d := range digits {
		put(rune(d))
	}
	for range after {
		put(' ')
	}
	if num == 0 {
		return min(1, gutterW)
	}
	return before + (len(digits)+1)/2
}

func (e *EditorPaneWidget) gutterNumberPadding(width, digits int) (int, int) {
	lead, fixed, trail := 1, 3, 2
	switch e.GutterStyle {
	case "minimal":
		lead, fixed, trail = 0, 1, 1
	case "extended":
		lead, fixed, trail = 2, 5, 3
	}
	return lead + max(width-fixed-digits, 0), trail
}
