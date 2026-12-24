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
	attempts    uint8
	pending     bool
	token       uint64
	windowToken uint64
}

type LSPRootCrashed struct {
	Server, Root string
}

type LSPCrashRetry struct {
	Server, Root string
	Token        uint64
}

type LSPCrashRetryWindowExpired struct {
	Server, Root string
	Token        uint64
}

func (a *App) cancelLSPCrashRetries(server string) {
	for pin := range a.lspCrashRetries {
		if pin.server == server {
			delete(a.lspCrashRetries, pin)
		}
	}
}

func (a *App) handleLSPRootCrashed(ev *LSPRootCrashed) {
	a.handleLSPRootStopped(&LSPRootStopped{Server: ev.Server, Root: ev.Root})
	pin := lspPin{server: ev.Server, root: ev.Root}
	if !a.lspDocs.hasOpenRootDocuments(pin) {
		delete(a.lspCrashRetries, pin)
		return
	}
	retry := a.lspCrashRetries[pin]
	if retry.pending {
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
	retry.pending = true
	retry.token++
	if retry.attempts == 1 {
		retry.windowToken = retry.token
	}
	a.lspCrashRetries[pin] = retry
	token := retry.token
	lspCrashAfterFunc(lspCrashRestartDelays[retry.attempts-1], func() {
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&LSPCrashRetry{Server: ev.Server, Root: ev.Root, Token: token}))
	})
	if retry.attempts == 1 {
		lspCrashAfterFunc(lspCrashWindow, func() {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&LSPCrashRetryWindowExpired{Server: ev.Server, Root: ev.Root, Token: retry.windowToken}))
		})
	}
}

func (a *App) handleLSPCrashRetry(ev *LSPCrashRetry) {
	pin := lspPin{server: ev.Server, root: ev.Root}
	retry, ok := a.lspCrashRetries[pin]
	if !ok || !retry.pending || retry.token != ev.Token {
		return
	}
	retry.pending = false
	a.lspCrashRetries[pin] = retry
	if !a.lspDocs.hasOpenRootDocuments(pin) {
		delete(a.lspCrashRetries, pin)
		return
	}
	a.restartLSPServer(ev.Server, ev.Root, true)
}

func (a *App) handleLSPCrashRetryWindowExpired(ev *LSPCrashRetryWindowExpired) {
	pin := lspPin{server: ev.Server, root: ev.Root}
	retry, ok := a.lspCrashRetries[pin]
	if ok && retry.windowToken == ev.Token {
		delete(a.lspCrashRetries, pin)
	}
}
