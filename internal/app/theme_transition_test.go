package app

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/render"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
)

func styleMapWith(fg, bg tcell.Color, token tcell.Color) term.StyleMap {
	m := term.DefaultStyleMap()
	m[term.StyleDefault] = tcell.StyleDefault.Foreground(fg).Background(bg)
	m[term.StyleBorder] = tcell.StyleDefault.Foreground(fg)
	m[term.TokenStyle(0)] = tcell.StyleDefault.Foreground(token).Background(bg)
	return m
}

func TestThemeFadeBlendsThenSettles(t *testing.T) {
	now := time.Unix(0, 0)
	restore := widgets.SetAnimationClock(func() time.Time { return now })
	widgets.SetTransitionsEnabled(true)
	t.Cleanup(func() {
		restore()
		widgets.SetTransitionsEnabled(false)
		widgets.TakeAnimationRequest()
	})

	black, white := tcell.NewRGBColor(0, 0, 0), tcell.NewRGBColor(200, 200, 200)
	green := tcell.NewRGBColor(0, 200, 0)
	dark := styleMapWith(white, black, green)
	light := styleMapWith(black, white, tcell.NewRGBColor(0, 0, 200))

	a := &App{Screen: term.NewTcellScreenFrom(term.NewSimScreen()), Renderer: &render.Renderer{}}
	a.Screen.SetStyleMap(dark)
	shown := a.Screen.GetStyleMap()
	a.Screen.SetStyleMap(light)
	a.fadeThemeFrom(shown)

	if tr, _, _ := a.Screen.GetStyleMap()[term.TokenStyle(0)].GetForeground().RGB(); tr != 200 {
		t.Fatal("token slots should start from the old default text, not the old slot's color")
	}

	now = now.Add(ThemeTransitionDuration / 2)
	widgets.BeginAnimationFrame()
	a.stepThemeFade()
	r, _, _ := a.Screen.GetStyleMap()[term.StyleDefault].GetBackground().RGB()
	if r <= 0 || r >= 200 {
		t.Fatalf("mid-fade background red = %d, want between the two themes", r)
	}

	now = now.Add(ThemeTransitionDuration)
	widgets.BeginAnimationFrame()
	a.stepThemeFade()
	if a.Screen.GetStyleMap() != light || a.themeFade.active {
		t.Fatal("the fade should settle on the new theme exactly")
	}
}

func TestThemeAppliesAtOnceWithoutTransitions(t *testing.T) {
	a := &App{Screen: term.NewTcellScreenFrom(term.NewSimScreen()), Renderer: &render.Renderer{}}
	from := styleMapWith(color.White, color.Black, color.Red)
	to := styleMapWith(color.Black, color.White, color.Blue)
	a.Screen.SetStyleMap(to)
	a.fadeThemeFrom(from)
	if a.themeFade.active || a.Screen.GetStyleMap() != to {
		t.Fatal("simulated screens and tests must switch themes at once")
	}
}

func TestBlendColorSwitchesUnmixableColorsHalfway(t *testing.T) {
	rgb := tcell.NewRGBColor(10, 10, 10)
	if blendColor(tcell.ColorDefault, rgb, themeFadeScale/4) != tcell.ColorDefault {
		t.Fatal("before halfway an unmixable color keeps the old value")
	}
	if blendColor(tcell.ColorDefault, rgb, themeFadeScale*3/4) != rgb {
		t.Fatal("after halfway an unmixable color takes the new value")
	}
}
