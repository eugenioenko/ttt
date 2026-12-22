package widgets

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/gdamore/tcell/v3"
)

type InputConfig struct {
	Prefix      string     `json:"prefix,omitempty"`
	Placeholder string     `json:"placeholder,omitempty"`
	Bordered    bool       `json:"bordered"`
	Title       string     `json:"-"`
	Style       term.Style `json:"-"`
	PrefixStyle term.Style `json:"-"`
	// Mask draws each rune as • and keeps the text off the clipboard. A masked
	// input is one line: Wrap is ignored.
	Mask bool `json:"-"`
	// Wrap lays the text out on as many rows as it needs, up to MaxRows
	// (default 5), then scrolls. Shift+Enter, Alt+Enter or Ctrl+J adds a line
	// break.
	Wrap      bool `json:"-"`
	MaxRows   int  `json:"-"`
	MinRows   int  `json:"-"`
	Multiline bool `json:"-"`
	// Autofocus asks the plugin panel holding the input to focus it when the
	// plugin focuses the panel.
	Autofocus bool `json:"-"`

	OnChange func(text string)
	OnSubmit func(text string)
	// OnKey gets first chance at a key event, like TreeConfig.OnKey. Returning
	// true consumes the event and skips the input's own handling.
	OnKey func(ev *tcell.EventKey) bool
}

type inputSnapshot struct {
	text string
	pos  int
}

type inputGroupType int

const (
	inputGroupNone inputGroupType = iota
	inputGroupInsert
	inputGroupDelete
)

const maxInputUndo = 100

type InputAction struct {
	Label   string
	Active  bool
	OnClick func()
}

type InputWidget struct {
	BaseWidget
	ControlModifiers *tcell.ModMask

	Actions       []InputAction
	ActionHits    []Rect
	actionPressed bool
	Config        InputConfig
	text          string
	cursorPos     int
	scrollOffset  int
	selStart      int
	selEnd        int
	focused       bool
	lastClickTime int64
	lastClickPos  int
	clickCount    int
	// wrapWidth is the text width of the last render, which a wrapping input
	// lays out at; rowOffset is its first visible row.
	wrapWidth int
	rowOffset int
	// goalCol is the column Up and Down aim for, kept across rows shorter
	// than it; -1 when the cursor last moved some other way.
	goalCol int

	drag                      InputDrag
	textRect                  Rect
	pointerCaptureInvalidated func()

	undoStack []inputSnapshot
	redoStack []inputSnapshot
	groupType inputGroupType
	lastRune  rune
}

// DefaultPrefix is the chevron shown on a borderless input when the caller
// doesn't supply its own prefix.
const DefaultPrefix = " ❯ "

func NewInputWidget(config InputConfig) *InputWidget {
	if config.Multiline {
		config.Wrap = true
	}
	if !config.Bordered && config.Prefix == "" {
		config.Prefix = DefaultPrefix
	}
	return &InputWidget{
		Config:   config,
		selStart: -1,
		goalCol:  -1,
	}
}

// Height lays a wrapping input out at the width of its last render;
// HeightAtWidth gives the height for the width a layout is about to use.
func (inp *InputWidget) Height() int {
	rows := 1
	if inp.wraps() {
		rows = min(max(inp.Config.MinRows, 1), inp.maxRows())
	}
	if inp.wraps() && inp.wrapWidth > 0 {
		rows = inp.visibleRows(inp.wrapWidth)
	}
	return inp.heightFor(rows)
}

func (inp *InputWidget) heightFor(rows int) int {
	h := rows + inp.BoxOverheadH()
	if inp.Config.Bordered {
		h += 2
	}
	return h
}

func (inp *InputWidget) Width() int { return 0 }

func (inp *InputWidget) Focusable() bool { return true }
func (inp *InputWidget) SetFocused(f bool) {
	inp.focused = f
	if !f {
		inp.CancelPointerCapture()
	}
}
func (inp *InputWidget) IsFocused() bool { return inp.focused }

