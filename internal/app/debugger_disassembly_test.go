package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func TestDisassemblyViewsAndLifetime(t *testing.T) {
	previousDir := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previousDir })
	if err := config.SaveState(config.State{SidebarWidth: 37}); err != nil {
		t.Fatal(err)
	}
	idle := buildTestApp(t, config.DefaultSettings())
	checkIdleMenu := func(app *App, checked string) {
		t.Helper()
		for _, item := range app.debugToolbarMenu() {
			if item.Label != "Debugger View" {
				continue
			}
			if len(item.Submenu) != 3 {
				t.Fatal("idle View menu missing layouts")
			}
			for _, v := range item.Submenu {
				if v.Disabled || v.Checked != menuChecked(v.Command == checked) {
					t.Fatalf("unexpected idle View choice: %+v", v)
				}
			}
			return
		}
		t.Fatal("missing View menu while idle")
	}
	checkIdleMenu(idle, "debug.showSource")
	idle.setDebugView(debugSideBySide)
	if len(idle.assemblyPanes()) != 0 {
		t.Fatal("idle preference opened a pane")
	}
	if saved := config.LoadState(); saved.DebugView != debugSideBySide || saved.SidebarWidth != 37 {
		t.Fatalf("saved state: %+v", saved)
	}
	a := buildTestApp(t, config.DefaultSettings())
	checkIdleMenu(a, "debug.showSourceAndDisassembly")
	_, peer, codec, queue := inspectionTestPeer(t)
	a.debugger.run = peer
	t.Cleanup(func() { a.debugger.run = nil })
	a.tasks.post = func(fn func()) error { queue <- fn; return nil }
	tid := 1
	peer.thread = &tid
	if a.debugViewLabel() != "" {
		t.Fatal("unsupported adapter exposed selector")
	}
	peer.disassembles = true
	if a.canDisassemble() || a.debugViewLabel() != "" {
		t.Fatal("missing instruction pointer enabled disassembly")
	}
	frame := debugFrame{ID: 0, InstructionPointerReference: "opaque"}
	frame.Source.Path = filepath.Join(t.TempDir(), "main.c")
	frame.Line = 1
	if err := os.WriteFile(frame.Source.Path, []byte("int main(void) {}"), 0600); err != nil {
		t.Fatal(err)
	}
	g := a.EditorGroup
	if err := g.OpenFile(frame.Source.Path); err != nil {
		t.Fatal(err)
	}
	source, count := g.ActiveBuffer(), g.TabCount()
	g.Editor.Cursor.Col = 4
	p := &a.debugger.panel
	p.frames = []debugFrame{frame}
	if !a.canDisassemble() || a.debugViewLabel() != "View" {
		t.Fatal("valid frame unavailable")
	}
	peer.stepping, peer.thread = true, nil
	if a.debugViewLabel() != "View" {
		t.Fatal("selector hidden while stepping")
	}
	peer.stepping, peer.thread, p.stale = false, &tid, true
	if a.debugViewLabel() != "View" {
		t.Fatal("selector hidden while the stopped frame loads")
	}
	p.stale = false
	reply := func() func() {
		t.Helper()
		var req struct {
			Seq       int
			Command   string
			Arguments struct {
				MemoryReference   string
				InstructionCount  int
				InstructionOffset int
			}
		}
		if err := codec.ReceiveInto(&req); err != nil {
			t.Fatal(err)
		}
		if req.Command != "disassemble" || req.Arguments.MemoryReference != "opaque" || req.Arguments.InstructionCount < 1 {
			t.Fatalf("unexpected request %+v", req)
		}
		instructions := make([]map[string]string, req.Arguments.InstructionCount)
		for i := range instructions {
			instructions[i] = map[string]string{"presentationHint": "invalid"}
		}
		instructions[-req.Arguments.InstructionOffset] = map[string]string{"address": "0xff", "instruction": "nop"}
		body := map[string]any{"instructions": instructions}
		if err := codec.Send(map[string]any{"type": "response", "success": true, "request_seq": req.Seq, "body": body}); err != nil {
			t.Fatal(err)
		}
		select {
		case apply := <-queue:
			return apply
		case <-peer.ctx.Done():
			t.Fatal(peer.ctx.Err())
			return nil
		}
	}
	peer.disassembles = false
	a.restoreDebugView()
	if g.ActiveDisassemblyPane() != nil || peer.viewInitialized {
		t.Fatal("unsupported frame consumed view preference")
	}
	peer.disassembles = true
	a.publishDebugInspection(&p.debugInspection)
	if len(a.editorGroups()) != 1 || g.TabCount() != count || g.ActiveBuffer() != source || g.Editor.Cursor.Col != 4 {
		t.Fatal("split changed the source tab, group or cursor")
	}
	reply()()
	pane := g.ActiveDisassemblyPane()
	if _, ok := pane.BookmarkOverlay(0); !ok || pane.Buf.Lines[0] != "0xff  nop" {
		t.Fatalf("missing marked instruction: %v", pane.Buf.Lines)
	}
	a.refreshDisassembly()
	stale := reply()
	version := pane.Buf.Version()
	peer.stepping = true
	a.debugResumed(peer)
	a.refreshDisassembly()
	stale()
	if pane.Buf.Version() != version || pane.Buf.Lines[0] != "0xff  nop" {
		t.Fatal("step replaced the visible listing before new instructions arrived")
	}
	peer.thread = &tid
	peer.stepping = false
	if _, marked := pane.BookmarkOverlay(0); marked {
		t.Fatal("stale response restored instruction marker")
	}
	a.setDebugView(debugSourceOnly)
	if len(a.editorGroups()) != 1 || g.ActiveDisassemblyPane() != nil {
		t.Fatal("returning to source kept transient split")
	}
	p.stale = false
	a.setDebugView(debugAssemblyOnly)
	if g.ActiveDisassemblyPane() == nil || len(a.editorGroups()) != 1 {
		t.Fatal("single view created another split")
	}
	reply()()
	a.setDebugView(debugSideBySide)
	reply()()
	a.OpenEditorToSide()
	right := a.EditorGroup
	if right == g || right.ActiveBuffer() != source {
		t.Fatal("failed to open shared file in the second group")
	}
	a.setDebugView(debugAssemblyOnly)
	reply()()
	if groupDebugMode(g) != debugSideBySide || groupDebugMode(right) != debugAssemblyOnly || g.TabCount() != count {
		t.Fatal("second group's view changed the first group")
	}
	a.setDebugView(debugSourceOnly)
	if groupDebugMode(g) != debugSideBySide || right.ActiveBuffer() != source {
		t.Fatal("returning to source affected the wrong group")
	}
	a.closeGroupDisassembly(g)
}

