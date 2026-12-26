package app

import (
	"time"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/gdamore/tcell/v3"
)

const (
	lspCrashWindow      = 10 * time.Minute
	lspCrashMaxRestarts = 3
)

var lspCrashRestartDelays = [...]time.Duration{time.Second, 5 * time.Second, 15 * time.Second}

// lspCrashAfterFunc is replaceable so crash recovery tests can advance waits
// without sleeping in real time.
var lspCrashAfterFunc = func(d time.Duration, f func()) { time.AfterFunc(d, f) }

type lspCrashRetry struct {
	attempts         uint8
	pending          bool
	generation       uint64
	windowGeneration uint64
	windowExpired    bool
	stillCrashed     func() bool
}

type LSPRootCrashed struct {
	Server, Root string
	StillCrashed func() bool
}

type LSPCrashRetry struct {
	Server, Root string
	Generation   uint64
}

type LSPCrashRetryWindowExpired struct {
	Server, Root string
	Generation   uint64
}

func (a *App) cancelLSPCrashRetries(server string) {
	for pin := range a.lspCrashRetries {
		if pin.server == server {
			delete(a.lspCrashRetries, pin)
		}
	}
}

func (a *App) handleLSPRootCrashed(ev *LSPRootCrashed) {
	if a.lspDocs.isRestarting(ev.Server) || !ev.StillCrashed() {
		return
	}
	a.handleLSPRootStopped(&LSPRootStopped{Server: ev.Server, Root: ev.Root})
	pin := lspPin{server: ev.Server, root: ev.Root}
	hasDocs := a.lspDocs.hasOpenRootDocuments(pin)
	retry := a.lspCrashRetries[pin]
	if retry.pending {
		if hasDocs && retry.stillCrashed() {
			return
		}
		retry = a.clearPendingLSPCrashRetry(pin, retry)
	}
	if !hasDocs {
		return
	}
	if retry.attempts >= lspCrashMaxRestarts {
		a.StatusWarn(i18n.Format("status.languageServerCrashedTooOften", i18n.Args{"server": ev.Server, "command": i18n.Text("command.lSPServerRestart")}))
		return
	}
	if a.lspCrashRetries == nil {
		a.lspCrashRetries = make(map[lspPin]lspCrashRetry)
	}
	retry.attempts++
	if a.lspCrashGenerations == nil {
		a.lspCrashGenerations = make(map[lspPin]uint64)
	}
	a.lspCrashGenerations[pin]++
	retry.pending = true
	retry.generation = a.lspCrashGenerations[pin]
	retry.stillCrashed = ev.StillCrashed
	if retry.attempts == 1 {
		retry.windowGeneration = retry.generation
	}
	a.lspCrashRetries[pin] = retry
	generation := retry.generation
	lspCrashAfterFunc(lspCrashRestartDelays[retry.attempts-1], func() {
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&LSPCrashRetry{Server: ev.Server, Root: ev.Root, Generation: generation}))
	})
	if retry.attempts == 1 {
		lspCrashAfterFunc(lspCrashWindow, func() {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&LSPCrashRetryWindowExpired{Server: ev.Server, Root: ev.Root, Generation: generation}))
		})
	}
}

func (a *App) handleLSPCrashRetry(ev *LSPCrashRetry) {
	pin := lspPin{server: ev.Server, root: ev.Root}
	retry, ok := a.lspCrashRetries[pin]
	if !ok || !retry.pending || retry.generation != ev.Generation {
		return
	}
	stillCrashed := retry.stillCrashed
	a.clearPendingLSPCrashRetry(pin, retry)
	if stillCrashed() && a.lspDocs.hasOpenRootDocuments(pin) {
		a.restartLSPServer(ev.Server, ev.Root, true)
	}
}

func (a *App) clearPendingLSPCrashRetry(pin lspPin, retry lspCrashRetry) lspCrashRetry {
	if retry.windowExpired {
		delete(a.lspCrashRetries, pin)
		return lspCrashRetry{}
	}
	retry.pending = false
	retry.stillCrashed = nil
	a.lspCrashRetries[pin] = retry
	return retry
}

func (a *App) handleLSPCrashRetryWindowExpired(ev *LSPCrashRetryWindowExpired) {
	pin := lspPin{server: ev.Server, root: ev.Root}
	retry, ok := a.lspCrashRetries[pin]
	if ok && retry.windowGeneration == ev.Generation {
		if retry.pending {
			retry.windowExpired = true
			a.lspCrashRetries[pin] = retry
		} else {
			delete(a.lspCrashRetries, pin)
		}
	}
}
