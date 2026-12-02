package widgets

import (
	"math"
	"time"

	"github.com/eugenioenko/ttt/internal/icons"
)

const (
	AnimationFrameInterval  = 100 * time.Millisecond
	TransitionFrameInterval = 16 * time.Millisecond
)

// The animation clock is only read and written on the UI goroutine. A widget
// that draws an animated frame asks for the next one, so the event loop wakes
// only while something animated is on screen and never ticks while idle.
var animation = struct {
	enabled bool
	// Simulated screens and tests leave transitions off so every frame shows
	// the settled layout; a real terminal turns them on at startup.
	transitions bool
	start       time.Time
	now         func() time.Time
	// frame is fixed for each redraw, so a parent asking about a child's
	// layout and the child's own Render see the same animated size.
	frame time.Time
	next  time.Duration
	// transitionDrawn is set when this frame drew a transition mid-way.
	transitionDrawn bool
}{enabled: true, start: time.Now(), now: time.Now}

func SetAnimationsEnabled(enabled bool) {
	animation.enabled = enabled
	if !enabled {
		animation.next = 0
	}
}

func AnimationsEnabled() bool { return animation.enabled }

func SetTransitionsEnabled(enabled bool) { animation.transitions = enabled }

// TransitionsEnabled reports whether transitions can start, so a widget can
// skip the bookkeeping a transition needs when none will run.
func TransitionsEnabled() bool { return animation.enabled && animation.transitions }

// TransitionDrawn reports whether the frame since BeginAnimationFrame drew a
// transition mid-way. The terminal cursor is hidden then: it marks the
// settled position, not the moving content.
func TransitionDrawn() bool { return animation.transitionDrawn }

// SetAnimationClock replaces the clock for deterministic tests and returns a
// function that restores the previous one.
func SetAnimationClock(now func() time.Time) (restore func()) {
	prevNow, prevStart := animation.now, animation.start
	animation.now, animation.start, animation.frame = now, now(), time.Time{}
	return func() { animation.now, animation.start, animation.frame = prevNow, prevStart, time.Time{} }
}

// BeginAnimationFrame fixes the time every animation reads until the next
// frame, including hit tests between frames, which then match what was drawn.
func BeginAnimationFrame() {
	animation.frame = animation.now()
	animation.transitionDrawn = false
}

func frameTime() time.Time {
	if animation.frame.IsZero() {
		return animation.now()
	}
	return animation.frame
}

// TakeAnimationRequest reports the shortest delay any frame drawn since the
// last call asked for, and clears the request.
func TakeAnimationRequest() (time.Duration, bool) {
	next := animation.next
	animation.next = 0
	return next, next > 0
}

func requestFrame(after time.Duration) {
	if animation.next == 0 || after < animation.next {
		animation.next = after
	}
}

func animationFrame(count int) int {
	if !animation.enabled || count <= 1 {
		return 0
	}
	requestFrame(AnimationFrameInterval)
	elapsed := frameTime().Sub(animation.start)
	return int(elapsed/AnimationFrameInterval) % count
}

// SpinnerRune is the current frame of the loading spinner. With animations
// disabled it is a fixed glyph and requests no redraws.
func SpinnerRune() rune {
	frames := icons.SpinnerFrames()
	return frames[animationFrame(len(frames))]
}

// SpinnerText prefixes text with the current spinner frame.
func SpinnerText(text string) string {
	return string(SpinnerRune()) + " " + text
}

// Transition eases an integer, such as a panel edge, from one value to
// another. It never starts when animations or transitions are off.
type Transition struct {
	from, to int
	start    time.Time
	duration time.Duration
	active   bool
}

func (t *Transition) Start(from, to int, duration time.Duration) {
	if !TransitionsEnabled() || from == to || duration <= 0 {
		t.active = false
		return
	}
	// The live clock, not the frame's: the last frame may be long past when an
	// idle editor receives the event that starts the transition.
	*t = Transition{from: from, to: to, start: animation.now(), duration: duration, active: true}
	requestFrame(TransitionFrameInterval)
}

func (t *Transition) Stop() { t.active = false }

// Peek is the eased value for the current frame without side effects. It
// reports false once the transition has finished or animations are off, and
// the caller then uses its settled layout.
func (t *Transition) Peek() (int, bool) {
	if !t.active || !animation.enabled {
		return 0, false
	}
	progress := float64(frameTime().Sub(t.start)) / float64(t.duration)
	if progress >= 1 {
		return 0, false
	}
	eased := 1 - math.Pow(1-max(progress, 0), 3)
	return t.from + int(math.Round(float64(t.to-t.from)*eased)), true
}

// Value is Peek for the widget that draws the transition: it asks for the
// next frame while running and ends the transition once it has settled.
func (t *Transition) Value() (int, bool) {
	v, ok := t.Peek()
	if ok {
		requestFrame(TransitionFrameInterval)
		animation.transitionDrawn = true
	} else {
		t.active = false
	}
	return v, ok
}
