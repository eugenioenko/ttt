package term

import (
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/internal/textwidth"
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
	graphemeModeSaved    bool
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
	return <-t.scr.EventQ()
}

// DetectTextWidthMode measures how the terminal advances over Bengali clusters,
// with probes drawn on rows 2 and 3 that the next full repaint overwrites. A
// terminal that advances per character has mode 2027 turned off (restored by
// Fini): Ghostty otherwise drops the width of some marks inside a cluster. A
// terminal that does not answer stays Off.
func (t *TcellScreen) DetectTextWidthMode(timeout time.Duration) <-chan textwidth.Mode {
	out := make(chan textwidth.Mode, 1)
	if _, h := t.Size(); t.osc == nil || h < 3 {
		out <- textwidth.Off
		return out
	}
	t.graphemeModeSaved = true
	go func() {
		out <- t.probeTextWidthMode(timeout)
	}()
	return out
}

// The probes avoid row 1: tcell reads CSI 1;m R as a modified F3 key.
func (t *TcellScreen) probeTextWidthMode(timeout time.Duration) textwidth.Mode {
	cluster := <-t.osc.QueryCursor("\x1b[?2027s\x1b[2;1H\u0995\u09bf", 2, timeout)
	if cluster.Err != nil {
		return textwidth.Off
	}
	if cluster.Col != 2 {
		if tty, ok := t.scr.Tty(); ok {
			_, _ = io.WriteString(tty, "\x1b[?2027l")
		}
		return textwidth.PerCharacter
	}
	conjunct := <-t.osc.QueryCursor("\x1b[3;1H\u0995\u09cd\u09a4", 3, timeout)
	if conjunct.Err == nil && conjunct.Col == 2 {
		return textwidth.Clusters
	}
	return textwidth.ClustersWithoutConjuncts
}

// Sync repaints every cell, replacing whatever the terminal shows.
func (t *TcellScreen) Sync() {
	t.scr.Sync()
}

func (t *TcellScreen) Fini() {
	if t.osc != nil {
		t.osc.BeginShutdown()
	}
	if t.graphemeModeSaved {
		if tty, ok := t.scr.Tty(); ok {
			_, _ = io.WriteString(tty, "\x1b[?2027r")
		}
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
