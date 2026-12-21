package ui

import (
	"math"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/anim"
)

// panelReveal tweens a panel's share of its full size between 0 (hidden) and
// 1 (shown). Tweening the share rather than a cell count keeps an animation
// correct when the window or the panel's full size changes while it runs.
type panelReveal struct {
	animation *anim.Animation
}

// progress reports the share drawn this frame while an animation runs.
func (r *panelReveal) progress() (float64, bool) {
	if r.animation == nil {
		return 0, false
	}
	if r.animation.Done() {
		r.animation = nil
		return 0, false
	}
	return r.animation.Value(), true
}

// start animates from what is drawn now towards show. A reversal midway runs
// for the remaining share of duration, so it moves at the same speed.
func (r *panelReveal) start(engine *anim.Engine, shown, show bool, duration time.Duration) {
	from := 0.0
	if p, ok := r.progress(); ok {
		from = p
	} else if shown {
		from = 1
	}
	r.stop()
	to := 0.0
	if show {
		to = 1
	}
	if engine == nil || !engine.Enabled() || duration <= 0 || from == to {
		return
	}
	r.animation = engine.Start(anim.Spec{
		From:     from,
		To:       to,
		Duration: time.Duration(math.Abs(to-from) * float64(duration)),
		Easing:   anim.OutCubic,
	})
}

func (r *panelReveal) stop() {
	if r.animation != nil {
		r.animation.Cancel()
		r.animation = nil
	}
}

func revealSize(p float64, full int) int {
	return int(math.Round(p * float64(full)))
}
