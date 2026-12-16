//go:build !windows

package app

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/render"
	"github.com/eugenioenko/ttt/v2/internal/ui"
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
	a.Renderer = &render.Renderer{}
	a.Root.SetSize(120, 40)
	frame := func() {
		a.Root.Render(a.Renderer.NextFrame(120, 40))
		resizeTerminals(a)
	}
	frame()
	padding := 4
	id, err := a.SpawnTerminalSpec(TerminalSpec{Shell: "/bin/cat", InEditor: true, PaddingX: &padding})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.CloseTerminal(id) })
	original := *a.terminalByID(id)
	frame()
	a.ContentSplit.BottomH = 1
	if !a.MoveTerminalToPanel(id) {
		t.Fatalf("MoveTerminalToPanel(%q) returned false", id)
	}
	tt := a.terminalByID(id)
	if tt == nil || tt.location() != "panel" || tt.Term != original.Term || tt.Widget != original.Widget {
		t.Fatalf("expected the same terminal %q in panel, got %+v", id, tt)
	}
	if a.EditorGroup.HasPluginTab(editorTerminalKey(id)) || len(a.EditorTerminals) != 0 {
		t.Fatalf("editor tab %q should be detached after moving to panel", id)
	}
	frame()
	if !a.ContentSplit.ShowBottom || a.Root.Focused != a.TerminalPanel || a.ContentSplit.BottomH < ui.MinPanelHeight {
		t.Fatal("expected the moved terminal in a usable, focused panel")
	}
	panelRect := a.ContentSplit.BottomRect()
	panelContent := a.TerminalPanel.ContentRectFor(tt.Widget, ui.Rect{W: panelRect.W, H: panelRect.H - 2}, tt.Widget.ScrollbarReserved())
	if cols, rows := tt.Term.Size(); cols != panelContent.W || rows != panelContent.H {
		t.Fatalf("panel PTY size = %dx%d, want %dx%d", cols, rows, panelContent.W, panelContent.H)
	}
	if !a.MoveTerminalToEditor(id) {
		t.Fatalf("MoveTerminalToEditor(%q) returned false", id)
	}
	tt = a.terminalByID(id)
	if tt == nil || tt.location() != "editor" || tt.Term != original.Term || tt.Widget != original.Widget {
		t.Fatalf("expected the same terminal %q back in the editor, got %+v", id, tt)
	}
	if a.ContentSplit.ShowBottom || a.TerminalPanel.Count() != 0 || len(a.Terminals) != 0 {
		t.Fatal("expected the empty terminal panel to close")
	}
	if !a.EditorGroup.HasPluginTab(editorTerminalKey(id)) || a.Root.Focused != a.EditorGroup {
		t.Fatalf("editor tab %q should be selected and focused after moving to editor", id)
	}
	if tt.editorTitle != "cat" || tt.Label != "" || tt.Tab.PaddingX != padding {
		t.Fatalf("round trip changed title, label, or padding: %q, %q, %d", tt.editorTitle, tt.Label, tt.Tab.PaddingX)
	}
	frame()
	editorContent := tt.Tab.ContentRect()
	if cols, rows := tt.Term.Size(); cols != editorContent.W || rows != editorContent.H {
		t.Fatalf("editor PTY size = %dx%d, want %dx%d", cols, rows, editorContent.W, editorContent.H)
	}
	a.CloseTerminal(id)
	if a.terminalByID(id) != nil {
		t.Fatalf("CloseTerminal(%q) must release moved terminal", id)
	}
}

func TestMoveTerminalPreservesFullscreenAndTracksPaddingSettings(t *testing.T) {
	a := spawnTestApp(t)
	a.Renderer = &render.Renderer{}
	a.Root.SetSize(120, 40)
	a.Root.Render(a.Renderer.NextFrame(120, 40))
	id, err := a.SpawnTerminalSpec(TerminalSpec{Shell: "/bin/cat", InEditor: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.CloseTerminal(id) })
	fullHeight := a.ContentSplit.GetRect().H - 1
	a.ContentSplit.ShowBottom = true
	a.ContentSplit.BottomH = fullHeight
	if !a.MoveTerminalToPanel(id) || a.ContentSplit.BottomH != fullHeight {
		t.Fatal("moving a terminal to the panel changed its fullscreen size")
	}

	settings := *a.Settings
	settings.Terminal.PaddingX = 4
	a.ApplySettings(settings)
	if !a.MoveTerminalToEditor(id) {
		t.Fatal("failed to move terminal back to the editor")
	}
	if got := a.EditorTerminals[0].Tab.PaddingX; got != 4 {
		t.Errorf("restored editor padding = %d, want 4 after settings change", got)
	}
}

