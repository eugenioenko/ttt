package app

import (
	"context"
	"os/exec"
	"runtime"
	"slices"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/config/langtools"
	"github.com/eugenioenko/ttt/internal/i18n"
)

type toolStatus int

const (
	toolUnknown toolStatus = iota
	toolChecking
	toolFound
	toolMissing
)

const toolDetectTimeout = 5 * time.Second

func detectLanguageTool(ctx context.Context, cmd []string) bool {
	if len(cmd) == 0 {
		return false
	}
	args := make([]string, len(cmd))
	for i, arg := range cmd {
		if arg == "${python}" {
			arg = "python3"
			if runtime.GOOS == "windows" {
				arg = "python"
			}
		}
		args[i] = arg
	}
	if len(args) == 1 {
		_, err := exec.LookPath(args[0])
		return err == nil
	}
	ctx, cancel := context.WithTimeout(ctx, toolDetectTimeout)
	defer cancel()
	return exec.CommandContext(ctx, args[0], args[1:]...).Run() == nil
}

// toolDetector checks tools off the main thread, one task per tool so checks
// for different tools never cancel each other.
type toolDetector struct {
	app      *App
	tasks    map[string]*asynctask.Task[bool]
	status   map[string]toolStatus
	onResult func(id string, found bool)
}

func newToolDetector(a *App, onResult func(id string, found bool)) *toolDetector {
	return &toolDetector{app: a, tasks: map[string]*asynctask.Task[bool]{}, status: map[string]toolStatus{}, onResult: onResult}
}

func (d *toolDetector) check(t langtools.Tool) {
	task := d.tasks[t.ID]
	if task == nil {
		task = NewTask[bool](d.app, asynctask.TaskOptions{})
		d.tasks[t.ID] = task
	}
	d.status[t.ID] = toolChecking
	cmd := t.DetectCommand(nil)
	id := t.ID
	task.Schedule(func(ctx context.Context) (bool, error) {
		return detectLanguageTool(ctx, cmd), nil
	}, func(found bool, err error) {
		if err != nil {
			return
		}
		if found {
			d.status[id] = toolFound
		} else {
			d.status[id] = toolMissing
		}
		if d.onResult != nil {
			d.onResult(id, found)
		}
	})
}

func (d *toolDetector) close() {
	for _, task := range d.tasks {
		d.app.releaseTask(task)
	}
	d.tasks = map[string]*asynctask.Task[bool]{}
}

// rememberLanguageTools caches detection results in state.json so the status
// bar can say a tool is available without looking it up itself.
func (a *App) rememberLanguageTools(results map[string]bool) {
	disk := config.LoadState()
	found := slices.Clone(disk.LanguageToolsFound)
	for id, ok := range results {
		found = slices.DeleteFunc(found, func(s string) bool { return s == id })
		if ok {
			found = append(found, id)
		}
	}
	slices.Sort(found)
	if slices.Equal(found, disk.LanguageToolsFound) {
		a.State.LanguageToolsFound = found
		return
	}
	disk.LanguageToolsFound = found
	if err := config.SaveState(disk); err != nil {
		a.StatusError(i18n.Format("languageTools.saveFailed", i18n.Args{"error": err.Error()}))
		return
	}
	a.State.LanguageToolsFound = found
}
