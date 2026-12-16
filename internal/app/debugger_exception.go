package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
)

type debugException struct {
	description, text string
	id, message       string
	requested         bool
}

func (r *debugRun) currentException() *debugException {
	if r != nil && r.thread != nil {
		for _, thread := range r.threads {
			if thread.ID == *r.thread {
				return thread.exception
			}
		}
	}
	return nil
}

func (e *debugException) label() string {
	kind, message := e.id, e.message
	if kind == "" {
		kind = e.text
	}
	if message == "" {
		message = e.description
	}
	var parts []string
	for _, part := range []string{kind, message} {
		part = strings.Join(strings.Fields(part), " ")
		if part != "" && !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return i18n.Text("debug.exception")
	}
	return strings.Join(parts, ": ")
}

func (a *App) notifyDebugException(e *debugException, frames []debugFrame) {
	label := e.label()
	if len(frames) > 0 && frames[0].Source.Path != "" && frames[0].Line > 0 {
		label = i18n.Format("debug.exceptionAt", i18n.Args{"exception": label, "file": filepath.Base(frames[0].Source.Path), "line": frames[0].Line})
	}
	a.StatusNotify(label)
}

func (a *App) loadDebugException(r *debugRun, tid int, e *debugException) {
	if !r.exceptionInfo || e.requested || r.session == nil {
		return
	}
	e.requested = true
	session, post := r.session, a.tasks.post
	go func() {
		ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
		defer cancel()
		var info struct {
			ExceptionID, Description string
			Details                  struct{ Message string }
		}
		if err := session.Call(ctx, "exceptionInfo", map[string]int{"threadId": tid}, &info); err != nil {
			return
		}
		_ = post(func() {
			if r.ctx.Err() != nil {
				return
			}
			e.id, e.message = info.ExceptionID, info.Description
			if e.message == "" {
				e.message = info.Details.Message
			}
			if a.activeDebugPeer() == r && r.currentException() == e && !r.stepping && !r.busy {
				a.notifyDebugException(e, r.frames)
				a.refreshDebugPanel()
			}
		})
	}()
}
