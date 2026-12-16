package app

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"slices"
	"strconv"
	"sync"

	"github.com/eugenioenko/ttt/v2/internal/dap"
)

func (a *App) activeDebugPeer() *debugRun {
	if a.debugger.selected != nil {
		return a.debugger.selected
	}
	return a.debugger.run
}

func (a *App) runDebugPeer(root, peer *debugRun, target dap.Target, args map[string]any, open dap.OpenChild, deliver func(func()), ready chan<- error) error {
	childrenCtx, cancelChildren := context.WithCancel(peer.ctx)
	var mu sync.Mutex
	var children sync.WaitGroup
	peer.stopChildren = func() {
		mu.Lock()
		cancelChildren()
		mu.Unlock()
		children.Wait()
	}
	defer peer.stopChildren()
	options := dap.SessionOptions{RunInTerminal: func(ctx context.Context, req dap.TerminalRequest) (int, error) {
		return a.runDebugTerminal(ctx, root, peer, req, deliver)
	}}
	options.StartDebugging = func(requestCtx context.Context, request string, config map[string]any, connect dap.OpenChild) error {
		mu.Lock()
		if err := childrenCtx.Err(); err != nil {
			mu.Unlock()
			return err
		}
		children.Add(1)
		mu.Unlock()
		childCtx, cancel := context.WithCancel(childrenCtx)
		child := &debugRun{ctx: childCtx, cancel: cancel, attached: request == "attach", folder: root.folder, file: root.file, languages: root.languages, points: make(chan map[string][]int, 1)}
		childTarget := dap.Target{Name: target.Name, Type: target.Type, Request: request, Folder: root.folder, Arguments: config}
		started := make(chan error, 1)
		deliver(func() {
			if childCtx.Err() == nil {
				a.debugger.peers = append(a.debugger.peers, child)
				a.queueDebugPoints(root)
			}
		})
		go func() {
			defer children.Done()
			err := a.runDebugPeer(root, child, childTarget, config, connect, deliver, started)
			canceled := childCtx.Err() != nil
			cancel()
			deliver(func() {
				a.removeDebugChild(child, peer)
				if err != nil && !canceled {
					a.StatusError(err.Error())
				}
			})
		}()
		select {
		case err := <-started:
			return err
		case <-requestCtx.Done():
			cancel()
			return requestCtx.Err()
		}
	}
	peer.inspectionError = func(err error) { deliver(func() { a.StatusError(err.Error()) }) }
	peer.onBindings = func(path string, lines []int, bindings []debugBinding) {
		deliver(func() {
			if peer.bindings == nil {
				peer.bindings = make(map[string]map[int]debugBinding)
			}
			byLine := make(map[int]debugBinding)
			for i, b := range bindings {
				if i < len(lines) {
					byLine[lines[i]] = b
				}
			}
			peer.bindings[path] = byLine
			a.refreshDebugPanel()
		})
	}
	err := peer.runSession(peer.ctx, func(ctx context.Context, event func(dap.Event)) (*dap.Session, error) {
		return open(ctx, func(e dap.Event) {
			switch e.Name {
			case "breakpoint":
				var b struct {
					Reason     string
					Breakpoint debugBinding
				}
				if json.Unmarshal(e.Body, &b) == nil {
					deliver(func() { a.debugBindingEvent(peer, b.Reason, b.Breakpoint) })
				}
				return
			case "exited":
				var b struct{ ExitCode *int }
				if json.Unmarshal(e.Body, &b) == nil && b.ExitCode != nil {
					deliver(func() {
						a.LogOutput("info", "debug:"+target.Name, i18n.Format("debug.exitCode", i18n.Args{"code": strconv.Itoa(*b.ExitCode)}))
					})
				}
				return
			}
			if e.Name != "output" {
				event(e)
				return
			}
			var body struct{ Category, Output string }
			if json.Unmarshal(e.Body, &body) == nil && body.Output != "" {
				deliver(func() { a.appendDebugOutput(peer, target.Name, body.Category, body.Output) })
			}
		}, options)
	}, target, args, func(s *dap.Session, caps debugCapabilities) {
		deliver(func() {
			caps := caps.withOverrides(a.Settings.Debug.Adapters[target.Type].Overrides)
			peer.session = s
			peer.evaluateForHovers = caps.SupportsEvaluateForHovers
			peer.clipboardContext = caps.SupportsClipboardContext
			peer.disassembles = caps.SupportsDisassembleRequest
			peer.exceptionInfo = caps.SupportsExceptionInfoRequest
			if parent := a.activeDebugPeer(); peer != root && parent.thread == nil {
				a.debugger.selected = peer
			}
			a.refreshDebugControls()
		})
		if ready != nil {
			ready <- nil
			ready = nil
		}
	}, func(tid int, frames []debugFrame, threads []debugThread) {
		deliver(func() {
			a.debugger.selected = peer
			peer.threads = threads
			peer.frames = frames
			a.showDebugStop(peer, tid, frames)
		})
	}, func(replacing bool) {
		deliver(func() {
			if peer.thread == nil && !peer.busy {
				return
			}
			peer.generation++
			peer.busy = replacing
			if replacing {
				peer.thread = nil
				peer.frames = nil
				peer.threads = nil
				if a.activeDebugPeer() == peer {
					a.clearDebugInspection()
				}
				return
			}
			if a.activeDebugPeer() == peer {
				a.debugResumed(peer)
			} else {
				peer.thread = nil
			}
		})
	})
	deliver(func() { a.flushDebugOutput(peer, target.Name) })
	if ready != nil {
		failure := err
		if failure == nil {
			failure = errors.New("child session ended before configuration completed")
		}
		ready <- failure
	}
	return err
}

func (a *App) removeDebugChild(child, parent *debugRun) {
	a.debugger.peers = slices.DeleteFunc(a.debugger.peers, func(r *debugRun) bool { return r == child })
	if a.activeDebugPeer() != child {
		return
	}
	if a.selectPausedPeer() {
		return
	}
	a.debugger.selected = parent
	a.clearDebugInspection()
	a.refreshDebugControls()
}

func (a *App) selectPausedPeer() bool {
	for _, other := range append([]*debugRun{a.debugger.run}, a.debugger.peers...) {
		if other != nil && other.thread != nil && other.ctx.Err() == nil {
			a.debugger.selected = other
			a.showDebugStop(other, *other.thread, other.frames)
			return true
		}
	}
	return false
}
