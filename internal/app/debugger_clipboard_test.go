package app

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/clipboard"
)

func TestDebugCopyValueUsesClipboardEvaluation(t *testing.T) {
	clipboard.DisableSystem()
	for _, mode := range []string{"full", "failure", "expired"} {
		t.Run(mode, func(t *testing.T) {
			a, r, codec, queued := inspectionTestPeer(t)
			tid := 1
			r.thread = &tid
			r.clipboardContext = true
			a.debugger.panel.frames = []debugFrame{{ID: 7}}
			a.debugger.panel.frameID = 7
			clipboard.Set("previous")
			a.copyDebugValue(debugVariable{Value: "short preview", EvaluateName: "obj.long"})
			var req struct {
				Seq       int
				Command   string
				Arguments struct {
					Expression, Context string
					FrameID             int
				}
			}
			if err := codec.ReceiveInto(&req); err != nil {
				t.Fatal(err)
			}
			if req.Command != "evaluate" || req.Arguments.Expression != "obj.long" || req.Arguments.Context != "clipboard" || req.Arguments.FrameID != 7 {
				t.Fatalf("request = %+v", req)
			}
			if got := clipboard.Get(); got != "previous" {
				t.Fatalf("copied before response: %q", got)
			}
			full := strings.Repeat("abcdef", 1000)
			if err := codec.Send(map[string]any{"type": "response", "request_seq": req.Seq, "success": mode != "failure", "message": "cannot evaluate", "body": map[string]string{"result": full}}); err != nil {
				t.Fatal(err)
			}
			select {
			case apply := <-queued:
				if mode == "expired" {
					a.debugger.panel.epoch++
				}
				apply()
			case <-r.ctx.Done():
				t.Fatal(r.ctx.Err())
			}
			want := full
			if mode == "failure" {
				want = "short preview"
			}
			if mode == "expired" {
				want = "previous"
			}
			if got := clipboard.Get(); got != want {
				t.Fatalf("copied %d characters, want %d", len(got), len(want))
			}
		})
	}
}

func TestDebugCopyValueFallsBackWithoutClipboardSupport(t *testing.T) {
	clipboard.DisableSystem()
	for _, mode := range []string{"unsupported", "no expression", "not paused"} {
		t.Run(mode, func(t *testing.T) {
			a, r, _, _ := inspectionTestPeer(t)
			tid := 1
			r.thread = &tid
			r.clipboardContext = mode != "unsupported"
			a.debugger.panel.frames = []debugFrame{{ID: 0}}
			if mode == "not paused" {
				r.thread = nil
			}
			v := debugVariable{Value: "preview", EvaluateName: "value"}
			if mode == "no expression" {
				v.EvaluateName = ""
			}
			clipboard.Set("previous")
			a.copyDebugValue(v)
			if got := clipboard.Get(); got != v.Value {
				t.Fatalf("fallback = %q", got)
			}
		})
	}
}
