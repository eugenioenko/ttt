package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/config/debugadapter"
	"github.com/eugenioenko/ttt/v2/internal/dap"
	"github.com/eugenioenko/ttt/v2/internal/dap/providers/delve"
	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
)

func TestRestartCurrentDebugTarget(t *testing.T) {
	for _, request := range []string{"launch", "attach"} {
		for _, native := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/native=%v", request, native), func(t *testing.T) {
				listener, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = listener.Close() })
				settings := config.DefaultSettings()
				settings.Debug.Adapters = map[string]debugadapter.Config{"fixture": {Transport: "tcp", Address: listener.Addr().String()}}
				a := buildTestApp(t, settings)
				a.ensureDebugPanel()
				queue := make(chan func(), 30)
				a.tasks.post = func(f func()) error { queue <- f; return nil }
				done := make(chan error, 1)
				result := done
				go func() { done <- serveRestartFixture(listener, request, native) }()
				a.prepareDebugTarget(dap.Target{Name: "fixture", Type: "fixture", Folder: t.TempDir(), Request: request, Arguments: map[string]any{"pid": 417}})
				until := func(ready func() bool) {
					t.Helper()
					deadline := time.After(5 * time.Second)
					for !ready() {
						select {
						case f := <-queue:
							f()
						case err := <-result:
							if err != nil {
								t.Fatal(err)
							}
							result = nil
						case <-deadline:
							t.Fatal("timed out waiting for debugger")
						}
					}
				}
				paused := func(id int) bool {
					r := a.debugger.run
					return r != nil && r.thread != nil && *r.thread == id && a.canRestartDebugging()
				}
				until(func() bool { return paused(1) })
				first := a.debugger.run
				a.restartDebugging()
				a.restartDebugging()
				until(func() bool { return paused(2) })
				if (first == a.debugger.run) != native {
					t.Fatal("unexpected adapter session after restart")
				}
				a.StopDebugging()
				until(func() bool { return a.debugger.run == nil })
				if result != nil {
					if err := <-result; err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}

func serveRestartFixture(listener net.Listener, request string, native bool) error {
	var trace []string
	generation := 0
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		err = func() error {
			defer func() { _ = conn.Close() }()
			if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				return err
			}
			codec := jsonrpc.NewCodec(conn, conn)
			event := func(name string, body any) error {
				return codec.Send(map[string]any{"type": "event", "event": name, "body": body})
			}
			response := func(seq int, body any) error {
				return codec.Send(map[string]any{"type": "response", "request_seq": seq, "success": true, "body": body})
			}
			var restart int
			for {
				var req struct {
					Seq       int
					Command   string
					Arguments json.RawMessage
				}
				if err := codec.ReceiveInto(&req); err != nil {
					return err
				}
				var body any
				switch req.Command {
				case "initialize":
					body = map[string]bool{"supportsConfigurationDoneRequest": true, "supportsRestartRequest": native}
				case request, "restart":
					trace = append(trace, req.Command)
					if req.Command == request && string(req.Arguments) != `{"pid":417}` {
						return fmt.Errorf("target changed: %s", req.Arguments)
					}
					generation++
					if err := event("initialized", nil); err != nil {
						return err
					}
					if req.Command == "restart" {
						restart = req.Seq
						continue
					}
				case "configurationDone":
					if err := event("stopped", map[string]int{"threadId": generation}); err != nil {
						return err
					}
					if restart != 0 {
						if err := response(restart, nil); err != nil {
							return err
						}
						restart = 0
					}
				case "stackTrace":
					body = map[string]any{"stackFrames": []any{}}
				case "disconnect":
					trace = append(trace, req.Command)
					var args struct{ TerminateDebuggee *bool }
					if err := json.Unmarshal(req.Arguments, &args); err != nil || args.TerminateDebuggee == nil || *args.TerminateDebuggee != (request == "launch") {
						return fmt.Errorf("unsafe disconnect for %s: %s", request, req.Arguments)
					}
					return response(req.Seq, nil)
				default:
					return fmt.Errorf("unexpected request %s", req.Command)
				}
				if err := response(req.Seq, body); err != nil {
					return err
				}
			}
		}()
		if err != nil {
			return err
		}
		if generation >= 2 {
			want := []string{request, "restart", "disconnect"}
			if !native {
				want = []string{request, "disconnect", request, "disconnect"}
			}
			if !slices.Equal(trace, want) {
				return fmt.Errorf("request order %v, want %v", trace, want)
			}
			return nil
		}
	}
}

