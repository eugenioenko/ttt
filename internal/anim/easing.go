package anim

import (
	"math"
	"slices"
)

// Easing maps linear progress in [0, 1] to eased progress. It must return 0
// at 0 and 1 at 1; values in between may overshoot.
type Easing func(t float64) float64

func Linear(t float64) float64 { return t }

func InQuad(t float64) float64    { return t * t }
func OutQuad(t float64) float64   { return 1 - (1-t)*(1-t) }
func InOutQuad(t float64) float64 { return inOut(t, InQuad) }

func InCubic(t float64) float64    { return t * t * t }
func OutCubic(t float64) float64   { return 1 - math.Pow(1-t, 3) }
func InOutCubic(t float64) float64 { return inOut(t, InCubic) }

func InSine(t float64) float64    { return 1 - math.Cos(t*math.Pi/2) }
func OutSine(t float64) float64   { return math.Sin(t * math.Pi / 2) }
func InOutSine(t float64) float64 { return -(math.Cos(math.Pi*t) - 1) / 2 }

func OutBack(t float64) float64 {
	const c1 = 1.70158
	const c3 = c1 + 1
	return 1 + c3*math.Pow(t-1, 3) + c1*math.Pow(t-1, 2)
}

func inOut(t float64, in Easing) float64 {
	if t < 0.5 {
		return in(2*t) / 2
	}
	return 1 - in(2-2*t)/2
}

// Steps jumps through n equal steps, each held for 1/n of the duration, so a
// looping 0..n animation counts frames, as a spinner does.
func Steps(n int) Easing {
	if n < 1 {
		n = 1
	}
	return func(t float64) float64 {
		if t >= 1 {
			return 1
		}
		return math.Floor(t*float64(n)) / float64(n)
	}
}

// CubicBezier is the CSS cubic-bezier() timing function with control points
// (x1, y1) and (x2, y2). x1 and x2 are clamped to [0, 1] so the curve stays a
// function of time.
func CubicBezier(x1, y1, x2, y2 float64) Easing {
	x1, x2 = clamp01(x1), clamp01(x2)
	bez := func(t, p1, p2 float64) float64 {
		u := 1 - t
		return 3*u*u*t*p1 + 3*u*t*t*p2 + t*t*t
	}
	slope := func(t, p1, p2 float64) float64 {
		u := 1 - t
		return 3*u*u*p1 + 6*u*t*(p2-p1) + 3*t*t*(1-p2)
	}
	return func(x float64) float64 {
		if x <= 0 || x >= 1 {
			return x
		}
		t := x
		for range 8 {
			d := slope(t, x1, x2)
			if math.Abs(d) < 1e-6 {
				break
			}
			t -= (bez(t, x1, x2) - x) / d
		}
		if t < 0 || t > 1 || math.Abs(bez(t, x1, x2)-x) > 1e-6 {
			lo, hi := 0.0, 1.0
			t = x
			for range 50 {
				if bez(t, x1, x2) < x {
					lo = t
				} else {
					hi = t
				}
				t = (lo + hi) / 2
			}
		}
		return bez(t, y1, y2)
	}
}

var easings = map[string]Easing{
	"linear":       Linear,
	"in-quad":      InQuad,
	"out-quad":     OutQuad,
	"in-out-quad":  InOutQuad,
	"in-cubic":     InCubic,
	"out-cubic":    OutCubic,
	"in-out-cubic": InOutCubic,
	"in-sine":      InSine,
	"out-sine":     OutSine,
	"in-out-sine":  InOutSine,
	"out-back":     OutBack,
}

// EasingByName looks up a named easing; names are part of the plugin API.
func EasingByName(name string) (Easing, bool) {
	e, ok := easings[name]
	return e, ok
}

func EasingNames() []string {
	names := make([]string, 0, len(easings))
	for name := range easings {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func Lerp(from, to, t float64) float64 { return from + (to-from)*t }

func clamp01(v float64) float64 { return min(max(v, 0), 1) }
