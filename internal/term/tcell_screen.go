package term

import (
	"fmt"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/gdamore/tcell/v3"
)

const StyleCount = styleCount

type StyleMap [StyleCount]tcell.Style

func DefaultStyleMap() StyleMap {
	var m StyleMap
	for i := range m {
		m[i] = tcell.StyleDefault
	}
	m[StyleSelection] = tcell.StyleDefault.Reverse(true)
	m[StyleReverse] = tcell.StyleDefault.Reverse(true)
	return m
}

// TcellScreen implements the Screen interface using tcell.
type TcellScreen struct {
	scr      tcell.Screen
	osc      *OSCReader
	styleMap StyleMap
	// Called on every mouse event; only a change is written to the tty.
	pointerShape         string
	pointerShapesEnabled bool
	// Set when the screen was created with ModifierHoldOptions.
	hold    *modifierHold
	pending []tcell.Event
}

// ReportModifierHold makes the screen deliver EventModifierHold. The screen
// must have been created with ModifierHoldOptions.
func (t *TcellScreen) ReportModifierHold() {
	t.hold = &modifierHold{}
}

// ReportsModifierHold reports whether ReportModifierHold was called.
func (t *TcellScreen) ReportsModifierHold() bool {
	return t.hold != nil
}

func NewTcellScreen() (*TcellScreen, error) {
	s, err := tcell.NewScreen()
	if err != nil {
		return nil, err
	}
	if err := s.Init(); err != nil {
		return nil, err
	}
	s.EnableMouse()
	s.EnablePaste()
	s.EnableFocus()
	return &TcellScreen{scr: s, styleMap: DefaultStyleMap(), pointerShapesEnabled: true}, nil
}

// NewTerminfoScreenFromTty initializes a tcell screen using tty while routing
// replies to registered OSC 4/10/11 queries away from the keyboard input stream.
func NewTerminfoScreenFromTty(tty tcell.Tty, opts ...tcell.TerminfoScreenOption) (*TcellScreen, *OSCReader, error) {
	osc := NewOSCReader(tty)
	s, err := tcell.NewTerminfoScreenFromTty(OSCTty{Tty: tty, Reader: osc}, opts...)
	if err != nil {
		return nil, nil, err
	}
	if err := s.Init(); err != nil {
		return nil, nil, err
	}
	s.EnableMouse()
	s.EnablePaste()
	s.EnableFocus()
	return &TcellScreen{scr: s, osc: osc, styleMap: DefaultStyleMap(), pointerShapesEnabled: true}, osc, nil
}

func NewTcellScreenFrom(s tcell.Screen) *TcellScreen {
	return &TcellScreen{scr: s, styleMap: DefaultStyleMap(), pointerShapesEnabled: true}
}

func (t *TcellScreen) SetStyleMap(m StyleMap) {
	t.styleMap = m
}

func (t *TcellScreen) GetStyleMap() StyleMap {
	return t.styleMap
}

func (t *TcellScreen) HasDefaultForeground(style Style) bool {
	return t.styleMap[style].GetForeground() == t.styleMap[StyleDefault].GetForeground()
}

func (t *TcellScreen) Size() (w, h int) {
	return t.scr.Size()
}

