package app

import (
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
)

const ThemeTransitionDuration = 250 * time.Millisecond

const themeFadeScale = 1000

// themeFade blends the screen's style map from the previous theme to the new
// one. Cells hold style slots, not colors, so every frame of the fade also
// clears the renderer to repaint them.
type themeFade struct {
	from, to   term.StyleMap
	transition widgets.Transition
	active     bool
}

// fadeThemeFrom starts a fade from the colors that were on screen before a
// theme was applied. Call it after installing the new style map.
func (a *App) fadeThemeFrom(from term.StyleMap) {
	if a.Screen == nil || !widgets.TransitionsEnabled() {
		a.themeFade.active = false
		return
	}
	to := a.Screen.GetStyleMap()
	// ApplySettings reapplies the theme on every settings change.
	if from == to {
		return
	}
	a.themeFade = themeFade{from: tokenSlotsFromDefault(from), to: to, active: true}
	a.themeFade.transition.Start(0, themeFadeScale, ThemeTransitionDuration)
	a.Screen.SetStyleMap(a.themeFade.from)
}

// stepThemeFade installs this frame's blend; it runs before the renderer
// writes the frame.
func (a *App) stepThemeFade() {
	f := &a.themeFade
	if !f.active || a.Screen == nil {
		return
	}
	if p, ok := f.transition.Value(); ok {
		a.Screen.SetStyleMap(blendStyleMaps(&f.from, &f.to, p))
	} else {
		a.Screen.SetStyleMap(f.to)
		f.active = false
	}
	if a.Renderer != nil {
		a.Renderer.Clear()
	}
}

// tokenSlotsFromDefault starts every syntax token slot from the previous
// theme's default text. Token slots are numbered per theme, so the previous
// theme's slot i colors other scopes than the new theme's slot i; fading from
// it would flash unrelated syntax colors.
func tokenSlotsFromDefault(m term.StyleMap) term.StyleMap {
	for i := int(term.TokenStyle(0)); i < len(m); i++ {
		m[i] = m[term.StyleDefault]
	}
	return m
}

func blendStyleMaps(from, to *term.StyleMap, progress int) term.StyleMap {
	var m term.StyleMap
	for i := range m {
		s := to[i]
		s = s.Foreground(blendColor(from[i].GetForeground(), to[i].GetForeground(), progress))
		s = s.Background(blendColor(from[i].GetBackground(), to[i].GetBackground(), progress))
		m[i] = s
	}
	return m
}

// blendColor mixes two colors in RGB. A default or unset color cannot be
// mixed, so it switches halfway through.
func blendColor(from, to color.Color, progress int) color.Color {
	fr, fg, fb := from.RGB()
	tr, tg, tb := to.RGB()
	if !from.Valid() || !to.Valid() || fr < 0 || tr < 0 {
		if progress*2 < themeFadeScale {
			return from
		}
		return to
	}
	mix := func(a, b int32) int32 {
		return a + (b-a)*int32(progress)/themeFadeScale
	}
	return tcell.NewRGBColor(mix(fr, tr), mix(fg, tg), mix(fb, tb))
}
