// Package anim is a small tweening engine: it eases numbers over time on a
// clock the caller controls. It knows nothing about terminals or widgets; the
// event loop drives it with BeginFrame, Step, and NextFrame.
package anim

import (
	"math"
	"time"
)

const DefaultFrameInterval = 16 * time.Millisecond

type Spec struct {
	From, To float64
	Duration time.Duration
	// Delay holds the animation at From before it starts.
	Delay time.Duration
	// Easing defaults to OutCubic.
	Easing Easing
	// Repeat is the number of extra runs after the first; negative repeats
	// until the animation is cancelled or finished.
	Repeat int
	// Alternate reverses every other run, so a repeat plays back to From.
	Alternate bool
	// Interval is how often a running animation needs a frame; zero uses the
	// engine's interval. A slow loop such as a spinner sets a longer one.
	Interval time.Duration
	// OnEnd runs from Step once the animation ends; finished is false when it
	// was cancelled.
	OnEnd func(finished bool)
}

type state uint8

const (
	running state = iota
	finished
	cancelled
)

type Animation struct {
	engine *Engine
	spec   Spec
	start  time.Time
	state  state
	held   float64
}

// Engine owns running animations. It is not safe for concurrent use: create,
// read, and step animations on the goroutine that draws.
type Engine struct {
	now      func() time.Time
	frame    time.Time
	enabled  bool
	interval time.Duration
	running  []*Animation
}

func NewEngine(now func() time.Time) *Engine {
	if now == nil {
		now = time.Now
	}
	return &Engine{now: now, enabled: true, interval: DefaultFrameInterval}
}

// SetEnabled turns animation on or off. Disabling finishes every running
// animation, and animations started while disabled end at once at their end
// value, so callers need no separate code path.
func (e *Engine) SetEnabled(enabled bool) {
	e.enabled = enabled
	if !enabled {
		for _, a := range e.running {
			a.Finish()
		}
	}
}

func (e *Engine) Enabled() bool { return e.enabled }

func (e *Engine) SetFrameInterval(d time.Duration) {
	if d > 0 {
		e.interval = d
	}
}

// BeginFrame fixes the time every animation reads until the next frame, so a
// parent measuring a child's layout and the child's own render agree, and so
// do hit tests between frames.
func (e *Engine) BeginFrame() { e.frame = e.now() }

// Now is the current frame's time, or the live clock before the first frame.
func (e *Engine) Now() time.Time {
	if e.frame.IsZero() {
		return e.now()
	}
	return e.frame
}

// Start begins an animation. It starts on the live clock, not the frame's:
// an idle editor's last frame may be long past when the event arrives.
func (e *Engine) Start(spec Spec) *Animation {
	if spec.Easing == nil {
		spec.Easing = OutCubic
	}
	a := &Animation{engine: e, spec: spec, start: e.now()}
	if !e.enabled || spec.Duration <= 0 {
		a.Finish()
	}
	e.running = append(e.running, a)
	return a
}

// Step drops ended animations and runs their OnEnd callbacks. Call it after
// drawing a frame; callbacks may start new animations.
func (e *Engine) Step() {
	now := e.Now()
	var ended []*Animation
	kept := e.running[:0]
	for _, a := range e.running {
		if a.state == running && a.endedAt(now) {
			a.held, a.state = a.endValue(), finished
		}
		if a.state == running {
			kept = append(kept, a)
		} else {
			ended = append(ended, a)
		}
	}
	clear(e.running[len(kept):])
	e.running = kept
	for _, a := range ended {
		if a.spec.OnEnd != nil {
			a.spec.OnEnd(a.state == finished)
		}
	}
}

// NextFrame is how long until any running animation needs another frame. It
// reports false when nothing is running, so an idle editor never wakes.
func (e *Engine) NextFrame() (time.Duration, bool) {
	now := e.now()
	next := time.Duration(math.MaxInt64)
	for _, a := range e.running {
		d := a.spec.Interval
		if d <= 0 {
			d = e.interval
		}
		if wait := a.start.Add(a.spec.Delay).Sub(now); wait > 0 {
			d = min(d, wait)
		}
		if a.state != running {
			d = 0
		}
		next = min(next, d)
	}
	if len(e.running) == 0 {
		return 0, false
	}
	return next, true
}

func (e *Engine) Running() int { return len(e.running) }

// Value is the eased value at the current frame time.
func (a *Animation) Value() float64 {
	if a.state != running {
		return a.held
	}
	return a.valueAt(a.engine.Now())
}

func (a *Animation) Int() int { return int(math.Round(a.Value())) }

// Done reports whether the animation has reached its end or was stopped.
func (a *Animation) Done() bool {
	return a.state != running || a.endedAt(a.engine.Now())
}

// Cancel stops the animation where it is; OnEnd receives false.
func (a *Animation) Cancel() {
	if a.state == running {
		a.held, a.state = a.Value(), cancelled
	}
}

// Finish jumps to the end value; OnEnd receives true.
func (a *Animation) Finish() {
	if a.state == running {
		a.held, a.state = a.endValue(), finished
	}
}

func (a *Animation) elapsed(now time.Time) time.Duration {
	return now.Sub(a.start) - a.spec.Delay
}

func (a *Animation) endedAt(now time.Time) bool {
	if a.spec.Repeat < 0 {
		return false
	}
	return a.elapsed(now) >= time.Duration(a.spec.Repeat+1)*a.spec.Duration
}

func (a *Animation) endValue() float64 {
	if a.spec.Alternate && a.spec.Repeat >= 0 && a.spec.Repeat%2 == 1 {
		return a.spec.From
	}
	return a.spec.To
}

func (a *Animation) valueAt(now time.Time) float64 {
	if a.endedAt(now) {
		return a.endValue()
	}
	elapsed := max(a.elapsed(now), 0)
	run := elapsed / a.spec.Duration
	t := float64(elapsed%a.spec.Duration) / float64(a.spec.Duration)
	if a.spec.Alternate && run%2 == 1 {
		t = 1 - t
	}
	return Lerp(a.spec.From, a.spec.To, a.spec.Easing(t))
}