func (t *TcellScreen) SetCell(x, y int, c Cell) {
	if c.Direct {
		s := tcell.StyleDefault
		if c.Fg.Set {
			s = s.Foreground(tcell.NewRGBColor(int32(c.Fg.R), int32(c.Fg.G), int32(c.Fg.B)))
		}
		if c.Bg.Set {
			s = s.Background(tcell.NewRGBColor(int32(c.Bg.R), int32(c.Bg.G), int32(c.Bg.B)))
		}
		if c.Attrs&CellAttrBold != 0 {
			s = s.Bold(true)
		}
		if c.Attrs&CellAttrUnderline != 0 {
			s = s.Underline(true)
		}
		if c.Attrs&CellAttrItalic != 0 {
			s = s.Italic(true)
		}
		if c.Attrs&CellAttrReverse != 0 {
			s = s.Reverse(true)
		}
		if c.Attrs&CellAttrBlink != 0 {
			s = s.Blink(true)
		}
		if c.Link != (Hyperlink{}) {
			s = s.Url(c.Link.URL()).UrlId(c.Link.ID())
		}
		t.scr.Put(x, y, c.text(), s)
		return
	}
	s := t.styleMap[c.Style]
	if c.BgStyle != 0 {
		bgStyle := t.styleMap[c.BgStyle]
		bg := bgStyle.GetBackground()
		s = tcell.StyleDefault. //nolint:staticcheck // Attributes is deprecated but individual calls don't replicate the exact reset-and-copy semantics
					Foreground(s.GetForeground()).
					Background(bg).
					Attributes(s.GetAttributes())
		if bgStyle.HasReverse() {
			s = s.Reverse(true)
		}
	}
	if c.Fg.Set {
		s = s.Foreground(tcell.NewRGBColor(int32(c.Fg.R), int32(c.Fg.G), int32(c.Fg.B)))
	}
	if c.Attrs&CellAttrReverse != 0 {
		s = s.Reverse(true)
	}
	if c.UlStyle != 0 {
		us := t.styleMap[c.UlStyle]
		ulStyle := us.GetUnderlineStyle()
		ulColor := us.GetUnderlineColor()
		if ulStyle == tcell.UnderlineStyleNone {
			// The style carries no underline of its own (e.g. a plain colour
			// style a plugin passed for a diagnostic). Still draw a squiggle:
			// force curly, coloured by the style's foreground.
			ulStyle = tcell.UnderlineStyleCurly
			if fg := us.GetForeground(); fg != tcell.ColorDefault {
				ulColor = fg
			}
		}
		s = s.Underline(ulStyle, ulColor)
	}
	if c.Underline {
		s = s.Underline(true)
	}
	if c.Bold {
		s = s.Bold(true)
	}
	if c.Attrs&CellAttrHide != 0 || c.Style == StyleHide {
		reverse := s.HasReverse()
		bg := s.GetBackground()
		if reverse {
			bg = s.GetForeground()
		}
		s = tcell.StyleDefault.Foreground(bg).Background(bg)
		if bg == tcell.ColorDefault {
			// The terminal's default background has no RGB value to use as a
			// foreground. Blank every occupied column, preserving reverse when
			// the displayed background is the terminal's default foreground.
			s = s.Reverse(reverse)
			t.scr.Put(x, y, " ", s)
			if textwidth.GraphemeWidth(c.text()) == 2 {
				t.scr.Put(x+1, y, " ", s)
			}
			return
		}
	}
	if c.Link != (Hyperlink{}) {
		s = s.Url(c.Link.URL()).UrlId(c.Link.ID())
	}
	t.scr.Put(x, y, c.text(), s)
}

func (c Cell) text() string {
	if c.Text != "" {
		return c.Text
	}
	return runeString(c.Ch)
}

func (t *TcellScreen) Show() {
	t.scr.Show()
}

func (t *TcellScreen) Clear() {
	t.scr.Clear()
}

// PollEvent blocks until the next event is available. tcell v3 replaced
// PollEvent with a plain event channel; receiving from it after Fini
// (closed channel) yields nil, matching v2 PollEvent semantics.
func (t *TcellScreen) PollEvent() tcell.Event {
	for {
		if ev := t.nextPending(); ev != nil {
			return ev
		}
		ev := <-t.scr.EventQ()
		if t.hold == nil || ev == nil {
			return ev
		}
		t.pending = t.hold.translate(ev)
	}
}

// TryPollEvent returns the next queued event, or nil when none is waiting.
func (t *TcellScreen) TryPollEvent() tcell.Event {
	for {
		if ev := t.nextPending(); ev != nil {
			return ev
		}
		select {
		case ev := <-t.scr.EventQ():
			if t.hold == nil || ev == nil {
				return ev
			}
			t.pending = t.hold.translate(ev)
		default:
			return nil
		}
	}
}

func (t *TcellScreen) nextPending() tcell.Event {
	if len(t.pending) == 0 {
		return nil
	}
	ev := t.pending[0]
	t.pending = t.pending[1:]
	return ev
}

func (t *TcellScreen) Fini() {
	if t.osc != nil {
		t.osc.BeginShutdown()
	}
	if t.pointerShapesEnabled && t.pointerShape != "" && t.pointerShape != "default" {
		t.SetPointerShape("default")
	}
	t.scr.Fini()
}

func (t *TcellScreen) ShowCursor(x, y int) {
	t.scr.ShowCursor(x, y)
}