func (inp *InputWidget) CursorPosition() (int, int, bool) {
	if !inp.focused {
		return 0, 0, false
	}
	r := inp.GetRect()
	textX := r.X + inp.Box.MarginLeft + inp.Box.PaddingLeft
	textY := r.Y + inp.Box.MarginTop + inp.Box.PaddingTop
	if inp.Config.Bordered {
		textX += 2
		textY += 1
	} else {
		textX += textwidth.String(inp.Config.Prefix)
	}
	if inp.wraps() {
		col, row := inp.wrappedCursor()
		return textX + col, textY + row, true
	}
	return textX + inp.visualOffset(inp.shownRunes(), inp.cursorPos), textY, true
}

// visualOffset returns how many columns the rune at index pos sits to the right
// of the first visible rune. Fullwidth runes count as two.
func (inp *InputWidget) visualOffset(runes []rune, pos int) int {
	lo := max(min(inp.scrollOffset, len(runes)), 0)
	hi := max(min(pos, len(runes)), lo)
	return textwidth.Runes(runes[lo:hi])
}

func (inp *InputWidget) wraps() bool { return inp.Config.Wrap && !inp.Config.Mask }

// shownRunes is the text as drawn, which layout and hit testing measure.
func (inp *InputWidget) shownRunes() []rune {
	runes := []rune(inp.text)
	if inp.Config.Mask {
		return []rune(strings.Repeat("•", len(runes)))
	}
	return runes
}

func (inp *InputWidget) Text() string { return inp.text }
func (inp *InputWidget) SetText(t string) {
	inp.CancelPointerCapture()
	inp.goalCol = -1
	inp.text = t
	inp.cursorPos = len([]rune(t))
	inp.clearSel()
	inp.undoStack = nil
	inp.redoStack = nil
	inp.breakGroup()
	inp.notify()
}

func (inp *InputWidget) ResetScroll() {
	inp.scrollOffset = 0
}

func (inp *InputWidget) PasteText(text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimRight(text, "\n")
	if !inp.wraps() {
		text = strings.ReplaceAll(text, "\n", " ")
	}
	if text == "" {
		return
	}
	inp.recordEdit()
	if inp.hasSelection() {
		inp.deleteSelection()
	}
	inp.insertRunes([]rune(text))
}

func (inp *InputWidget) insertRunes(text []rune) {
	inp.goalCol = -1
	if inp.hasSelection() {
		inp.deleteSelection()
	}
	runes := []rune(inp.text)
	runes = append(runes[:inp.cursorPos], append(text, runes[inp.cursorPos:]...)...)
	inp.text = string(runes)
	inp.cursorPos += len(text)
	inp.notify()
}

// ReplaceText swaps the whole text as a single undo step, cursor at the end.
func (inp *InputWidget) ReplaceText(t string) {
	inp.CancelPointerCapture()
	inp.recordEdit()
	inp.text = t
	inp.cursorPos = len([]rune(t))
	inp.scrollOffset = 0
	inp.rowOffset = 0
	inp.goalCol = -1
	inp.clearSel()
	inp.notify()
}

func (inp *InputWidget) Clear() {
	inp.CancelPointerCapture()
	if inp.text != "" {
		inp.recordEdit()
	}
	inp.text = ""
	inp.cursorPos = 0
	inp.scrollOffset = 0
	inp.rowOffset = 0
	inp.goalCol = -1
	inp.clearSel()
	inp.notify()
}

func (inp *InputWidget) Render(surface Surface) {
	inp.ActionHits = nil
	if inp.Config.Bordered {
		inp.renderBordered(surface)
	} else {
		inp.renderBorderless(surface)
	}
}

func (inp *InputWidget) renderBordered(surface Surface) {
	inner := inp.RenderBox(surface)
	w, h := inner.Size()
	if w < 3 || h < 3 {
		return
	}

	borderStyle := term.StyleBorder
	if inp.focused {
		borderStyle = term.StyleBorderActive
	}
	bs := widgetBorders(inp.Box)

	inner.DrawBorder(0, 0, w, h, bs, borderStyle)
	if inp.Config.Title != "" && w > 4 {
		inner.DrawText(1, 0, " "+inp.Config.Title+" ", w-1, borderStyle)
	}

	inp.renderContent(inner, 2, 1, w-4, h-2)
}