func TestRestartPreservesDelveAddressAttach(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	target := dap.Target{Request: "attach", Arguments: map[string]any{"port": listener.Addr().(*net.TCPAddr).Port}}
	s, err := (delve.Provider{}).Open(ctx, target, map[string]any{"mode": "remote"}, nil, dap.SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	a := buildTestApp(t, config.DefaultSettings())
	r := &debugRun{ctx: ctx, cancel: cancel, attached: true, session: s}
	a.debugger.run = r
	if !a.debugRestartMenuItem().Disabled {
		t.Fatal("restart offered on a single-client endpoint")
	}
	a.restartDebugging()
	if r.relaunch || ctx.Err() != nil {
		t.Fatal("restart disconnected the active attach target")
	}
}

type restartWriteBarrier struct {
	net.Conn
	stopReceived chan struct{}
	ctx          context.Context
}

func (c restartWriteBarrier) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if err == nil && bytes.Contains(p, []byte(`"command":"restart"`)) {
		select {
		case <-c.stopReceived:
		case <-c.ctx.Done():
		}
	}
	return n, err
}

func TestRestartRechecksStopReceivedDuringWrite(t *testing.T) {
	for _, message := range []string{"notStopped", "inspection temporarily unavailable"} {
		t.Run(message, func(t *testing.T) { testRestartDuringWrite(t, message) })
	}
}

func testRestartDuringWrite(t *testing.T, message string) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	client, adapter := net.Pipe()
	defer func() { _ = adapter.Close() }()
	barrier := restartWriteBarrier{client, make(chan struct{}), ctx}
	r := &debugRun{points: make(chan map[string][]int, 1)}
	r.points <- nil
	paused, resumed := make(chan struct{}, 1), make(chan struct{}, 1)
	finished := make(chan error, 1)
	restarted := make(chan error, 1)
	go func() {
		finished <- r.runSession(ctx, func(_ context.Context, event func(dap.Event)) (*dap.Session, error) {
			return dap.NewSession(barrier, func(e dap.Event) {
				event(e)
				if e.Name == "stopped" {
					close(barrier.stopReceived)
				}
			}), nil
		}, dap.Target{Request: "launch"}, nil, func(*dap.Session, debugCapabilities) { go func() { restarted <- r.restart(ctx) }() }, func(int, []debugFrame, []debugThread) { paused <- struct{}{} }, func(bool) { resumed <- struct{}{} })
	}()
	deadline, _ := ctx.Deadline()
	if err := adapter.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	codec := jsonrpc.NewCodec(adapter, adapter)
	read := func(cmd string) int {
		t.Helper()
		var req struct {
			Seq     int
			Command string
		}
		if err := codec.ReceiveInto(&req); err != nil {
			t.Fatal(err)
		}
		if req.Command != cmd {
			t.Fatalf("wanted %s, got %s", cmd, req.Command)
		}
		return req.Seq
	}
	send := func(packet any) {
		t.Helper()
		if err := codec.Send(packet); err != nil {
			t.Fatal(err)
		}
	}
	reply := func(seq int, body any) {
		send(map[string]any{"type": "response", "request_seq": seq, "success": true, "body": body})
	}
	reply(read("initialize"), map[string]bool{"supportsRestartRequest": true})
	reply(read("launch"), nil)
	send(map[string]string{"type": "event", "event": "initialized"})
	restart := read("restart")
	send(map[string]any{"type": "event", "event": "stopped", "body": map[string]any{"threadId": 7, "allThreadsStopped": true}})
	reply(read("stackTrace"), nil)
	reply(read("threads"), nil)
	select {
	case <-paused:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	reply(restart, nil)
	send(map[string]any{"type": "response", "request_seq": read("stackTrace"), "success": false, "message": message})
	select {
	case err := <-restarted:
		wantResumed := message == "notStopped"
		if (err == nil) != wantResumed || (len(resumed) != 0) != wantResumed {
			t.Fatalf("probe %q returned %v, resumed=%v", message, err, len(resumed) != 0)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	send(map[string]string{"type": "event", "event": "terminated"})
	reply(read("disconnect"), nil)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}

func TestRestartTimeoutEndsSession(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	_, r, _, queue := inspectionTestPeer(t)
	r.ctx, r.cancel = context.WithCancel(r.ctx)
	r.restart = func(context.Context) error { return context.DeadlineExceeded }
	a.debugger.run = r
	a.tasks.post = func(f func()) error { queue <- f; return nil }
	a.restartDebugging()
	select {
	case apply := <-queue:
		apply()
	case <-r.ctx.Done():
		t.Fatal(r.ctx.Err())
	}
	if r.ctx.Err() != context.Canceled || !r.restarting {
		t.Fatal("timed-out session allowed new controls")
	}
}
