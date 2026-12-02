package widgets

import (
	"time"

	"github.com/eugenioenko/ttt/internal/icons"
)

const AnimationFrameInterval = 100 * time.Millisecond

// The animation clock is only read and written on the UI goroutine. A widget
// that draws an animated frame asks for the next one, so the event loop wakes
// only while something animated is on screen and never ticks while idle.
var animation = struct {
	enabled bool
	start   time.Time
	now     func() time.Time
	wanted  bool
}{enabled: true, start: time.Now(), now: time.Now}

func SetAnimationsEnabled(enabled bool) {
	animation.enabled = enabled
	if !enabled {
		animation.wanted = false
	}
}

func AnimationsEnabled() bool { return animation.enabled }

// SetAnimationClock replaces the clock for deterministic tests and returns a
// function that restores the previous one.
func SetAnimationClock(now func() time.Time) (restore func()) {
	prevNow, prevStart := animation.now, animation.start
	animation.now, animation.start = now, now()
	return func() { animation.now, animation.start = prevNow, prevStart }
}

// TakeAnimationRequest reports whether a frame drawn since the last call
// asked for another one, and clears the request.
func TakeAnimationRequest() bool {
	wanted := animation.wanted
	animation.wanted = false
	return wanted
}

func animationFrame(count int) int {
	if !animation.enabled || count <= 1 {
		return 0
	}
	animation.wanted = true
	elapsed := animation.now().Sub(animation.start)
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
