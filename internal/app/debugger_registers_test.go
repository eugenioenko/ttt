package app

import (
	"encoding/json"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/term"
)

func TestRegisterTabsAcrossStops(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	_, r, codec, queued := inspectionTestPeer(t)
	a.debugger.run = r
	a.tasks.post = func(fn func()) error { queued <- fn; return nil }
	a.ensureDebugPanel()
	p := &a.debugger.panel
	reply := func(command, body string) {
		t.Helper()
		var req struct {
			Seq     int
			Command string
		}
		if err := codec.ReceiveInto(&req); err != nil {
			t.Fatal(err)
		}
		if req.Command != command {
			t.Fatalf("got %s, want %s", req.Command, command)
		}
		if err := codec.Send(map[string]any{"type": "response", "success": true, "request_seq": req.Seq, "body": json.RawMessage(body)}); err != nil {
			t.Fatal(err)
		}
		select {
		case apply := <-queued:
			apply()
		case <-r.ctx.Done():
			t.Fatal(r.ctx.Err())
		}
	}
	for i, value := range []string{"0", "1"} {
		a.showDebugStop(r, 1, []debugFrame{{ID: i + 1, Name: "main"}})
		reply("scopes", `{"scopes":[{"name":"Locals","variablesReference":11},{"name":"CPU","presentationHint":"registers","expensive":true,"variablesReference":22}]}`)
		reply("variables", `{"variables":[{"name":"count","value":"1"}]}`)
		if p.stale || p.frameID != i+1 || p.scopes[0].Children[0].Label != "count = 1" {
			t.Fatal("locals waited for registers")
		}
		reply("variables", `{"variables":[{"name":"General Purpose Registers","variablesReference":33}]}`)
		reply("variables", `{"variables":[{"name":"rflags","variablesReference":44}]}`)
		reply("variables", `{"variables":[{"name":"ZF","value":"`+value+`"},{"name":"CF","value":"0"}]}`)
		if len(p.inspectionTabs.Config.Items) != 3 {
			t.Fatal("missing flags tab")
		}
		if i == 0 {
			p.inspectionTabs.Config.OnTabClick(2)
		}
		if p.inspectionTabs.ActiveID() != "flags" {
			t.Fatal("lost flags selection")
		}
		if p.variablesSection.Children[2] != p.flagsScroll || len(p.flagsLayout.Children) != 2 {
			t.Fatal("missing wrapped flag cells")
		}
		if wide, narrow := p.flagsLayout.HeightForWidth(8), p.flagsLayout.HeightForWidth(7); wide != 2 || narrow != 4 {
			t.Fatalf("flag layout heights = %d, %d; want 2, 4", wide, narrow)
		}
		for _, n := range p.registerFlags() {
			if changed := n.LabelStyle == term.StyleDiffModified; changed != (i == 1 && n.Label == "ZF = 1") {
				t.Fatalf("unexpected highlight on %q: %v", n.Label, changed)
			}
		}
	}
}