func TestDisassemblyClosePreservesOtherTabs(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	a.SplitEditor()
	right := a.EditorGroup
	previous := right.ActiveFilePath()
	pane := ui.NewDisassemblyPane(0, true)
	pane.PreviousTab = previous
	right.OpenPluginTab(assemblyTab, "Disassembly", pane)
	a.closeGroupDisassembly(right)
	if len(a.editorGroups()) != 2 || right.ActiveFilePath() != previous {
		t.Fatal("lost user's split or previous tab")
	}
}

func TestReplacingSoleDisassemblyTabFollowsSelectedFrame(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	frame := debugFrame{Line: 3, InstructionPointerReference: "pc"}
	frame.Source.Path = filepath.Join(t.TempDir(), "main.c")
	if err := os.WriteFile(frame.Source.Path, []byte("first\nsecond\nthird\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.debugger.panel.frames = []debugFrame{frame}
	a.SplitEditor()
	group := a.EditorGroup
	group.OpenPluginTab(assemblyTab, "Disassembly", ui.NewDisassemblyPane(0, false))
	group.SwitchTab(0)
	group.CloseTab()
	if group.TabCount() != 1 || group.ActiveFilePath() != assemblyTab {
		t.Fatal("expected a group containing only disassembly")
	}
	a.applyDebugView(debugSideBySide)
	pane := group.ActiveDisassemblyPane()
	if a.EditorGroup != group || len(a.editorGroups()) != 2 || pane == nil || group.Editor.Cursor.Line != 2 {
		t.Fatal("replacement did not keep the group and reveal the frame")
	}
	a.showDebugFrameSource(debugFrame{InstructionPointerReference: "runtime-pc"})
	if group.ActiveDisassemblyPane() != pane {
		t.Fatal("frame without source discarded the split")
	}
	frame.Line = 2
	a.showDebugFrameSource(frame)
	if group.ActiveDisassemblyPane() != pane || group.Editor.Cursor.Line != 1 {
		t.Fatal("split did not follow source after the native frame")
	}
	a.applyDebugView(debugAssemblyOnly)
	a.debugger.panel.frames[0].Line = 3
	a.applyDebugView(debugSourceOnly)
	if group.ActiveFilePath() != frame.Source.Path || group.Editor.Cursor.Line != 2 {
		t.Fatal("returning to an existing source tab left its cursor behind")
	}
}
