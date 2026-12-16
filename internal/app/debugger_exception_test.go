package app

import (
	"github.com/eugenioenko/ttt/v2/internal/config"
	"testing"
)

func TestDebugExceptionDetailsBelongToTheOriginalStop(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	_, peer, codec, queue := inspectionTestPeer(t)
	a.debugger.run = peer
	t.Cleanup(func() { a.debugger.run = nil })
	a.tasks.post = func(f func()) error { queue <- f; return nil }
	tid := 0
	e := &debugException{text: "adapter fallback"}
	peer.thread = &tid
	peer.threads = []debugThread{{ID: tid, exception: e}}
	a.showDebugStop(peer, tid, nil)
	if e.requested || a.Status.Notification != e.text {
		t.Fatalf("unsupported exceptionInfo fallback: %q", a.Status.Notification)
	}
	peer.exceptionInfo = true
	a.showDebugStop(peer, tid, nil)
	var req struct {
		Seq       int
		Command   string
		Arguments struct{ ThreadID *int }
	}
	if err := codec.ReceiveInto(&req); err != nil {
		t.Fatal(err)
	}
	if req.Command != "exceptionInfo" || req.Arguments.ThreadID == nil || *req.Arguments.ThreadID != tid {
		t.Fatalf("exception request = %+v", req)
	}
	replacement := &debugException{text: "new stop"}
	peer.threads[0].exception = replacement
	a.notifyDebugException(replacement, nil)
	if err := codec.Send(map[string]any{"type": "response", "request_seq": req.Seq, "success": true, "body": map[string]any{"exceptionId": "ValueError", "description": "bad input"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case apply := <-queue:
		apply()
	case <-peer.ctx.Done():
		t.Fatal(peer.ctx.Err())
	}
	if e.label() != "ValueError: bad input" || a.Status.Notification != replacement.text {
		t.Fatalf("old stop = %q, current notice = %q", e.label(), a.Status.Notification)
	}
}
