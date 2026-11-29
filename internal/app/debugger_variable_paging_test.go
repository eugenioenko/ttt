package app

import (
	"strconv"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/widgets"
)

func TestDebugExpressionPagesKeepNamedChildrenAndRetryAtSameOffset(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	_, r, codec, queue := inspectionTestPeer(t)
	a.debugger.run = r
	t.Cleanup(func() { a.debugger.run = nil })
	a.tasks.post = func(f func()) error { queue <- f; return nil }
	tid := 0
	r.thread = &tid
	a.debugger.panel.frames = []debugFrame{{ID: 0}}
	tree := a.newDebugExpressionTree()
	n := &widgets.TreeNode{ID: "array", Expanded: true, Expandable: true}
	tree.SetItems([]*widgets.TreeNode{n})
	tree.inspection.values[n] = debugVariable{VariablesReference: 42, debugChildCounts: debugChildCounts{IndexedVariables: 1000000, NamedVariables: 1}}
	reply := func(filter string, offset, count int, success bool, names []string) {
		t.Helper()
		var req struct {
			Seq       int
			Command   string
			Arguments struct {
				Filter                    string
				Start                     *int
				Count, VariablesReference int
			}
		}
		if err := codec.ReceiveInto(&req); err != nil {
			t.Fatal(err)
		}
		arg := req.Arguments
		if req.Command != "variables" || arg.Filter != filter || arg.Start == nil || *arg.Start != offset || arg.Count != count || arg.VariablesReference != 42 {
			t.Fatalf("unexpected request %+v", req)
		}
		var rows []map[string]string
		for _, name := range names {
			rows = append(rows, map[string]string{"name": name, "value": "value"})
		}
		if err := codec.Send(map[string]any{"type": "response", "request_seq": req.Seq, "success": success, "message": "unavailable", "body": map[string]any{"variables": rows}}); err != nil {
			t.Fatal(err)
		}
		select {
		case apply := <-queue:
			apply()
		case <-r.ctx.Done():
			t.Fatal(r.ctx.Err())
		}
	}
	tree.Config.OnExpand(n)
	reply("named", 0, 1, true, []string{"metadata"})
	var names []string
	for i := range debugVariablePageSize {
		names = append(names, strconv.Itoa(i))
	}
	reply("indexed", 0, debugVariablePageSize, true, names)
	marker := n.Children[len(n.Children)-1]
	if len(n.Children) != debugVariablePageSize+2 || tree.inspection.values[n.Children[0]].Name != "metadata" || tree.inspection.pages[marker].start != debugVariablePageSize {
		t.Fatalf("bad first page: %d children", len(n.Children))
	}
	tree.Config.OnCommand("activate", marker)
	tree.Config.OnCommand("activate", marker)
	reply("indexed", debugVariablePageSize, debugVariablePageSize, false, nil)
	if n.Children[len(n.Children)-1] != marker {
		t.Fatal("failed page removed retry action")
	}
	tree.Config.OnCommand("activate", marker)
	reply("indexed", debugVariablePageSize, debugVariablePageSize, true, []string{"200"})
	marker = n.Children[len(n.Children)-1]
	if tree.inspection.pages[marker].start != 201 {
		t.Fatal("short page skipped the remaining elements")
	}
	tree.Config.OnCommand("activate", marker)
	reply("indexed", 201, debugVariablePageSize, true, nil)
	if len(n.Children) != debugVariablePageSize+2 || tree.inspection.values[n.Children[len(n.Children)-1]].Name != "200" || len(tree.inspection.pages) != 0 {
		t.Fatal("empty page did not finish the collection")
	}
}