func TestMovePanelTerminalToEditorUsesConfiguredPadding(t *testing.T) {
	zero := 0
	for _, tc := range []struct {
		name     string
		override *int
		want     int
	}{
		{name: "global", want: 4},
		{name: "explicit zero", override: &zero, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := spawnTestApp(t)
			a.Settings.Terminal.PaddingX = 4
			id, err := a.SpawnTerminalSpec(TerminalSpec{Shell: "/bin/cat", PaddingX: tc.override})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { a.CloseTerminal(id) })
			if !a.MoveTerminalToEditor(id) {
				t.Fatal("failed to move panel terminal to editor")
			}
			if got := a.EditorTerminals[0].Tab.PaddingX; got != tc.want {
				t.Errorf("editor padding = %d, want %d", got, tc.want)
			}
		})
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

func TestRenameEditorTerminalKeepsSessionAndName(t *testing.T) {
	a := spawnTestApp(t)
	a.Renderer = &render.Renderer{}
	a.Root.SetSize(120, 40)
	a.Root.Render(a.Renderer.NextFrame(120, 40))
	left := a.EditorGroup
	a.SplitEditor()
	right := a.EditorGroup
	spawn := func() string {
		t.Helper()
		id, err := a.SpawnTerminalSpec(TerminalSpec{Shell: "/bin/cat", InEditor: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.CloseTerminal(id) })
		return id
	}
	id := spawn()
	a.activateEditorGroup(left)
	otherID := spawn()
	original := *a.terminalByID(id)
	tabTitle := func(g *ui.EditorGroupWidget, id string) string {
		t.Helper()
		for i, tab := range g.TabBar.Tabs {
			if g.PluginTabKey(i) == editorTerminalKey(id) {
				return tab.Name
			}
		}
		t.Fatalf("terminal %s has no tab in its group", id)
		return ""
	}

	if !a.renameEditorTerminal(id, "  build  ") {
		t.Fatal("renameEditorTerminal returned false for a valid name")
	}
	tt := a.terminalByID(id)
	if tt.editorTitle != "build" || tabTitle(right, id) != "build" {
		t.Fatalf("title = %q, tab = %q, want trimmed %q", tt.editorTitle, tabTitle(right, id), "build")
	}
	if tt.Term != original.Term || tt.Widget != original.Widget || tt.Tab != original.Tab || tt.Label != "" {
		t.Fatal("rename must keep the terminal session, widget, tab, and panel label")
	}
	if got := a.terminalByID(otherID).editorTitle; got != "cat" || tabTitle(left, otherID) != "cat" {
		t.Fatalf("rename changed another terminal: %q", got)
	}

	for _, blank := range []string{"", "   ", "\t"} {
		if a.renameEditorTerminal(id, blank) || a.terminalByID(id).editorTitle != "build" || tabTitle(right, id) != "build" {
			t.Fatalf("blank name %q replaced the title", blank)
		}
	}

	a.activateEditorGroup(right)
	right.FocusPluginTab(editorTerminalKey(id))
	right.MoveActiveTabTo(left)
	if a.editorTerminalGroup(id) != left || tabTitle(left, id) != "build" {
		t.Fatal("moving the tab to another group lost the name")
	}

	if !a.MoveTerminalToPanel(id) {
		t.Fatal("MoveTerminalToPanel failed")
	}
	for _, label := range a.TerminalPanel.TabBar.Labels {
		if label != "" {
			t.Fatalf("panel tab has label %q, want numbered tabs only", label)
		}
	}
	if !a.MoveTerminalToEditor(id) || tabTitle(a.editorTerminalGroup(id), id) != "build" {
		t.Fatal("round trip through the panel lost the name")
	}
}
