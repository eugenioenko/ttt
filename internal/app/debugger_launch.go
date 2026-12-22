package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"

	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config/debugadapter"
	"github.com/eugenioenko/ttt/v2/internal/dap"
)

type debugThread struct {
	ID        int
	Name      string
	exception *debugException
}

type debugCapabilities struct {
	SupportsExceptionInfoRequest                                                                                      bool
	SupportsConfigurationDoneRequest, SupportsTerminateRequest, SupportsEvaluateForHovers, SupportsDisassembleRequest bool
	ExceptionBreakpointFilters                                                                                        []struct {
		Filter  string
		Default bool
	}
	SupportsRestartRequest   bool
	SupportsClipboardContext bool
}

func (c debugCapabilities) withOverrides(overrides debugadapter.Overrides) debugCapabilities {
	if overrides.EvaluateForHovers != nil {
		c.SupportsEvaluateForHovers = *overrides.EvaluateForHovers
	}
	return c
}

type debugRun struct {
	target               dap.Target
	restart              func(context.Context) error
	restarting, relaunch bool
	inspectionError      func(error)
	resumeControl        func(context.Context, *dap.Session, string, int) error
	threads              []debugThread
	bindings             map[string]map[int]debugBinding
	onBindings           func(string, []int, []debugBinding)

	output            map[string]string
	terminalIDs       []string
	stopChildren      func()
	frames            []debugFrame
	ctx               context.Context
	session           *dap.Session
	thread            *int
	lastThread        *int
	generation        uint64
	busy, stepping    bool
	attached          bool
	evaluateForHovers bool
	clipboardContext  bool
	disassembles      bool
	exceptionInfo     bool
	viewInitialized   bool

	file      string
	folder    string
	languages []string
	points    chan map[string][]int
	closed    chan struct{}
	cancel    context.CancelFunc
}