func (inp *InputWidget) renderBorderless(surface Surface) {
	inner := inp.RenderBox(surface)
	w, h := inner.Size()
	if w <= 0 {
		return
	}

	prefixRunes := []rune(inp.Config.Prefix)
	prefixW := textwidth.Runes(prefixRunes)

	prefixStyle := term.StyleBorder
	if inp.focused {
		prefixStyle = term.StyleBorderActive
	}

	if inp.Config.PrefixStyle != 0 {
		prefixStyle = inp.Config.PrefixStyle
	}

	px := 0
	for _, ch := range prefixRunes {
		if px < w {
			inner.SetCell(px, 0, term.Cell{Ch: ch, Style: prefixStyle})
		}
		px += textwidth.Rune(ch)
	}

	inp.renderContent(inner, prefixW, 0, w-prefixW, h)
}

func (inp *InputWidget) ActionsWidth() int {
	width := 0
	for _, action := range inp.Actions {
		width += textwidth.String(action.Label) + 1
	}
	return width
}

func (inp *InputWidget) renderContent(surface Surface, x, y, w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	textW := max(w-inp.ActionsWidth(), 0)
	if inp.wraps() {
		inp.renderWrapped(surface, x, y, textW, h)
	} else {
		inp.renderText(surface, x, y, textW)
	}
	ox, oy := surface.Origin()
	ax, limit := x+textW, x+w
	inputStyle := inp.Config.Style
	if inputStyle == 0 {
		inputStyle = term.StyleInput
	}
	surface.ClearRect(ax, y, w-textW, h, inputStyle)
	inp.ActionHits = make([]Rect, len(inp.Actions))
	for i, action := range inp.Actions {
		if ax >= limit {
			break
		}
		style := term.StyleInputAction
		if action.Active {
			style = term.StyleDefault
		}
		end := surface.DrawText(ax, y, action.Label, limit, style)
		inp.ActionHits[i] = Rect{X: ox + ax, Y: oy + y, W: end - ax, H: 1}
		ax = surface.DrawText(end, y, " ", limit, inputStyle)
	}
}

func (inp *InputWidget) CopyTextState(source *InputWidget) {
	inp.CancelPointerCapture()
	inp.text, inp.cursorPos = source.text, source.cursorPos
	inp.scrollOffset, inp.rowOffset, inp.goalCol = source.scrollOffset, source.rowOffset, source.goalCol
	inp.selStart, inp.selEnd = source.selStart, source.selEnd
	inp.undoStack = slices.Clone(source.undoStack)
	inp.redoStack = slices.Clone(source.redoStack)
	inp.groupType, inp.lastRune = source.groupType, source.lastRune
}

func (inp *InputWidget) PasteClipboard() {
	inp.PasteText(clipboard.Get())
}

func (inp *InputWidget) renderText(surface Surface, x, y, textW int) {
	ox, oy := surface.Origin()
	inp.textRect = Rect{X: ox + x, Y: oy + y, W: max(textW, 0), H: 1}
	if textW <= 0 {
		return
	}

	style := inp.Config.Style
	if style == 0 {
		style = term.StyleInput
	}

	textRunes := inp.shownRunes()

	// Scrolling is measured in columns, not runes: a window of textW columns
	// holds fewer fullwidth runes than narrow ones.
	if maxOffset := lastOffsetFitting(textRunes, textW); inp.scrollOffset > maxOffset {
		inp.scrollOffset = maxOffset
	}
	if inp.cursorPos < inp.scrollOffset {
		inp.scrollOffset = inp.cursorPos
	}
	// Walk the runes once to find the new offset rather than re-measuring the
	// whole visible range per step — pasted text can be long.
	if over := inp.visualOffset(textRunes, inp.cursorPos) - textW + 1; over > 0 {
		for i := inp.scrollOffset; i < inp.cursorPos && over > 0; i++ {
			over -= textwidth.Rune(textRunes[i])
			inp.scrollOffset = i + 1
		}
	}

	if len(textRunes) == 0 && inp.Config.Placeholder != "" {
		inp.drawRunes(surface, x, y, textW, []rune(inp.Config.Placeholder), 0, func(int) term.Style {
			return term.StyleInputPlaceholder
		})
		return
	}

	selLo, selHi := -1, -1
	if inp.hasSelection() {
		selLo, selHi = inp.selRange()
	}

	inp.drawRunes(surface, x, y, textW, textRunes, inp.scrollOffset, func(ri int) term.Style {
		if selLo >= 0 && ri >= selLo && ri < selHi {
			return term.StyleSelection
		}
		return style
	})
}

