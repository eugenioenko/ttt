package app

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/gdamore/tcell/v3"
)

type taskDelivery struct{ run func() }

type appTask interface {
	Close()
	SetPost(asynctask.Post)
}

type taskOwner struct {
	post   asynctask.Post
	tasks  []appTask
	closed bool
}

type pluginTransfers struct {
	ctx     context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
	updates map[string]*plugin.PluginUpdate
	closed  bool
}

func (t *pluginTransfers) updating(name string) bool {
	return t.updates[name] != nil
}

func (t *pluginTransfers) startUpdate(screen *term.TcellScreen, update *plugin.PluginUpdate) {
	if t.closed || t.updating(update.Name()) {
		return
	}
	if t.updates == nil {
		t.updates = make(map[string]*plugin.PluginUpdate)
	}
	t.updates[update.Name()] = update
	t.run(screen, func(ctx context.Context) any {
		return &PluginUpdateResult{update: update, err: update.FetchContext(ctx)}
	})
}

func (t *pluginTransfers) finishUpdate(update *plugin.PluginUpdate) bool {
	if t.updates[update.Name()] != update {
		return false
	}
	delete(t.updates, update.Name())
	return true
}

func (t *pluginTransfers) run(screen *term.TcellScreen, work func(context.Context) any) {
	if t.closed {
		return
	}
	if t.ctx == nil {
		t.ctx, t.cancel = context.WithCancel(context.Background())
	}
	parent := t.ctx
	t.workers.Go(func() {
		ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
		defer cancel()
		result := work(ctx)
		if parent.Err() == nil {
			_ = screen.PostEvent(tcell.NewEventInterrupt(result))
		}
	})
}

func (t *pluginTransfers) close() {
	t.closed = true
	if t.cancel != nil {
		t.cancel()
		t.workers.Wait()
	}
	t.updates = nil
}

func (a *App) releaseTask(task appTask) {
	task.Close()
	for i, registered := range a.tasks.tasks {
		if registered == task {
			a.tasks.tasks = slices.Delete(a.tasks.tasks, i, i+1)
			return
		}
	}
}

func NewTask[T any](a *App, options asynctask.TaskOptions) *asynctask.Task[T] {
	task := asynctask.New[T](options, a.tasks.post)
	if a.tasks.closed {
		task.Close()
	} else {
		a.tasks.tasks = append(a.tasks.tasks, task)
	}
	return task
}

func (a *App) initTaskDelivery(screen *term.TcellScreen) {
	a.tasks.post = nil
	if screen != nil {
		a.tasks.post = func(run func()) error {
			return screen.PostEvent(tcell.NewEventInterrupt(&taskDelivery{run: run}))
		}
	}
	for _, task := range a.tasks.tasks {
		task.SetPost(a.tasks.post)
	}
}

func (a *App) CloseTasks() {
	a.closeToast("")
	if run := a.debugger.run; run != nil {
		run.relaunch = false
		run.cancel()
		<-run.closed
		a.closeDebugTerminals(run)
	}
	a.tasks.closed = true
	a.pluginTransfers.close()
	a.language.downloads = nil
	for _, task := range a.tasks.tasks {
		task.Close()
	}
	a.tasks.tasks = nil
}