func (r *debugRun) runSession(ctx context.Context, open func(context.Context, func(dap.Event)) (*dap.Session, error), target dap.Target, args map[string]any, ready func(*dap.Session, debugCapabilities), stopped func(int, []debugFrame, []debugThread), resumed func(bool)) error {
	var initial map[string][]int
	select {
	case initial = <-r.points:
	case <-ctx.Done():
		return ctx.Err()
	}
	initSignal, terminated := make(chan struct{}, 1), make(chan struct{})
	var endOnce sync.Once
	type stopEvent struct {
		all        bool
		threadID   *int
		generation uint64
		exception  *debugException
	}
	var eventMu sync.Mutex
	var generation uint64
	var paused bool
	var pausedThread *int
	stops := make(chan stopEvent, 1)
	var pausedIDs []int
	stopGeneration := make(map[int]uint64)
	exceptions := make(map[int]*debugException)
	uncertain := make(map[int]bool)
	var lastContinuation, lastAllStop uint64
	queueStop := func(all bool, id *int, gen uint64, exception *debugException) {
		select {
		case <-stops:
		default:
		}
		stops <- stopEvent{all, id, gen, exception}
	}

	applyContinuation := func(tid *int, all *bool, through uint64) {
		if through < lastContinuation || through < lastAllStop {
			return
		}
		previous := len(pausedIDs)
		pausedIDs = slices.DeleteFunc(pausedIDs, func(id int) bool {
			remove := stopGeneration[id] <= through && (tid == nil || all == nil || *all || id == *tid)
			if remove {
				delete(stopGeneration, id)
				delete(exceptions, id)
				delete(uncertain, id)
			}
			return remove
		})
		if previous == len(pausedIDs) && previous > 0 && len(uncertain) == 0 {
			return
		}
		generation++
		lastContinuation = generation
		resumed(len(pausedIDs) > 0)
		if len(pausedIDs) > 0 {
			id := pausedIDs[0]
			if pausedThread != nil && slices.Contains(pausedIDs, *pausedThread) {
				id = *pausedThread
			}
			pausedThread = &id
			queueStop(false, &id, generation, exceptions[id])
		} else {
			paused = false
		}
	}
	r.resumeControl = func(request context.Context, s *dap.Session, cmd string, id int) error {
		eventMu.Lock()
		started := generation
		eventMu.Unlock()
		var sentGeneration uint64
		return s.CallWithResponse(request, cmd, map[string]int{"threadId": id}, func() {
			eventMu.Lock()
			sentGeneration = generation
			eventMu.Unlock()
		}, func(raw json.RawMessage) {
			var result struct{ AllThreadsContinued *bool }
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &result)
			}
			eventMu.Lock()
			defer eventMu.Unlock()
			if lastContinuation > started {
				return
			}
			for _, pausedID := range pausedIDs {
				g := stopGeneration[pausedID]
				if g > started && g <= sentGeneration && (result.AllThreadsContinued == nil || *result.AllThreadsContinued || pausedID == id) {
					uncertain[pausedID] = true
				}
			}
			applyContinuation(&id, result.AllThreadsContinued, started)
		})
	}
	startup, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	session, err := open(startup, func(e dap.Event) {
		switch e.Name {
		case "initialized":
			select {
			case initSignal <- struct{}{}:
			default:
			}
		case "terminated":
			endOnce.Do(func() { close(terminated) })
		case "continued":
			eventMu.Lock()
			var body struct {
				ThreadID            *int
				AllThreadsContinued *bool
			}
			_ = json.Unmarshal(e.Body, &body)
			applyContinuation(body.ThreadID, body.AllThreadsContinued, generation)
			eventMu.Unlock()
		case "stopped":
			var body struct {
				ThreadID                  *int
				AllThreadsStopped         bool
				Reason, Description, Text string
			}
			if json.Unmarshal(e.Body, &body) == nil {
				eventMu.Lock()
				generation++
				var exception *debugException
				if body.Reason == "exception" {
					exception = &debugException{description: body.Description, text: body.Text}
				}
				if body.AllThreadsStopped || body.ThreadID == nil {
					lastAllStop = generation
				}
				if body.ThreadID != nil {
					delete(uncertain, *body.ThreadID)
					stopGeneration[*body.ThreadID] = generation
					exceptions[*body.ThreadID] = exception
				}
				paused, pausedThread = true, body.ThreadID
				if body.ThreadID != nil && !slices.Contains(pausedIDs, *body.ThreadID) {
					pausedIDs = append(pausedIDs, *body.ThreadID)
				}
				queueStop(body.AllThreadsStopped, body.ThreadID, generation, exception)
				eventMu.Unlock()
			}
		}
	})
	if err != nil {
		return err
	}
	var caps debugCapabilities
	var sent map[string][]int
	defer func() {
		if r.stopChildren != nil {
			r.stopChildren()
		}
		stop, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if r.attached && session.ResumeBeforeDetach() {
			_ = syncDebugPoints(stop, session, sent, nil, nil)
			eventMu.Lock()
			isPaused, tid := paused, pausedThread
			eventMu.Unlock()
			if isPaused {
				if tid == nil {
					var threads struct{ Threads []struct{ ID int } }
					if session.Call(stop, "threads", nil, &threads) == nil && len(threads.Threads) > 0 {
						tid = &threads.Threads[0].ID
					}
				}
				if tid != nil {
					_ = session.Call(stop, "continue", map[string]int{"threadId": *tid}, nil)
				}
			}
		}
		if !r.attached && caps.SupportsTerminateRequest {
			term, finish := context.WithTimeout(stop, 500*time.Millisecond)
			if session.Call(term, "terminate", struct{}{}, nil) == nil {
				select {
				case <-terminated:
				case <-session.Done():
				case <-term.Done():
				}
			}
			finish()
		}
		_ = session.Disconnect(stop, !r.attached)
	}()
	if err = session.Call(startup, "initialize", map[string]any{"adapterID": target.Type, "clientID": "ttt", "supportsVariablePaging": true, "supportsStartDebuggingRequest": session.SupportsStartDebugging(), "supportsRunInTerminalRequest": session.SupportsRunInTerminal(), "linesStartAt1": true, "columnsStartAt1": true, "pathFormat": "path"}, &caps); err != nil {
		return err
	}
	if caps.SupportsRestartRequest && session.RestartPolicy() == dap.RestartDefault {
		r.restart = func(request context.Context) error {
			eventMu.Lock()
			through := generation
			eventMu.Unlock()
			var written, probe uint64
			var thread *int
			err := session.CallWithResponse(request, "restart", struct{}{}, func() {
				eventMu.Lock()
				written = generation
				eventMu.Unlock()
			}, func(json.RawMessage) {
				eventMu.Lock()
				defer eventMu.Unlock()
				if paused && generation > through && generation <= written {
					// A stop received during the write can belong to either instance.
					probe, thread = generation, pausedThread
					return
				}
				applyContinuation(nil, nil, through)
			})
			if err != nil || probe == 0 {
				return err
			}
			traceErr := probeRestartStop(request, session, thread)
			eventMu.Lock()
			defer eventMu.Unlock()
			if generation != probe {
				return nil
			}
			if errors.Is(traceErr, dap.ErrNotStopped) {
				through = probe
			} else if traceErr != nil {
				return traceErr
			}
			applyContinuation(nil, nil, through)
			return nil
		}
	}
	configure := func(request context.Context, points map[string][]int) error {
		previous := maps.Clone(sent)
		for path := range points {
			delete(previous, path)
		}
		if err := syncDebugPoints(request, session, previous, points, r.onBindings); err != nil {
			return err
		}
		sent = points
		if len(caps.ExceptionBreakpointFilters) > 0 {
			filters := make([]string, 0, len(caps.ExceptionBreakpointFilters))
			for _, f := range caps.ExceptionBreakpointFilters {
				if f.Default {
					filters = append(filters, f.Filter)
				}
			}
			if err := session.Call(request, "setExceptionBreakpoints", map[string]any{"filters": filters}, nil); err != nil {
				return err
			}
		}
		if caps.SupportsConfigurationDoneRequest {
			if err := session.Call(request, "configurationDone", struct{}{}, nil); err != nil {
				return err
			}
		}
		return nil
	}
	launch := make(chan error, 1)
	go func(result chan<- error) { result <- session.Call(startup, target.Request, args, nil) }(launch)
	// Some adapters acknowledge launch only after configurationDone.
	initialized := initSignal
	configured := false
	for !configured || launch != nil {
		select {
		case err := <-launch:
			if err != nil {
				return err
			}
			launch = nil
		case <-initialized:
			initialized = nil
			select {
			case initial = <-r.points:
			default:
			}
			if err := configure(startup, initial); err != nil {
				return err
			}
			configured = true
		case <-terminated:
			return nil
		case <-session.Done():
			return io.EOF
		case <-startup.Done():
			return startup.Err()
		}
	}
	cancel()
	ready(session, caps)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-terminated:
			return nil
		case <-session.Done():
			select {
			case <-terminated:
				return nil
			default:
				return io.EOF
			}
		case <-initSignal:
			points := sent
			select {
			case points = <-r.points:
			default:
			}
			request, finish := context.WithTimeout(ctx, 10*time.Second)
			err := configure(request, points)
			finish()
			if err != nil {
				return err
			}
		case next := <-r.points:
			request, finish := context.WithTimeout(ctx, 10*time.Second)
			err := syncDebugPoints(request, session, sent, next, r.onBindings)
			finish()
			if err != nil {
				return err
			}
			sent = next
		case event := <-stops:
			request, finish := context.WithTimeout(ctx, 10*time.Second)
			// A stop received during the write can fall on either side of the adapter's resume.
			eventMu.Lock()
			candidates := slices.Sorted(maps.Keys(uncertain))
			eventMu.Unlock()
			for _, id := range candidates {
				_, _, probeErr := stoppedFrames(request, session, &id)
				eventMu.Lock()
				if generation == event.generation && uncertain[id] {
					delete(uncertain, id)
					if errors.Is(probeErr, dap.ErrNotStopped) {
						pausedIDs = slices.DeleteFunc(pausedIDs, func(n int) bool { return n == id })
						delete(stopGeneration, id)
						delete(exceptions, id)
					}
				}
				eventMu.Unlock()
			}
			if len(candidates) > 0 {
				eventMu.Lock()
				if generation != event.generation || len(pausedIDs) == 0 {
					if generation == event.generation {
						paused = false
						pausedThread = nil
						resumed(false)
					}
					eventMu.Unlock()
					finish()
					continue
				}
				if event.threadID != nil && !slices.Contains(pausedIDs, *event.threadID) {
					id := pausedIDs[0]
					event.threadID = &id
					event.exception = exceptions[id]
					pausedThread = &id
				}
				eventMu.Unlock()
			}
			tid, frames, err := stoppedFrames(request, session, event.threadID)
			var listed struct{ Threads []debugThread }
			if event.all && err == nil {
				_ = session.Call(request, "threads", nil, &listed)
			}
			finish()
			// Keep the freshness check and UI delivery ordered against a concurrent resume.
			eventMu.Lock()
			if generation != event.generation {
				eventMu.Unlock()
				continue
			}
			if err != nil {
				if event.threadID == nil || ctx.Err() != nil {
					eventMu.Unlock()
					return err
				}
				if errors.Is(err, dap.ErrNotStopped) {
					all := false
					applyContinuation(event.threadID, &all, generation)
					eventMu.Unlock()
					continue
				}
				if r.inspectionError != nil {
					r.inspectionError(err)
				}
				tid = event.threadID
			}
			if tid != nil {
				for i := range frames {
					p := frames[i].Source.Path
					if p != "" && !filepath.IsAbs(p) {
						frames[i].Source.Path = filepath.Join(r.folder, p)
					}
				}
				if event.all && len(listed.Threads) > 0 {
					pausedIDs = nil
				}
				if !slices.Contains(pausedIDs, *tid) {
					pausedIDs = append(pausedIDs, *tid)
				}
				for _, t := range listed.Threads {
					if !slices.Contains(pausedIDs, t.ID) {
						pausedIDs = append(pausedIDs, t.ID)
					}
				}
				exceptions[*tid] = event.exception
				threads := slices.Clone(listed.Threads)
				for _, id := range pausedIDs {
					if !slices.ContainsFunc(threads, func(t debugThread) bool { return t.ID == id }) {
						threads = append(threads, debugThread{ID: id, Name: fmt.Sprint(id)})
					}
				}
				for i := range threads {
					threads[i].exception = exceptions[threads[i].ID]
				}
				stopped(*tid, frames, threads)
			}
			eventMu.Unlock()
		}
	}
}

