package anim

import (
	"math"
	"testing"
)

func TestNamedEasingsHitTheirEndpoints(t *testing.T) {
	for _, name := range EasingNames() {
		ease, ok := EasingByName(name)
		if !ok {
			t.Fatalf("%s listed but not found", name)
		}
		if !near(ease(0), 0) || !near(ease(1), 1) {
			t.Errorf("%s: ease(0)=%v ease(1)=%v, want 0 and 1", name, ease(0), ease(1))
		}
	}
	if _, ok := EasingByName("bounce-forever"); ok {
		t.Fatal("unknown names must not resolve")
	}
}

func TestInOutIsSymmetric(t *testing.T) {
	for _, ease := range []Easing{InOutQuad, InOutCubic, InOutSine} {
		if !near(ease(0.5), 0.5) || !near(ease(0.25)+ease(0.75), 1) {
			t.Errorf("in-out easing is not symmetric: %v %v", ease(0.25), ease(0.75))
		}
	}
}

func TestSteps(t *testing.T) {
	s := Steps(4)
	for _, c := range []struct{ t, want float64 }{{0, 0}, {0.24, 0}, {0.25, 0.25}, {0.99, 0.75}, {1, 1}} {
		if got := s(c.t); !near(got, c.want) {
			t.Errorf("Steps(4)(%v) = %v, want %v", c.t, got, c.want)
		}
	}
}

func TestCubicBezierMatchesKnownCurves(t *testing.T) {
	linear := CubicBezier(0, 0, 1, 1)
	ease := CubicBezier(0.25, 0.1, 0.25, 1)
	for i := 0; i <= 20; i++ {
		x := float64(i) / 20
		if got := linear(x); math.Abs(got-x) > 1e-6 {
			t.Fatalf("linear bezier(%v) = %v", x, got)
		}
	}
	// A control point on the time axis flattens the x curve near 0, where
	// Newton's method stalls: x = t^3, so t = 0.01 and y = 1-(1-t)^3.
	if got := CubicBezier(0, 1, 0, 1)(0.000001); math.Abs(got-0.029701) > 1e-6 {
		t.Fatalf("flat-start bezier = %v, want 0.029701", got)
	}
	// CSS "ease" at x=0.5 is about 0.8024.
	if got := ease(0.5); math.Abs(got-0.8024) > 1e-3 {
		t.Fatalf("ease(0.5) = %v, want about 0.8024", got)
	}
	prev := 0.0
	for i := 1; i <= 100; i++ {
		got := ease(float64(i) / 100)
		if got < prev {
			t.Fatalf("ease is not monotonic at %d", i)
		}
		prev = got
	}
}