func (t *TcellScreen) HideCursor() {
	t.scr.HideCursor()
}

var cursorStyleMap = map[CursorStyle]tcell.CursorStyle{
	CursorStyleBlinkingBar:       tcell.CursorStyleBlinkingBar,
	CursorStyleSteadyBar:         tcell.CursorStyleSteadyBar,
	CursorStyleBlinkingBlock:     tcell.CursorStyleBlinkingBlock,
	CursorStyleSteadyBlock:       tcell.CursorStyleSteadyBlock,
	CursorStyleBlinkingUnderline: tcell.CursorStyleBlinkingUnderline,
	CursorStyleSteadyUnderline:   tcell.CursorStyleSteadyUnderline,
}

func (t *TcellScreen) SetCursorStyle(style CursorStyle) {
	if cs, ok := cursorStyleMap[style]; ok {
		t.scr.SetCursorStyle(cs)
	}
}

// SetPointerShape writes OSC 22 straight to the tty: tcell has no API for it.
// Terminals without support drop the sequence.
func (t *TcellScreen) SetPointerShape(shape string) {
	if !t.pointerShapesEnabled {
		return
	}
	if shape == t.pointerShape {
		return
	}
	tty, ok := t.scr.Tty()
	if !ok {
		return
	}
	// Cache only a shape that reached the terminal, so a failed write is retried.
	if _, err := fmt.Fprintf(tty, "\x1b]22;%s\x1b\\", shape); err != nil {
		return
	}
	t.pointerShape = shape
}

func (t *TcellScreen) PointerShapesEnabled() bool {
	return t.pointerShapesEnabled
}

func (t *TcellScreen) SetPointerShapesEnabled(enabled bool) {
	if t.pointerShapesEnabled == enabled {
		return
	}
	t.pointerShapesEnabled = enabled
	if !enabled {
		// When changing enabled to disabled after ttt has already changed the pointer,
		// restore the default pointer once before suppressing subsequent writes.
		if t.pointerShape != "" && t.pointerShape != "default" {
			if tty, ok := t.scr.Tty(); ok {
				_, _ = fmt.Fprintf(tty, "\x1b]22;default\x1b\\")
			}
		}
		// Reset cached pointerShape so that re-enabling will not be suppressed
		// by a stale cache value matching the current shape.
		t.pointerShape = ""
	}
}

// PostEvent injects an event into the screen's event queue (tcell v3 has no
// PostEvent; the queue channel is written directly). The send is non-blocking:
// PostEvent is occasionally called from the event-loop goroutine itself (e.g.
// plugin redraw requests), which also drains this queue, so a blocking send
// on a full queue would deadlock. When the queue is full the event is
// delivered from a goroutine instead of being dropped — async wakeups must
// never be lost.
//
// Fini closes the queue, and a send on a closed channel panics even inside a
// select with a default case. Async posters (PTY output, LSP, file watcher)
// can race shutdown, so both send paths recover and drop the event instead.
// The error result is always nil; it is retained for event-poster interfaces.
func (t *TcellScreen) PostEvent(ev tcell.Event) error {
	defer func() { _ = recover() }()
	q := t.scr.EventQ()
	select {
	case q <- ev:
	default:
		go func() {
			defer func() { _ = recover() }()
			q <- ev
		}()
	}
	return nil
}

// GetContent returns the cell contents at (x, y). tcell v3 replaced
// GetContent (rune-based) with Get (string-based).
func (t *TcellScreen) GetContent(x, y int) (string, tcell.Style, int) {
	return t.scr.Get(x, y)
}

func (t *TcellScreen) Tty() (tcell.Tty, bool) {
	return t.scr.Tty()
}

// tcell drops all locks on resize, so the image layer re-asserts them every frame.
func (t *TcellScreen) LockRegion(x, y, w, h int, lock bool) {
	t.scr.LockRegion(x, y, w, h, lock)
}

var asciiStrings = func() (out [utf8.RuneSelf]string) {
	for r := range out {
		out[r] = string(rune(r))
	}
	return out
}()

// runeString avoids tcell's SetContent, which allocates a string for every
// changed cell; a scroll changes thousands of them.
func runeString(r rune) string {
	if r >= 0 && r < utf8.RuneSelf {
		return asciiStrings[r]
	}
	return string(r)
}
