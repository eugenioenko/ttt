package app

import (
	"context"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

type toastState struct {
	owner   string
	cleanup func()
	task    *asynctask.Task[struct{}]
}

func (a *App) wirePluginToasts(p *plugin.Plugin) {
	p.OpenToast = func(toast *widgets.ToastWidget, duration time.Duration) bool {
		return a.openToast(toast, duration, p.Name, toast.Content.(*plugin.PluginPanelWidget).Close)
	}
	p.CloseToast = func() { a.closeToast(p.Name) }
}

func (a *App) openToast(toast *widgets.ToastWidget, duration time.Duration, owner string, cleanup func()) bool {
	if a.tasks.closed {
		return false
	}
	a.closeToast("")
	toast.Borders = *a.Borders
	state := &toastState{owner: owner, cleanup: cleanup}
	state.task = NewTask[struct{}](a, asynctask.TaskOptions{Delay: duration})
	a.toast = state
	a.Root.Toast = toast
	state.task.Schedule(func(context.Context) (struct{}, error) { return struct{}{}, nil }, func(struct{}, error) {
		if a.toast == state {
			a.closeToast("")
		}
	})
	return true
}

func (a *App) closeToast(owner string) {
	state := a.toast
	if state == nil || (owner != "" && state.owner != owner) {
		return
	}
	a.toast = nil
	a.Root.Toast = nil
	a.releaseTask(state.task)
	if state.cleanup != nil {
		state.cleanup()
	}
}