// drawRunes fills textW columns starting at x with runes from index `from`,
// advancing by display width and padding the remainder with spaces so the input
// keeps a solid background. A fullwidth rune that would not fit in the
// remaining columns is dropped rather than drawn half-outside the field.
func (inp *InputWidget) drawRunes(surface Surface, x, y, textW int, runes []rune, from int, styleAt func(ri int) term.Style) {
	col := 0
	ri := from
	for col < textW {
		ch := ' '
		s := styleAt(ri)
		w := 1
		if ri < len(runes) {
			ch = runes[ri]
			w = textwidth.Rune(ch)
			if col+w > textW {
				ch, w = ' ', 1
				ri = len(runes)
			}
		}
		surface.SetCell(x+col, y, term.Cell{Ch: ch, Style: s})
		if w > 1 {
			// The terminal covers this column with the rune itself; the cell
			// only needs to carry the matching background.
			surface.SetCell(x+col+1, y, term.Cell{Ch: ' ', Style: s})
		}
		col += w
		ri++
	}
}

// posAtColumn maps a column offset from the start of the visible text to a rune
// index. A click on the second column of a fullwidth rune selects that rune.
func (inp *InputWidget) posAtColumn(runes []rune, col int) int {
	if col <= 0 {
		return max(min(inp.scrollOffset, len(runes)), 0)
	}
	used := 0
	for i := inp.scrollOffset; i < len(runes); i++ {
		if i < 0 {
			continue
		}
		w := textwidth.Rune(runes[i])
		if col < used+w {
			return i
		}
		used += w
	}
	return len(runes)
}

// lastOffsetFitting returns the largest starting rune index whose tail still
// fills a window of w columns, so the field never scrolls past its own text.
func lastOffsetFitting(runes []rune, w int) int {
	used := 0
	i := len(runes)
	for i > 0 {
		rw := textwidth.Rune(runes[i-1])
		if used+rw > w {
			break
		}
		used += rw
		i--
	}
	return i
}

func (inp *InputWidget) HandleEvent(ev tcell.Event) EventResult {
	switch tev := ev.(type) {
	case *tcell.EventKey:
		// Legacy Alt+Enter is encoded as Alt+Ctrl+M, independent of shortcut preferences.
		if inp.wraps() && tev.Key() == tcell.KeyRune && tev.Modifiers()&(tcell.ModAlt|tcell.ModCtrl) == tcell.ModAlt|tcell.ModCtrl && strings.EqualFold(tev.Str(), "m") {
			return inp.handleKey(tev)
		}
		if key := term.ControlKeyEvent(tev, inp.ControlModifiers); key != nil {
			return inp.handleKey(key)
		}
		return EventIgnored
	case *tcell.EventMouse:
		return inp.handleMouse(tev)
	}
	return EventIgnored
}

