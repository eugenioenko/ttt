package anim

import (
	"math"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestEngine() (*Engine, *fakeClock) {
	c := &fakeClock{t: time.Unix(100, 0)}
	return NewEngine(c.now), c
}

func frame(e *Engine, c *fakeClock, d time.Duration) {
	c.advance(d)
	e.BeginFrame()
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestTweenEasesAndEndsOnStep(t *testing.T) {
	e, c := newTestEngine()
	var ended []bool
	a := e.Start(Spec{From: 10, To: 20, Duration: 100 * time.Millisecond, Easing: Linear,
		OnEnd: func(finished bool) { ended = append(ended, finished) }})

	frame(e, c, 0)
	if a.Value() != 10 {
		t.Fatalf("start value %v, want 10", a.Value())
	}
	frame(e, c, 25*time.Millisecond)
	if !near(a.Value(), 12.5) || a.Done() {
		t.Fatalf("quarter value %v, want 12.5 and running", a.Value())
	}
	e.Step()
	if len(ended) != 0 || e.Running() != 1 {
		t.Fatal("a running animation must not end")
	}
	frame(e, c, 75*time.Millisecond)
	if a.Value() != 20 || !a.Done() {
		t.Fatalf("end value %v, want 20 and done", a.Value())
	}
	e.Step()
	if len(ended) != 1 || !ended[0] || e.Running() != 0 {
		t.Fatalf("ended %v running %d, want one finished end", ended, e.Running())
	}
	if a.Value() != 20 {
		t.Fatal("an ended animation keeps its end value")
	}
}

func TestFrameTimeIsFixedUntilNextFrame(t *testing.T) {
	e, c := newTestEngine()
	frame(e, c, 0)
	a := e.Start(Spec{From: 0, To: 100, Duration: 100 * time.Millisecond, Easing: Linear})
	c.advance(50 * time.Millisecond)
	if a.Value() != 0 {
		t.Fatal("values read between frames must match the drawn frame")
	}
	e.BeginFrame()
	if a.Value() != 50 {
		t.Fatalf("value %v, want 50", a.Value())
	}
}

func TestStartUsesTheLiveClock(t *testing.T) {
	e, c := newTestEngine()
	frame(e, c, 0)
	c.advance(time.Hour)
	a := e.Start(Spec{From: 0, To: 100, Duration: 100 * time.Millisecond, Easing: Linear})
	if a.Value() != 0 || a.Done() {
		t.Fatal("an animation started long after the last frame must not be finished")
	}
	frame(e, c, 10*time.Millisecond)
	if a.Value() != 10 {
		t.Fatalf("value %v, want 10", a.Value())
	}
}

func TestDelayHoldsAtFrom(t *testing.T) {
	e, c := newTestEngine()
	a := e.Start(Spec{From: 1, To: 2, Duration: 100 * time.Millisecond, Delay: 40 * time.Millisecond, Easing: Linear})
	frame(e, c, 30*time.Millisecond)
	if a.Value() != 1 {
		t.Fatalf("delayed value %v, want 1", a.Value())
	}
	if d, ok := e.NextFrame(); !ok || d != 10*time.Millisecond {
		t.Fatalf("next frame %v %v, want 10ms to the delayed start", d, ok)
	}
	frame(e, c, 60*time.Millisecond)
	if !near(a.Value(), 1.5) {
		t.Fatalf("value %v, want 1.5", a.Value())
	}
}

func TestRepeatAndAlternate(t *testing.T) {
	e, c := newTestEngine()
	a := e.Start(Spec{From: 0, To: 10, Duration: 100 * time.Millisecond, Repeat: 1, Alternate: true, Easing: Linear})
	frame(e, c, 50*time.Millisecond)
	if a.Value() != 5 {
		t.Fatalf("first run %v, want 5", a.Value())
	}
	frame(e, c, 75*time.Millisecond)
	if !near(a.Value(), 7.5) {
		t.Fatalf("reversed run %v, want 7.5", a.Value())
	}
	frame(e, c, 75*time.Millisecond)
	if a.Value() != 0 || !a.Done() {
		t.Fatalf("alternating pair ends at %v, want back at 0", a.Value())
	}
}

func TestInfiniteRepeatNeverEndsOnItsOwn(t *testing.T) {
	e, c := newTestEngine()
	a := e.Start(Spec{From: 0, To: 4, Duration: 400 * time.Millisecond, Repeat: -1, Easing: Steps(4),
		Interval: 100 * time.Millisecond})
	frame(e, c, 24*time.Hour+250*time.Millisecond)
	if a.Done() || a.Value() != 2 {
		t.Fatalf("loop value %v done %v, want frame 2 still running", a.Value(), a.Done())
	}
	if d, ok := e.NextFrame(); !ok || d != 100*time.Millisecond {
		t.Fatalf("next frame %v, want the loop's own interval", d)
	}
	a.Finish()
	e.Step()
	if e.Running() != 0 || a.Value() != 4 {
		t.Fatal("finishing a loop ends it at To")
	}
}

func TestCancelHoldsTheCurrentValue(t *testing.T) {
	e, c := newTestEngine()
	var finished *bool
	a := e.Start(Spec{From: 0, To: 100, Duration: 100 * time.Millisecond, Easing: Linear,
		OnEnd: func(f bool) { finished = &f }})
	frame(e, c, 30*time.Millisecond)
	a.Cancel()
	frame(e, c, 30*time.Millisecond)
	if a.Value() != 30 || !a.Done() {
		t.Fatalf("cancelled value %v, want held at 30", a.Value())
	}
	if finished != nil {
		t.Fatal("OnEnd runs from Step, not from Cancel")
	}
	e.Step()
	if finished == nil || *finished {
		t.Fatal("a cancelled animation ends unfinished")
	}
}

func TestDisabledEngineEndsAnimationsAtOnce(t *testing.T) {
	e, c := newTestEngine()
	running := e.Start(Spec{From: 0, To: 10, Duration: time.Second})
	e.SetEnabled(false)
	if running.Value() != 10 {
		t.Fatal("disabling must finish running animations")
	}
	var ends int
	a := e.Start(Spec{From: 0, To: 5, Duration: time.Second, OnEnd: func(bool) { ends++ }})
	frame(e, c, 0)
	if a.Value() != 5 || !a.Done() {
		t.Fatal("an animation started while disabled is at its end value")
	}
	if d, ok := e.NextFrame(); !ok || d != 0 {
		t.Fatal("pending end callbacks need an immediate frame")
	}
	e.Step()
	if ends != 1 || e.Running() != 0 {
		t.Fatal("OnEnd still runs for an animation that ended at once")
	}
	if _, ok := e.NextFrame(); ok {
		t.Fatal("an idle engine must not ask for frames")
	}
}

func TestOnEndMayStartAnimations(t *testing.T) {
	e, c := newTestEngine()
	var second *Animation
	e.Start(Spec{From: 0, To: 1, Duration: 10 * time.Millisecond, OnEnd: func(bool) {
		second = e.Start(Spec{From: 1, To: 0, Duration: 10 * time.Millisecond})
	}})
	frame(e, c, 10*time.Millisecond)
	e.Step()
	if second == nil || e.Running() != 1 || second.Done() {
		t.Fatal("a chained animation should be running after Step")
	}
}

func TestNextFrameUsesShortestInterval(t *testing.T) {
	e, _ := newTestEngine()
	e.Start(Spec{From: 0, To: 1, Duration: time.Second, Repeat: -1, Interval: 100 * time.Millisecond})
	e.Start(Spec{From: 0, To: 1, Duration: time.Second})
	if d, ok := e.NextFrame(); !ok || d != DefaultFrameInterval {
		t.Fatalf("next frame %v, want %v", d, DefaultFrameInterval)
	}
}
