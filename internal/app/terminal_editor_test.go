//go:build !windows

package app

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/render"
	"github.com/eugenioenko/ttt/internal/ui"
)

func TestEditorTerminalsResolveToTheirOwnGroup(t *testing.T) {
	a := spawnTestApp(t)
	a.Renderer = &render.Renderer{}
	a.Root.SetSize(120, 40)
	frame := func() {
		a.Root.Render(a.Renderer.NextFrame(120, 40))
		resizeTerminals(a)
	}
	frame()

	left := a.EditorGroup
	a.SplitEditor()
	right := a.EditorGroup
	a.activateEditorGroup(left)
	a.SplitEditorDown()
	short := a.EditorGroup
	frame()

	spawn := func() string {
		t.Helper()
		id, err := a.SpawnTerminalSpec(TerminalSpec{Shell: "/bin/cat", InEditor: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.CloseTerminal(id) })
		return id
	}
	shortID := spawn()
	a.activateEditorGroup(right)
	rightID := spawn()
	frame()

	if s, r := short.ContentRect(), right.ContentRect(); s.H == r.H {
		t.Fatalf("groups must differ in height for this test: %+v vs %+v", s, r)
	}
	assertSizes := func(focused string) {
		t.Helper()
		for id, g := range map[string]*ui.EditorGroupWidget{shortID: short, rightID: right} {
			tt := a.terminalByID(id)
			if got, want := tt.Tab.GetRect(), g.ContentRect(); got != want {
				t.Fatalf("with %s focused, %s tab=%+v, its group's area=%+v", focused, id, got, want)
			}
			content := tt.Tab.ContentRect()
			if cols, rows := tt.Term.Size(); cols != content.W || rows != content.H {
				t.Fatalf("with %s focused, %s PTY=%dx%d, its pane=%dx%d", focused, id, cols, rows, content.W, content.H)
			}
			if !g.HasPluginTab(editorTerminalKey(id)) {
				t.Fatalf("%s is not in its group", id)
			}
		}
	}
	assertSizes("right")

	if err := a.FocusTerminal(shortID); err != nil {
		t.Fatal(err)
	}
	frame()
	if a.EditorGroup != short || a.Root.Focused != short || short.ActiveTerminalTab() != a.terminalByID(shortID).Tab {
		t.Fatal("FocusTerminal must activate and focus the terminal's own group")
	}
	assertSizes("short")

	if err := a.FocusTerminal(rightID); err != nil {
		t.Fatal(err)
	}
	frame()
	assertSizes("right")

	a.CloseTerminal(shortID)
	frame()
	if a.terminalByID(shortID) != nil {
		t.Fatal("CloseTerminal must release the terminal")
	}
	for _, g := range a.editorGroups() {
		if g.HasPluginTab(editorTerminalKey(shortID)) {
			t.Fatal("CloseTerminal must close the tab in a group that is not active")
		}
	}
}

func TestMoveTerminalBetweenPanelAndEditor(t *testing.T) {
	a := spawnTestApp(t)
	a.SpawnEditorTerminal()
	if len(a.EditorTerminals) != 1 {
		t.Fatalf("expected 1 editor terminal, got %d", len(a.EditorTerminals))
	}
	id := a.EditorTerminals[0].ID
	if tt := a.terminalByID(id); tt == nil || tt.location() != "editor" {
		t.Fatalf("expected terminal %q in editor, got %+v", id, tt)
	}
	if !a.MoveTerminalToPanel(id) {
		t.Fatalf("MoveTerminalToPanel(%q) returned false", id)
	}
	if tt := a.terminalByID(id); tt == nil || tt.location() != "panel" {
		t.Fatalf("expected terminal %q in panel, got %+v", id, tt)
	}
	if a.EditorGroup.HasPluginTab(editorTerminalKey(id)) {
		t.Fatalf("editor tab %q should be closed after moving to panel", id)
	}
	if !a.MoveTerminalToEditor(id) {
		t.Fatalf("MoveTerminalToEditor(%q) returned false", id)
	}
	if tt := a.terminalByID(id); tt == nil || tt.location() != "editor" {
		t.Fatalf("expected terminal %q back in editor, got %+v", id, tt)
	}
	if !a.EditorGroup.HasPluginTab(editorTerminalKey(id)) {
		t.Fatalf("editor tab %q should be open after moving to editor", id)
	}
	a.CloseTerminal(id)
	if a.terminalByID(id) != nil {
		t.Fatalf("CloseTerminal(%q) must release moved terminal", id)
	}
}

func TestActiveTerminalFollowsTheLastFocusedArea(t *testing.T) {
	a := spawnTestApp(t)
	terminal := func(id string) *ui.TerminalWidget {
		tw := ui.NewTerminalWidget(nil, nil)
		tw.ID = id
		return tw
	}
	assertActive := func(step, want string) {
		t.Helper()
		a.syncActiveTerminal()
		if a.activeTerminalID != want {
			t.Fatalf("%s: active terminal = %q, want %q", step, a.activeTerminalID, want)
		}
	}

	assertActive("no terminals", "")
	a.EditorGroup.OpenPluginTab("terminal:editor", "editor", ui.NewTerminalTabWidget(terminal("editor")))
	a.FocusEditor()
	assertActive("editor terminal focused", "editor")
	a.TerminalPanel.AddTerminal(terminal("first"))
	a.TerminalPanel.AddTerminal(terminal("second"))
	assertActive("panel terminals added without focus", "editor")
	a.Root.SetFocus(a.TerminalPanel)
	assertActive("panel focused", "second")
	a.TerminalPanel.SetActive(0)
	assertActive("panel tab switched", "first")
	a.Root.SetFocus(a.Sidebar)
	assertActive("sidebar focused after the panel", "first")
	a.FocusEditor()
	assertActive("editor focused", "editor")
	a.Root.SetFocus(a.Sidebar)
	assertActive("sidebar focused after the editor", "editor")
	a.EditorGroup.NewFile()
	assertActive("editor terminal replaced by a file", "")
}