func (inp *InputWidget) handleKey(ev *tcell.EventKey) EventResult {
	inp.CancelPointerCapture()
	if !inp.focused {
		return EventIgnored
	}
	if inp.Config.OnKey != nil && inp.Config.OnKey(ev) {
		return EventConsumed
	}
	shift := ev.Modifiers()&tcell.ModShift != 0
	ctrl := ev.Modifiers()&tcell.ModCtrl != 0
	if inp.wraps() {
		if k := ev.Key(); k != tcell.KeyUp && k != tcell.KeyDown {
			inp.goalCol = -1
		}
		if res, handled := inp.handleWrappedKey(ev); handled {
			return res
		}
	}

	switch ev.Key() {
	case tcell.KeyRune:
		if ev.Modifiers()&^tcell.ModShift != 0 {
			return EventIgnored
		}
		if inp.hasSelection() {
			inp.recordEdit()
			inp.deleteSelection()
			inp.groupType = inputGroupInsert
			inp.lastRune = term.KeyRune(ev)
		} else {
			inp.recordRuneInsert(term.KeyRune(ev))
		}
		inp.insertRunes([]rune{term.KeyRune(ev)})
		return EventConsumed
	case tcell.KeyEnter:
		if !shift && inp.Config.OnSubmit != nil {
			inp.Config.OnSubmit(inp.text)
		}
		return EventConsumed
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if inp.hasSelection() {
			inp.recordEdit()
			inp.deleteSelection()
		} else if inp.cursorPos > 0 {
			inp.recordDelete()
			runes := []rune(inp.text)
			newPos := inp.cursorPos - 1
			if ctrl {
				newPos = inp.wordLeft()
			}
			inp.text = string(append(runes[:newPos], runes[inp.cursorPos:]...))
			inp.cursorPos = newPos
			inp.notify()
		}
		return EventConsumed
	case tcell.KeyDelete:
		if inp.hasSelection() {
			inp.recordEdit()
			inp.deleteSelection()
		} else {
			runes := []rune(inp.text)
			if inp.cursorPos < len(runes) {
				inp.recordDelete()
				end := inp.cursorPos + 1
				if ctrl {
					end = inp.wordRight()
				}
				inp.text = string(append(runes[:inp.cursorPos], runes[end:]...))
				inp.notify()
			}
		}
		return EventConsumed
	case tcell.KeyLeft:
		inp.breakGroup()
		if shift {
			inp.startSel()
		}
		if !shift && inp.hasSelection() {
			lo, _ := inp.selRange()
			inp.cursorPos = lo
			inp.clearSel()
		} else if ctrl {
			inp.cursorPos = inp.wordLeft()
		} else if inp.cursorPos > 0 {
			inp.cursorPos--
		}
		if shift {
			inp.selEnd = inp.cursorPos
		}
		return EventConsumed
	case tcell.KeyRight:
		inp.breakGroup()
		if shift {
			inp.startSel()
		}
		if !shift && inp.hasSelection() {
			_, hi := inp.selRange()
			inp.cursorPos = hi
			inp.clearSel()
		} else if ctrl {
			inp.cursorPos = inp.wordRight()
		} else if inp.cursorPos < len([]rune(inp.text)) {
			inp.cursorPos++
		}
		if shift {
			inp.selEnd = inp.cursorPos
		}
		return EventConsumed
	case tcell.KeyHome:
		inp.breakGroup()
		if shift {
			inp.startSel()
		}
		inp.cursorPos = 0
		if shift {
			inp.selEnd = inp.cursorPos
		} else {
			inp.clearSel()
		}
		return EventConsumed
	case tcell.KeyEnd:
		inp.breakGroup()
		if shift {
			inp.startSel()
		}
		inp.cursorPos = len([]rune(inp.text))
		if shift {
			inp.selEnd = inp.cursorPos
		} else {
			inp.clearSel()
		}
		return EventConsumed
	case tcell.KeyCtrlV:
		inp.PasteClipboard()
		return EventConsumed
	case tcell.KeyCtrlA:
		inp.selectAll()
		return EventConsumed
	case tcell.KeyCtrlC:
		inp.CopySelection()
		return EventConsumed
	case tcell.KeyCtrlX:
		inp.CutSelection()
		return EventConsumed
	case tcell.KeyCtrlZ:
		if shift {
			inp.Redo()
		} else {
			inp.Undo()
		}
		return EventConsumed
	case tcell.KeyCtrlY:
		inp.Redo()
		return EventConsumed
	}
	return EventIgnored
}