func stoppedFrames(ctx context.Context, session *dap.Session, id *int) (*int, []debugFrame, error) {
	var threads struct{ Threads []struct{ ID int } }
	if id == nil {
		if err := session.Call(ctx, "threads", nil, &threads); err != nil {
			return nil, nil, err
		}
	} else {
		threads.Threads = append(threads.Threads, struct{ ID int }{*id})
	}
	var emptyStackThread *int
	for _, thread := range threads.Threads {
		var trace struct {
			StackFrames []debugFrame
		}
		err := session.Call(ctx, "stackTrace", map[string]int{"threadId": thread.ID, "levels": 50}, &trace)
		if err != nil {
			if id != nil || ctx.Err() != nil {
				return nil, nil, err
			}
			continue
		}
		if id != nil || len(trace.StackFrames) > 0 {
			return &thread.ID, trace.StackFrames, nil
		}
		if emptyStackThread == nil {
			emptyStackThread = &thread.ID
		}
	}
	return emptyStackThread, nil, nil
}

func syncDebugPoints(ctx context.Context, s *dap.Session, prev, next map[string][]int, apply func(string, []int, []debugBinding)) error {
	changes := make(map[string][]int)
	for path, lines := range next {
		if !slices.Equal(prev[path], lines) {
			changes[path] = lines
		}
	}
	for path := range prev {
		if _, ok := next[path]; !ok {
			changes[path] = nil
		}
	}
	for path, lines := range changes {
		list := make([]map[string]int, len(lines))
		for i, line := range lines {
			list[i] = map[string]int{"line": line}
		}
		var result struct{ Breakpoints []debugBinding }

		err := s.CallWithResponse(ctx, "setBreakpoints", map[string]any{"source": map[string]string{"path": path}, "breakpoints": list}, nil, func(raw json.RawMessage) {
			if apply != nil {
				if json.Unmarshal(raw, &result) != nil {
					result.Breakpoints = nil
				}
				apply(path, lines, result.Breakpoints)
			}
		})

		if err != nil {
			if apply != nil && ctx.Err() == nil && len(lines) > 0 {
				bindings := make([]debugBinding, len(lines))
				for i := range bindings {
					bindings[i].Message = err.Error()
				}
				apply(path, lines, bindings)
				continue
			}
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

func (a *App) DebugPause()    { a.debugControl("pause") }
func (a *App) DebugContinue() { a.debugControl("continue") }
func (a *App) DebugStepOver() { a.debugControl("next") }
func (a *App) DebugStepIn()   { a.debugControl("stepIn") }
func (a *App) DebugStepOut()  { a.debugControl("stepOut") }
func (a *App) debugControl(cmd string) {
	r := a.activeDebugPeer()
	if r == nil || r.session == nil || r.busy || a.debugger.run.restarting || (cmd == "pause") != (r.thread == nil) {
		return
	}
	if r.stepping && cmd != "pause" {
		return
	}
	if cmd == "next" || cmd == "stepIn" || cmd == "stepOut" {
		r.stepping = true
	}
	r.busy = true
	a.dismissDebugHover()
	a.refreshDebugControls()
	generation := r.generation
	tid := r.thread
	if tid == nil {
		tid = r.lastThread
	}
	post := a.tasks.post
	go func() {
		ctx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
		defer cancel()
		var err error
		if tid == nil {
			var result struct{ Threads []struct{ ID int } }
			err = r.session.Call(ctx, "threads", nil, &result)
			if err == nil && len(result.Threads) > 0 {
				tid = &result.Threads[0].ID
			}
		}
		if err == nil && tid != nil {
			if cmd == "pause" {
				err = r.session.Call(ctx, cmd, map[string]int{"threadId": *tid}, nil)
			} else {
				err = r.resumeControl(ctx, r.session, cmd, *tid)
			}
		}

		_ = post(func() {
			if r.ctx.Err() != nil || r.generation != generation {
				return
			}
			r.busy = false
			a.refreshDebugControls()
			if err != nil {
				if cmd != "pause" {
					r.stepping = false
				}
				a.StatusError(err.Error())
				return
			}

		})
	}()
}
