package app

import (
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
)

func TestWatchExpressionsUseSelectedFrameAndDropExpiredResults(t *testing.T) {
	a, r, codec, queued := inspectionTestPeer(t)
	p := &a.debugger.panel
	tid := 10
	r.thread = &tid
	p.watch.tree = a.newDebugExpressionTree()
	a.State.WatchExpressions = map[string][]string{"": {"obj.member"}}
	reply := func(frame int, success bool) func() {
		t.Helper()
		var req struct {
			Seq       int
			Command   string
			Arguments struct {
				Expression, Context string
				FrameID             *int
			}
		}
		if err := codec.ReceiveInto(&req); err != nil {
			t.Fatal(err)
		}
		if req.Command != "evaluate" || req.Arguments.Expression != "obj.member" || req.Arguments.Context != "watch" || req.Arguments.FrameID == nil || *req.Arguments.FrameID != frame {
			t.Fatalf("evaluate request = %+v", req)
		}
		if err := codec.Send(map[string]any{"type": "response", "request_seq": req.Seq, "success": success, "message": "out of scope", "body": map[string]any{"result": "41", "variablesReference": 9}}); err != nil {
			t.Fatal(err)
		}
		select {
		case apply := <-queued:
			return apply
		case <-r.ctx.Done():
			t.Fatal(r.ctx.Err())
			return nil
		}
	}
	stop := func(frame int) {
		a.beginDebugInspection()
		a.publishDebugInspection(&debugInspection{frames: []debugFrame{{ID: frame}}, frameID: frame})
	}
	stop(0)
	late := reply(0, true)
	stop(7)
	reply(7, false)()
	node := p.watch.tree.Config.Items[0]
	if !node.Muted || node.Expandable || node.Label != "obj.member — evaluate: out of scope" {
		t.Fatalf("error row = %+v", node)
	}
	late()
	if !node.Muted || node.Expandable {
		t.Fatal("previous frame overwrote the error")
	}
	stop(0)
	reply(0, true)()
	node = p.watch.tree.Config.Items[0]
	if node.Label != "obj.member = 41" || !node.Expandable || p.watch.tree.inspection.values[node].VariablesReference != 9 {
		t.Fatalf("result row = %+v", node)
	}
	a.debugResumed(r)
	node = p.watch.tree.Config.Items[0]
	if node.Label != "obj.member" || node.Expandable {
		t.Fatalf("running row retained expired value: %+v", node)
	}
}

func TestWatchWorkspaceEditsAndRestore(t *testing.T) {
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })
	if err := config.SaveState(config.State{SidebarWidth: 37, WatchExpressions: map[string][]string{"other": {"keep"}}}); err != nil {
		t.Fatal(err)
	}
	a := buildTestApp(t, config.DefaultSettings())
	a.ensureDebugPanel()
	w := &a.debugger.panel.watch
	if w.Expanded() {
		t.Fatal("empty Watch starts expanded")
	}
	a.changeDebugWatch("", "first")
	a.changeDebugWatch("", "second")
	a.changeDebugWatch("first", "renamed")
	a.changeDebugWatch("", "second")
	key := a.debugger.workspaceKey
	if !w.Expanded() || len(w.tree.Config.Items) != 2 || w.tree.Config.Items[0].Label != "renamed" {
		t.Fatalf("edited watches = %+v", w.tree.Config.Items)
	}
	saved := config.LoadState()
	if !slices.Equal(saved.WatchExpressions[key], []string{"renamed", "second"}) || !slices.Equal(saved.WatchExpressions["other"], []string{"keep"}) || saved.SidebarWidth != 37 {
		t.Fatalf("saved state = %+v", saved)
	}
	b := buildTestApp(t, config.DefaultSettings())
	b.ensureDebugPanel()
	w = &b.debugger.panel.watch
	if !w.Expanded() || len(w.tree.Config.Items) != 2 {
		t.Fatal("saved watches did not reopen")
	}
	b.changeDebugWatch("renamed", "")
	b.changeDebugWatch("second", "")
	if w.Expanded() || len(w.tree.Config.Items) != 0 || len(config.LoadState().WatchExpressions[key]) != 0 {
		t.Fatal("removed watches survived")
	}
}
