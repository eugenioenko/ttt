package app

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func TestDebugCopyValueUsesClipboardEvaluation(t *testing.T) {
	clipboard.DisableSystem()
	for _, mode := range []string{"full", "failure", "expired", "copy key", "preview"} {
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
				if mode == "copy key" {
					clipboard.Set("obj.long")
				}
				if mode == "preview" {
					a.copyDebugValue(debugVariable{Value: "new preview"})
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
			if mode == "copy key" {
				want = "obj.long"
			}
			if mode == "preview" {
				want = "new preview"
			}
			if got := clipboard.Get(); got != want {
				t.Fatalf("copied %d characters, want %d", len(got), len(want))
			}
		})
	}
}

func TestDebugVariableMenuRejectsExpiredInspection(t *testing.T) {
	clipboard.DisableSystem()
	for _, mode := range []string{"peer", "epoch", "loading"} {
		t.Run(mode, func(t *testing.T) {
			a := buildTestApp(t, config.DefaultSettings())
			t.Cleanup(func() {
				a.debugger.run = nil
				a.CloseTasks()
			})
			a.debugger.run = &debugRun{}
			node := &widgets.TreeNode{ID: "value"}
			a.debugger.panel.values = map[*widgets.TreeNode]debugVariable{node: {Name: "value", Value: "old preview", EvaluateName: "value"}}
			a.debugger.panel.stale = mode == "loading"
			a.showDebugVariableMenu(nil, node, 0, 0)
			if mode == "loading" {
				if a.Root.TopOverlayWidget() != nil {
					t.Fatal("opened a variable menu for unpublished inspection values")
				}
				return
			}
			menu := a.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
			if mode == "peer" {
				a.debugger.selected = &debugRun{}
			} else {
				a.debugger.panel.epoch++
			}
			clipboard.Set("previous")
			menu.OnExec("copyValue")
			if got := clipboard.Get(); got != "previous" {
				t.Fatalf("stale %s menu copied %q", mode, got)
			}
		})
	}
}

func TestDebugNewerCopyEvaluationWins(t *testing.T) {
	clipboard.DisableSystem()
	a, r, codec, queued := inspectionTestPeer(t)
	tid := 1
	r.thread, r.clipboardContext = &tid, true
	a.debugger.panel.frames = []debugFrame{{ID: 7}}
	clipboard.Set("previous")
	var requests [2]struct{ Seq int }
	for i := range requests {
		a.copyDebugValue(debugVariable{EvaluateName: "value"})
		if err := codec.ReceiveInto(&requests[i]); err != nil {
			t.Fatal(err)
		}
	}
	for i, req := range requests {
		if err := codec.Send(map[string]any{"type": "response", "request_seq": req.Seq, "success": true, "body": map[string]string{"result": "full value"}}); err != nil {
			t.Fatal(err)
		}
		select {
		case apply := <-queued:
			apply()
		case <-r.ctx.Done():
			t.Fatal(r.ctx.Err())
		}
		want := "previous"
		if i == 1 {
			want = "full value"
		}
		if got := clipboard.Get(); got != want {
			t.Fatalf("response %d copied %q, want %q", i, got, want)
		}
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
