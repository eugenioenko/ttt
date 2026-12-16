package app

import (
	"context"
	"errors"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/dap"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func (a *App) canRestartDebugging() bool {
	r := a.debugger.run
	peer := a.activeDebugPeer()
	return r != nil && r.session != nil && r.session.RestartPolicy() != dap.RestartUnavailable && r.ctx.Err() == nil && !r.restarting && !r.busy && !r.stepping && !peer.busy && !peer.stepping
}

func (a *App) debugRestartMenuItem() ui.ContextMenuItem {
	return ui.ContextMenuItem{Label: i18n.Text("debug.restart"), Command: "debug.restart", Disabled: !a.canRestartDebugging()}
}

func (a *App) restartDebugging() {
	r := a.debugger.run
	if a.Root.HasModalOverlay() {
		return
	}
	if r != nil && r.session != nil && r.session.RestartPolicy() == dap.RestartUnavailable {
		a.StatusNotify(i18n.Text("debug.restartUnavailable"))
		return
	}
	if !a.canRestartDebugging() {
		return
	}
	if a.saveDirtyDebugSource(r.folder, r.file, func() {
		if a.debugger.run == r {
			a.restartDebugging()
		}
	}) {
		return
	}
	a.dismissDebugHover()
	r.restarting = true
	a.refreshDebugControls()
	// A fresh launch binds edited sources before the program can reach its first breakpoint.
	if r.restart == nil || !r.attached && len(a.debugger.edited) > 0 {
		r.relaunch = true
		r.cancel()
		return
	}
	r.busy = true
	generation := r.generation
	post := a.tasks.post
	go func() {
		ctx, cancel := context.WithTimeout(r.ctx, 30*time.Second)
		defer cancel()
		err := r.restart(ctx)
		_ = post(func() {
			if a.debugger.run != r || r.ctx.Err() != nil {
				return
			}
			if errors.Is(err, context.DeadlineExceeded) {
				r.cancel()
				a.StatusError(i18n.Text("debug.restartTimedOut"))
				return
			}
			r.restarting = false
			if generation == r.generation {
				r.busy = false
			}
			if err != nil {
				a.StatusError(err.Error())
			}
			a.refreshDebugControls()
		})
	}()
}

func probeRestartStop(ctx context.Context, session *dap.Session, thread *int) error {
	if thread != nil {
		_, _, err := stoppedFrames(ctx, session, thread)
		return err
	}
	var reply struct{ Threads []debugThread }
	if err := session.Call(ctx, "threads", nil, &reply); err != nil {
		return err
	}
	var result error = dap.ErrNotStopped
	for _, thread := range reply.Threads {
		_, _, err := stoppedFrames(ctx, session, &thread.ID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, dap.ErrNotStopped) {
			result = err
		}
	}
	return result
}