func (inp *InputWidget) OwnsPointerCapture() bool               { return inp.drag.Active() || inp.actionPressed }
func (inp *InputWidget) SetPointerCaptureInvalidated(fn func()) { inp.pointerCaptureInvalidated = fn }
func (inp *InputWidget) CancelPointerCapture() bool {
	canceled := inp.drag.Cancel()
	canceled = canceled || inp.actionPressed
	inp.actionPressed = false
	if canceled && inp.pointerCaptureInvalidated != nil {
		inp.pointerCaptureInvalidated()
	}
	return canceled
}

func (inp *InputWidget) handleMouse(ev *tcell.EventMouse) EventResult {
	if inp.actionPressed {
		if ev.Buttons()&tcell.Button1 == 0 {
			inp.actionPressed = false
			return EventConsumed
		}
		return EventCaptured
	}
	mx, my := ev.Position()
	r := inp.GetRect()
	if !inp.drag.Active() && (ev.Buttons()&tcell.Button1 == 0 || mx < r.X || mx >= r.X+r.W || my < r.Y || my >= r.Y+r.H) {
		return EventIgnored
	}
	pos := inp.posAtColumn(inp.shownRunes(), mx-inp.textRect.X)
	if inp.wraps() {
		inp.goalCol = -1
		pos = inp.wrappedPosAt(mx-inp.textRect.X, my-inp.textRect.Y)
	} else if inp.drag.Active() {
		if my < inp.textRect.Y {
			pos = 0
		} else if my >= inp.textRect.Y+inp.textRect.H {
			pos = len([]rune(inp.text))
		} else if mx < inp.textRect.X {
			pos = max(inp.scrollOffset-1, 0)
		} else if mx >= inp.textRect.X+inp.textRect.W {
			pos = min(pos+1, len([]rune(inp.text)))
		}
	}
	if inp.drag.Active() {
		if anchor, end, moved := inp.drag.Extend(mx, my, pos); moved {
			inp.selStart, inp.selEnd, inp.cursorPos = anchor, end, end
			inp.lastClickTime, inp.clickCount = 0, 0
		}
		if ev.Buttons()&tcell.Button1 == 0 {
			inp.drag.Cancel()
			return EventConsumed
		}
		return EventCaptured
	}
	inp.breakGroup()
	for i, hit := range inp.ActionHits {
		if hit.Contains(mx, my) {
			if i >= len(inp.Actions) {
				return EventConsumed
			}
			inp.actionPressed = true
			if inp.Actions[i].OnClick != nil {
				inp.Actions[i].OnClick()
			}
			if inp.actionPressed {
				return EventCaptured
			}
			return EventConsumed
		}
	}
	now := time.Now().UnixMilli()
	if now-inp.lastClickTime < 400 && pos == inp.lastClickPos {
		inp.clickCount++
	} else {
		inp.clickCount = 1
	}
	inp.lastClickTime, inp.lastClickPos = now, pos
	if inp.clickCount == 2 {
		inp.selectWordAt(pos)
	} else {
		inp.cursorPos = pos
		inp.clearSel()
	}
	inp.drag.Begin(mx, my, inp.cursorPos)
	return EventCaptured
}

// selection helpers

// HasSelection reports whether the input has selected text.
func (inp *InputWidget) HasSelection() bool { return inp.hasSelection() }

// SelectAll selects the whole text.
func (inp *InputWidget) SelectAll() { inp.selectAll() }

func (inp *InputWidget) hasSelection() bool {
	return inp.selStart >= 0 && inp.selStart != inp.selEnd
}

func (inp *InputWidget) selRange() (int, int) {
	if inp.selStart < inp.selEnd {
		return inp.selStart, inp.selEnd
	}
	return inp.selEnd, inp.selStart
}

