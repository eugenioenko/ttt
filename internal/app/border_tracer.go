package app

import (
	"math"
	"math/rand"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/render"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

type borderTracerTick struct{ tracer *borderTracer }

type borderPos struct{ x, y int }

type borderPaint struct {
	pos  borderPos
	orig term.Cell
}

var borderDirs = [4]borderPos{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}

// Bit i is set when the glyph reaches the cell edge in borderDirs[i].
var borderLinks = func() map[rune]int {
	links := map[rune]int{}
	for mask, glyphs := range map[int]string{
		0b1010: "─━═", 0b0101: "│┃║",
		0b0110: "┌╭┏╔", 0b1100: "┐╮┓╗", 0b0011: "└╰┗╚", 0b1001: "┘╯┛╝",
		0b1110: "┬┳╦", 0b1011: "┴┻╩", 0b0111: "├┣╠", 0b1101: "┤┫╣",
		0b1111: "┼╋╬",
	} {
		for _, ch := range glyphs {
			links[ch] = mask
		}
	}
	return links
}()

type borderTracerOptions struct {
	delayMS int
	length  int
	rgb     bool
	text    bool
}

type borderTracer struct {
	borderTracerOptions
	dir     int
	hue     float64
	trail   []borderPos
	painted []borderPaint
	timer   *time.Timer
}

func (a *App) startBorderTracer(opts borderTracerOptions) {
	a.stopBorderTracer()
	a.borderTracerOptions = opts
	a.borderTracer = &borderTracer{borderTracerOptions: opts, dir: 1}
	if a.Screen != nil {
		a.borderTracer.schedule(a.Screen)
	}
}

func (a *App) stopBorderTracer() {
	if a.borderTracer != nil && a.borderTracer.timer != nil {
		a.borderTracer.timer.Stop()
	}
	a.borderTracer = nil
}

func (t *borderTracer) schedule(screen *term.TcellScreen) {
	t.timer = time.AfterFunc(time.Duration(t.delayMS)*time.Millisecond, func() {
		_ = screen.PostEvent(tcell.NewEventInterrupt(&borderTracerTick{tracer: t}))
	})
}

func borderLinksAt(cells [][]term.Cell, p borderPos) int {
	if p.y < 0 || p.y >= len(cells) || p.x < 0 || p.x >= len(cells[p.y]) {
		return 0
	}
	c := cells[p.y][p.x]
	switch c.Style {
	case term.StyleBorder, term.StyleBorderActive, term.StyleBorderHover:
		if !c.Direct {
			return borderLinks[c.Ch]
		}
	}
	return 0
}

func borderExits(cells [][]term.Cell, p borderPos) []int {
	var exits []int
	links := borderLinksAt(cells, p)
	for d, delta := range borderDirs {
		next := borderPos{p.x + delta.x, p.y + delta.y}
		if links&(1<<d) != 0 && borderLinksAt(cells, next)&(1<<((d+2)%4)) != 0 {
			exits = append(exits, d)
		}
	}
	return exits
}

func (t *borderTracer) step(cells [][]term.Cell) {
	if len(t.trail) == 0 || len(borderExits(cells, t.trail[0])) == 0 {
		t.trail = t.trail[:0]
		for y := range cells {
			for x := range cells[y] {
				if p := (borderPos{x, y}); len(borderExits(cells, p)) >= 2 {
					t.trail = append(t.trail, p)
					return
				}
			}
		}
		return
	}
	head := t.trail[0]
	back := (t.dir + 2) % 4
	var forward []int
	for _, d := range borderExits(cells, head) {
		if d != back {
			forward = append(forward, d)
		}
	}
	if len(forward) > 0 {
		t.dir = forward[rand.Intn(len(forward))]
	} else {
		t.dir = back
	}
	delta := borderDirs[t.dir]
	t.trail = append([]borderPos{{head.x + delta.x, head.y + delta.y}}, t.trail...)
	if len(t.trail) > t.length {
		t.trail = t.trail[:t.length]
	}
}

const (
	borderTracerHueStep     = 6
	borderTracerMinTextWave = 20
)

func hueColor(hue float64) term.DirectColor {
	channel := func(offset float64) byte {
		k := math.Mod(offset+hue/60, 6)
		return byte(255 * (1 - max(0, min(k, 4-k, 1))))
	}
	return term.DirectColor{R: channel(5), G: channel(3), B: channel(1), Set: true}
}

func (t *borderTracer) paint(cells [][]term.Cell, set func(x, y int, c term.Cell)) {
	t.painted = t.painted[:0]
	seen := make(map[borderPos]bool, len(t.trail))
	for i, p := range t.trail {
		if seen[p] || borderLinksAt(cells, p) == 0 {
			continue
		}
		seen[p] = true
		orig := cells[p.y][p.x]
		t.painted = append(t.painted, borderPaint{p, orig})
		lit := t.light(orig, t.hue+360*(1-float64(i)/float64(t.length)))
		lit.Bold = lit.Bold || t.rgb
		set(p.x, p.y, lit)
	}
	if t.text {
		t.paintText(cells, set)
	}
}

func (t *borderTracer) light(c term.Cell, hue float64) term.Cell {
	if t.rgb {
		c.Fg = hueColor(hue)
		return c
	}
	if c.BgStyle == 0 {
		c.BgStyle = c.Style
	}
	c.Style = term.StyleBorderActive
	return c
}

func (t *borderTracer) paintText(cells [][]term.Cell, set func(x, y int, c term.Cell)) {
	// A short wave would flash the whole screen in unison.
	wave := max(t.length, borderTracerMinTextWave)
	for y, row := range cells {
		for x, orig := range row {
			if !t.lightsText(orig) {
				continue
			}
			position := (x + 2*y) % wave
			hue := math.Mod(t.hue+360*(1-float64(position)/float64(wave)), 360)
			if !t.rgb && hue >= 180 {
				continue
			}
			t.painted = append(t.painted, borderPaint{borderPos{x, y}, orig})
			set(x, y, t.light(orig, hue))
		}
	}
}

func (t *borderTracer) lightsText(c term.Cell) bool {
	if c.Ch <= ' ' || (c.Ch >= '\u2500' && c.Ch <= '\u259f') {
		return false
	}
	// Recoloring a hidden cell would reveal masked text.
	if c.Style == term.StyleHide || c.Attrs&(term.CellAttrHide|term.CellAttrReverse) != 0 {
		return false
	}
	if c.Direct {
		return t.rgb && (!c.Fg.Set || c.Fg != c.Bg)
	}
	return true
}

func (t *borderTracer) paintFrame(cells [][]term.Cell) {
	t.paint(cells, func(x, y int, c term.Cell) { cells[y][x] = c })
}

func (t *borderTracer) tick(renderer *render.Renderer, screen *term.TcellScreen) {
	cells := renderer.Frame()
	set := func(x, y int, c term.Cell) { renderer.Patch(screen, x, y, c) }
	for _, p := range t.painted {
		if p.pos.y < len(cells) && p.pos.x < len(cells[p.pos.y]) {
			set(p.pos.x, p.pos.y, p.orig)
		}
	}
	t.step(cells)
	t.hue = math.Mod(t.hue+borderTracerHueStep, 360)
	t.paint(cells, set)
	screen.Show()
}
