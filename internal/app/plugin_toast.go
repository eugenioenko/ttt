package app

import (
	"context"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/widgets"
)

type pluginToastState struct {
	owner string
	panel *plugin.PluginPanelWidget
	task  *asynctask.Task[struct{}]
}

func (a *App) wirePluginToasts(p *plugin.Plugin) {
	p.OpenToast = func(toast *widgets.ToastWidget, duration time.Duration) bool {
		if a.tasks.closed {
			return false
		}
		a.closePluginToast("")
		toast.Borders = *a.Borders
		state := &pluginToastState{owner: p.Name, panel: toast.Content.(*plugin.PluginPanelWidget)}
		state.task = NewTask[struct{}](a, asynctask.TaskOptions{Delay: duration})
		a.pluginToast = state
		a.Root.Toast = toast
		state.task.Schedule(func(context.Context) (struct{}, error) { return struct{}{}, nil }, func(struct{}, error) {
			if a.pluginToast == state {
				a.closePluginToast(p.Name)
			}
		})
		return true
	}
	p.CloseToast = func() { a.closePluginToast(p.Name) }
}

func (a *App) closePluginToast(owner string) {
	state := a.pluginToast
	if state == nil || (owner != "" && state.owner != owner) {
		return
	}
	a.pluginToast = nil
	a.Root.Toast = nil
	a.releaseTask(state.task)
	state.panel.Close()
}