func (inp *InputWidget) clearSel() {
	inp.selStart = -1
	inp.selEnd = -1
}

func (inp *InputWidget) startSel() {
	if !inp.hasSelection() {
		inp.selStart = inp.cursorPos
		inp.selEnd = inp.cursorPos
	}
}

func (inp *InputWidget) deleteSelection() {
	lo, hi := inp.selRange()
	runes := []rune(inp.text)
	if lo > len(runes) {
		lo = len(runes)
	}
	if hi > len(runes) {
		hi = len(runes)
	}
	inp.text = string(append(runes[:lo], runes[hi:]...))
	inp.cursorPos = lo
	inp.clearSel()
	inp.notify()
}

func (inp *InputWidget) pushUndo(snap inputSnapshot) {
	if len(inp.undoStack) > 0 {
		top := inp.undoStack[len(inp.undoStack)-1]
		if top.text == snap.text && top.pos == snap.pos {
			return
		}
	}
	inp.undoStack = append(inp.undoStack, snap)
	if len(inp.undoStack) > maxInputUndo {
		inp.undoStack = inp.undoStack[len(inp.undoStack)-maxInputUndo:]
	}
	inp.redoStack = nil
}

func (inp *InputWidget) breakGroup() {
	inp.groupType = inputGroupNone
	inp.lastRune = 0
}

func (inp *InputWidget) recordEdit() {
	inp.pushUndo(inputSnapshot{text: inp.text, pos: inp.cursorPos})
	inp.breakGroup()
}

func (inp *InputWidget) recordRuneInsert(r rune) {
	if (r == ' ' || r == '\t') && inp.lastRune != ' ' && inp.lastRune != '\t' {
		inp.breakGroup()
	}
	if inp.groupType != inputGroupInsert {
		inp.pushUndo(inputSnapshot{text: inp.text, pos: inp.cursorPos})
		inp.groupType = inputGroupInsert
	}
	inp.lastRune = r
}

func (inp *InputWidget) recordDelete() {
	if inp.groupType != inputGroupDelete {
		inp.pushUndo(inputSnapshot{text: inp.text, pos: inp.cursorPos})
		inp.groupType = inputGroupDelete
		inp.lastRune = 0
	}
}

func (inp *InputWidget) Undo() bool {
	inp.breakGroup()
	if len(inp.undoStack) == 0 {
		return false
	}
	curr := inputSnapshot{text: inp.text, pos: inp.cursorPos}
	inp.redoStack = append(inp.redoStack, curr)
	if len(inp.redoStack) > maxInputUndo {
		inp.redoStack = inp.redoStack[len(inp.redoStack)-maxInputUndo:]
	}

	snap := inp.undoStack[len(inp.undoStack)-1]
	inp.undoStack = inp.undoStack[:len(inp.undoStack)-1]

	inp.text = snap.text
	runes := []rune(inp.text)
	inp.cursorPos = snap.pos
	if inp.cursorPos < 0 {
		inp.cursorPos = 0
	} else if inp.cursorPos > len(runes) {
		inp.cursorPos = len(runes)
	}
	inp.clearSel()
	inp.goalCol = -1
	inp.notify()
	return true
}

func (inp *InputWidget) Redo() bool {
	inp.breakGroup()
	if len(inp.redoStack) == 0 {
		return false
	}
	curr := inputSnapshot{text: inp.text, pos: inp.cursorPos}
	inp.undoStack = append(inp.undoStack, curr)
	if len(inp.undoStack) > maxInputUndo {
		inp.undoStack = inp.undoStack[len(inp.undoStack)-maxInputUndo:]
	}

	snap := inp.redoStack[len(inp.redoStack)-1]
	inp.redoStack = inp.redoStack[:len(inp.redoStack)-1]

	inp.text = snap.text
	runes := []rune(inp.text)
	inp.cursorPos = snap.pos
	if inp.cursorPos < 0 {
		inp.cursorPos = 0
	} else if inp.cursorPos > len(runes) {
		inp.cursorPos = len(runes)
	}
	inp.clearSel()
	inp.goalCol = -1
	inp.notify()
	return true
}

func (inp *InputWidget) selectWordAt(pos int) {
	inp.breakGroup()
	if inp.Config.Mask {
		inp.selectAll()
		return
	}
	runes := []rune(inp.text)
	if pos < 0 || pos >= len(runes) {
		return
	}
	lo, hi := pos, pos
	if isInputWordRune(runes[pos]) {
		for lo > 0 && isInputWordRune(runes[lo-1]) {
			lo--
		}
		for hi < len(runes) && isInputWordRune(runes[hi]) {
			hi++
		}
	} else if !unicode.IsSpace(runes[pos]) {
		for lo > 0 && !isInputWordRune(runes[lo-1]) && !unicode.IsSpace(runes[lo-1]) {
			lo--
		}
		for hi < len(runes) && !isInputWordRune(runes[hi]) && !unicode.IsSpace(runes[hi]) {
			hi++
		}
	} else {
		for lo > 0 && unicode.IsSpace(runes[lo-1]) {
			lo--
		}
		for hi < len(runes) && unicode.IsSpace(runes[hi]) {
			hi++
		}
	}
	inp.selStart = lo
	inp.selEnd = hi
	inp.cursorPos = hi
}

func (inp *InputWidget) selectAll() {
	inp.breakGroup()
	runes := []rune(inp.text)
	if len(runes) == 0 {
		return
	}
	inp.selStart = 0
	inp.selEnd = len(runes)
	inp.cursorPos = len(runes)
}

// CopySelection copies the selected text to the clipboard. It does nothing
// when there is no selection or the input is masked.
func (inp *InputWidget) CopySelection() {
	if !inp.hasSelection() || inp.Config.Mask {
		return
	}
	lo, hi := inp.selRange()
	runes := []rune(inp.text)
	clipboard.Set(string(runes[lo:hi]))
}

// CutSelection copies the selected text to the clipboard and removes it from
// the input. It does nothing when there is no selection or the input is
// masked.
func (inp *InputWidget) CutSelection() {
	if !inp.hasSelection() || inp.Config.Mask {
		return
	}
	inp.CopySelection()
	inp.recordEdit()
	inp.deleteSelection()
}

// word navigation

func (inp *InputWidget) wordLeft() int {
	if inp.Config.Mask {
		return 0
	}
	runes := []rune(inp.text)
	pos := inp.cursorPos - 1
	if pos >= len(runes) {
		pos = len(runes) - 1
	}
	if pos < 0 {
		return 0
	}
	if unicode.IsSpace(runes[pos]) {
		for pos > 0 && unicode.IsSpace(runes[pos-1]) {
			pos--
		}
	} else if isInputWordRune(runes[pos]) {
		for pos > 0 && isInputWordRune(runes[pos-1]) {
			pos--
		}
	} else {
		for pos > 0 && !isInputWordRune(runes[pos-1]) && !unicode.IsSpace(runes[pos-1]) {
			pos--
		}
	}
	return pos
}

func (inp *InputWidget) wordRight() int {
	if inp.Config.Mask {
		return len([]rune(inp.text))
	}
	runes := []rune(inp.text)
	pos := inp.cursorPos
	if pos >= len(runes) {
		return len(runes)
	}
	if unicode.IsSpace(runes[pos]) {
		for pos < len(runes) && unicode.IsSpace(runes[pos]) {
			pos++
		}
	} else if isInputWordRune(runes[pos]) {
		for pos < len(runes) && isInputWordRune(runes[pos]) {
			pos++
		}
	} else {
		for pos < len(runes) && !isInputWordRune(runes[pos]) && !unicode.IsSpace(runes[pos]) {
			pos++
		}
	}
	return pos
}

func isInputWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func (inp *InputWidget) notify() {
	inp.CancelPointerCapture()
	if inp.Config.OnChange != nil {
		inp.Config.OnChange(inp.text)
	}
}
