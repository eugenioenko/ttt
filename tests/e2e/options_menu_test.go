package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/ui"

	"github.com/gdamore/tcell/v3"
)

func findMenuCommand(items []ui.ContextMenuItem, command string) (ui.ContextMenuItem, bool) {
	for _, item := range items {
		if item.Command == command {
			return item, true
		}
		if found, ok := findMenuCommand(item.Submenu, command); ok {
			return found, true
		}
	}
	return ui.ContextMenuItem{}, false
}

func TestOptionsMenuToggleLineNumbers(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	if !h.app.Settings.Editor.LineNumbers {
		t.Fatal("line numbers should be enabled by default")
	}

	h.exec("options.toggleLineNumbers")

	if h.app.Settings.Editor.LineNumbers {
		t.Error("line numbers should be disabled after toggle")
	}
	if h.app.EditorGroup.LineNumbers {
		t.Error("editor group line numbers should be disabled after toggle")
	}
	if h.app.EditorGroup.Editor.LineNumbers {
		t.Error("editor pane line numbers should be disabled after toggle")
	}

	h.exec("options.toggleLineNumbers")

	if !h.app.Settings.Editor.LineNumbers {
		t.Error("line numbers should be re-enabled after second toggle")
	}
	if !h.app.EditorGroup.LineNumbers {
		t.Error("editor group line numbers should be re-enabled after second toggle")
	}
	if !h.app.EditorGroup.Editor.LineNumbers {
		t.Error("editor pane line numbers should be re-enabled after second toggle")
	}
}

func TestOptionsMenuToggleWordWrap(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	if h.app.Settings.Editor.WordWrap {
		t.Fatal("word wrap should be disabled by default")
	}

	h.exec("options.toggleWordWrap")

	if !h.app.Settings.Editor.WordWrap {
		t.Error("word wrap should be enabled after toggle")
	}

	h.exec("options.toggleWordWrap")

	if h.app.Settings.Editor.WordWrap {
		t.Error("word wrap should be disabled after second toggle")
	}
}

func TestPresentationSubmenusLiveOnlyInOptions(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()
	h.app.EditorGroup.OpenDiff("existing.go", diff.FileDiff{}, []string{"old"}, []string{"new"}, true)
	dv := h.app.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		t.Fatal("expected active diff")
	}

	options := h.app.BuildOptionsMenu()
	for _, command := range []string{"options.useSplitDiff", "options.useUnifiedDiff", "options.useChangesOnlyDiff", "options.useFullFileDiff", "options.toggleDiffWordWrap", "options.toggleDiffHighContrast", "options.toggleDiffCollapsedEmphasis", "options.useGitFileTree", "options.useGitFileList", "changes.expandAll", "changes.collapseAll"} {
		if _, ok := findMenuCommand(options, command); !ok {
			t.Errorf("Options menu missing %s", command)
		}
	}
	changes := h.app.BuildChangesPanelMenu()
	for _, command := range []string{"changes.viewAll", "changes.expandAllWorkingTree", "changes.collapseAllWorkingTree", "git.newBranch"} {
		if _, ok := findMenuCommand(changes, command); !ok {
			t.Errorf("Changes menu missing contextual command %s", command)
		}
	}
	for _, menu := range [][]ui.ContextMenuItem{changes, h.app.BuildChangesContextMenu()} {
		for _, command := range []string{"options.useSplitDiff", "options.useGitFileTree"} {
			if _, ok := findMenuCommand(menu, command); ok {
				t.Errorf("Changes menu should not contain %s", command)
			}
		}
	}
	if item, ok := findMenuCommand(options, "options.useGitFileList"); !ok || item.Checked != ui.MenuChecked {
		t.Fatalf("List should be the checked default: item=%+v found=%v", item, ok)
	}
	h.exec("options.useGitFileTree")
	if item, ok := findMenuCommand(h.app.BuildOptionsMenu(), "options.useGitFileTree"); !ok || item.Checked != ui.MenuChecked {
		t.Fatalf("Options menu did not check Tree: item=%+v found=%v", item, ok)
	}

	h.exec("options.useUnifiedDiff")
	h.exec("options.useFullFileDiff")
	h.exec("options.toggleDiffWordWrap")
	h.exec("options.toggleDiffHighContrast")
	h.exec("options.toggleDiffCollapsedEmphasis")
	if dv.Mode() != ui.DiffModeUnified || dv.ContextMode() != ui.DiffContextFullFile || dv.WrapMode() != ui.DiffWrapOn || !dv.DiffHighContrast() {
		t.Fatalf("live inherited diff = mode %v context %v wrap %v contrast %v", dv.Mode(), dv.ContextMode(), dv.WrapMode(), dv.DiffHighContrast())
	}
	if h.app.Settings.Editor.DiffMode != config.DiffModeUnified || h.app.Settings.Editor.DiffContext != config.DiffContextFull || !h.app.Settings.Editor.DiffWordWrap || !h.app.Settings.Editor.DiffHighContrast {
		t.Fatalf("in-memory settings = %+v", h.app.Settings.Editor)
	}

	data, err := os.ReadFile(filepath.Join(h.dir, "config", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved config.Settings
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Editor.DiffMode != config.DiffModeUnified || saved.Editor.DiffContext != config.DiffContextFull || !saved.Editor.DiffWordWrap || !saved.Editor.DiffHighContrast || !saved.Editor.DiffCollapsedEmphasis {
		t.Fatalf("saved diff settings = %+v", saved.Editor)
	}
}

func TestLegacyDiffContextCommandsAliasWithoutDuplicatePaletteRows(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()
	h.app.EditorGroup.OpenDiff("legacy.go", diff.FileDiff{}, []string{"old"}, []string{"new"}, false)
	dv := h.app.EditorGroup.ActiveDiffWidget()
	h.exec("diff.extendedView")
	if dv.ContextMode() != ui.DiffContextFullFile {
		t.Fatalf("legacy extended alias context = %v", dv.ContextMode())
	}
	h.exec("diff.compactView")
	if dv.ContextMode() != ui.DiffContextChangesOnly {
		t.Fatalf("legacy compact alias context = %v", dv.ContextMode())
	}
	for _, registered := range h.app.Reg.List() {
		if registered.ID == "diff.extendedView" || registered.ID == "diff.compactView" {
			t.Fatalf("legacy alias leaked into visible command UI: %+v", registered)
		}
	}
}

func TestOptionsDiffDefaultsRespectPerPropertyOverrides(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()
	h.app.EditorGroup.OpenDiff("first.go", diff.FileDiff{}, []string{"old"}, []string{"new"}, true)
	first := h.app.EditorGroup.ActiveDiffWidget()
	first.SetMode(ui.DiffModeUnified)
	h.app.EditorGroup.OpenDiff("second.go", diff.FileDiff{}, []string{"old"}, []string{"new"}, true)
	second := h.app.EditorGroup.ActiveDiffWidget()
	second.SetWrapMode(ui.DiffWrapOn)

	h.exec("options.useUnifiedDiff")
	h.exec("options.toggleDiffWordWrap")
	h.exec("options.useSplitDiff")
	h.exec("options.toggleDiffWordWrap")
	if first.Mode() != ui.DiffModeUnified || first.WrapMode() != ui.DiffWrapOff {
		t.Fatalf("first override/inheritance = mode %v wrap %v", first.Mode(), first.WrapMode())
	}
	if second.Mode() != ui.DiffModeSplit || second.WrapMode() != ui.DiffWrapOn {
		t.Fatalf("second override/inheritance = mode %v wrap %v", second.Mode(), second.WrapMode())
	}
}

func TestOptionsMenuSetGutterStyle(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	if h.app.Settings.Editor.GutterStyle != "compact" {
		t.Fatalf("expected default gutter style 'compact', got %q", h.app.Settings.Editor.GutterStyle)
	}

	h.app.SetGutterStyle("minimal")
	h.redraw()

	if h.app.Settings.Editor.GutterStyle != "minimal" {
		t.Errorf("expected gutter style 'minimal', got %q", h.app.Settings.Editor.GutterStyle)
	}
	if h.app.EditorGroup.GutterStyle != "minimal" {
		t.Errorf("expected editor group gutter style 'minimal', got %q", h.app.EditorGroup.GutterStyle)
	}
	if h.app.EditorGroup.Editor.GutterStyle != "minimal" {
		t.Errorf("expected editor pane gutter style 'minimal', got %q", h.app.EditorGroup.Editor.GutterStyle)
	}

	h.app.SetGutterStyle("extended")
	h.redraw()

	if h.app.Settings.Editor.GutterStyle != "extended" {
		t.Errorf("expected gutter style 'extended', got %q", h.app.Settings.Editor.GutterStyle)
	}
}

func TestOptionsMenuSetTabSize(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	if h.app.Settings.Editor.TabSize != 4 {
		t.Fatalf("expected default tab size 4, got %d", h.app.Settings.Editor.TabSize)
	}

	h.app.Settings.Editor.TabSize = 2
	h.app.EditorGroup.TabSize = 2
	h.app.EditorGroup.SetTabSize(2)
	h.redraw()

	if h.app.Settings.Editor.TabSize != 2 {
		t.Errorf("expected tab size 2, got %d", h.app.Settings.Editor.TabSize)
	}
	if h.app.EditorGroup.TabSize != 2 {
		t.Errorf("expected editor group tab size 2, got %d", h.app.EditorGroup.TabSize)
	}

	h.app.Settings.Editor.TabSize = 8
	h.app.EditorGroup.TabSize = 8
	h.app.EditorGroup.SetTabSize(8)
	h.redraw()

	if h.app.Settings.Editor.TabSize != 8 {
		t.Errorf("expected tab size 8, got %d", h.app.Settings.Editor.TabSize)
	}
}

func TestOptionsMenuBarPresent(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	h.assertContains("Options")
}

func TestOptionsMenuDynamicChecked(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	item, found := findMenuCommand(h.app.BuildOptionsMenu(), "options.toggleLineNumbers")
	if !found || item.Checked != ui.MenuChecked {
		t.Fatalf("expected checked Line Numbers, got %+v (found=%v)", item, found)
	}

	h.exec("menu.options")
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyRight, tcell.ModNone)
	h.assertContains("Line Numbers")
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyEnter, tcell.ModNone)

	if h.app.Root.HasOverlay() || h.app.Settings.Editor.LineNumbers {
		t.Fatal("choosing Line Numbers in Editor should close the menu and disable line numbers")
	}
	item, found = findMenuCommand(h.app.BuildOptionsMenu(), "options.toggleLineNumbers")
	if !found || item.Checked != ui.MenuUnchecked {
		t.Fatalf("expected unchecked Line Numbers after toggle, got %+v (found=%v)", item, found)
	}
}

func TestSemanticHighlightingSettingsAndOptions(t *testing.T) {
	h := openSettings(t)
	defer h.stop()
	clickRowControl(t, h, "LSP", "LSP")

	const command = "options.toggleLSPSemanticTokens"
	const label = "Semantic Highlighting"
	if item, found := findMenuCommand(h.app.BuildOptionsMenu(), command); !found || item.Checked != ui.MenuUnchecked {
		t.Fatalf("expected unchecked Semantic Highlighting, got %+v", item)
	}
	clickRowControl(t, h, label, uncheckedBox)
	if h.app.Settings.LSP.IsSemanticTokensEnabled() {
		t.Fatal("semantic highlighting enabled before Apply")
	}
	clickRowControl(t, h, "Apply", "Apply")
	if item, _ := findMenuCommand(h.app.BuildOptionsMenu(), command); item.Checked != ui.MenuChecked {
		t.Fatal("applying Settings did not check the menu item")
	}
	if !config.LoadSettings().LSP.IsSemanticTokensEnabled() {
		t.Fatal("Settings did not save the opt-in")
	}

	clickRowControl(t, h, "Appearance", "Appearance")
	clickRowControl(t, h, "Pointer shapes", checkedBox)
	h.exec(command)
	if !rowHas(h, "Pointer shapes", uncheckedBox) {
		t.Fatalf("Options should preserve pending edits:\n%s", h.screenText())
	}
	clickRowControl(t, h, "LSP", "LSP")
	if !rowHas(h, label, uncheckedBox) {
		t.Fatalf("Options should update the open form:\n%s", h.screenText())
	}
	saved := config.LoadSettings()
	if saved.LSP.SemanticTokens == nil || *saved.LSP.SemanticTokens {
		t.Fatal("Options did not persist an explicit false")
	}
	if !saved.Appearance.PointerShapesEnabled() || !h.app.Screen.PointerShapesEnabled() {
		t.Fatal("Options committed the pending Pointer shapes edit before Apply")
	}
	clickRowControl(t, h, "Apply", "Apply")
	if h.app.Settings.LSP.IsSemanticTokensEnabled() || h.app.Screen.PointerShapesEnabled() {
		t.Fatal("Apply should commit the pending edit and keep highlighting off")
	}
}

func TestSemanticHighlightingCanReverseMatchingOptionsToggle(t *testing.T) {
	h := openSettings(t)
	defer h.stop()
	clickRowControl(t, h, "LSP", "LSP")
	clickRowControl(t, h, "Semantic Highlighting", uncheckedBox)
	h.exec("options.toggleLSPSemanticTokens")
	if !h.app.Settings.LSP.IsSemanticTokensEnabled() {
		t.Fatal("Options did not enable semantic highlighting")
	}

	clickRowControl(t, h, "Semantic Highlighting", checkedBox)
	clickRowControl(t, h, "Apply", "Apply")
	if h.app.Settings.LSP.IsSemanticTokensEnabled() || config.LoadSettings().LSP.IsSemanticTokensEnabled() {
		t.Fatal("unchecking the matching draft did not disable semantic highlighting")
	}
}

func TestOptionsMenuToggleLSPHover(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	item, found := findMenuCommand(h.app.BuildOptionsMenu(), "options.toggleLSPHover")
	if !found || item.Label != "Hover Information" || item.Checked != ui.MenuChecked {
		t.Fatalf("expected checked Hover Information, got %+v (found=%v)", item, found)
	}

	h.app.ShowHover("info", 5, 5)
	h.exec("menu.options")
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyRight, tcell.ModNone)
	h.assertContains("Enable Code Assist")
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyEnter, tcell.ModNone)

	if h.app.Settings.LSP.IsHoverEnabled() {
		t.Fatal("hover should be disabled after toggle")
	}
	if h.app.EditorGroup.Hover != nil {
		t.Error("hover popup should be dismissed when hover is disabled")
	}
	if item, _ := findMenuCommand(h.app.BuildOptionsMenu(), "options.toggleLSPHover"); item.Checked != ui.MenuUnchecked {
		t.Errorf("hover item should be unchecked, got %d", item.Checked)
	}

	data, err := os.ReadFile(filepath.Join(h.dir, "config", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved config.Settings
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.LSP.IsHoverEnabled() {
		t.Error("saved settings should have lsp.hover disabled")
	}

	h.exec("options.toggleLSPHover")
	if !h.app.Settings.LSP.IsHoverEnabled() {
		t.Error("hover should be re-enabled after second toggle")
	}
}

func TestOptionsMenuForwardShortcutsFollowsSessionToggle(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()

	h.exec("terminal.toggleShortcutForwarding")
	if item, _ := findMenuCommand(h.app.BuildOptionsMenu(), "options.toggleTerminalForwardShortcuts"); item.Checked != ui.MenuChecked {
		t.Fatalf("menu should show the session override as checked, got %+v", item)
	}

	h.exec("options.toggleTerminalForwardShortcuts")
	if h.app.Root.ForwardShortcuts || h.app.Settings.Terminal.ForwardShortcuts {
		t.Fatal("toggling a forwarded session should turn forwarding off and save false")
	}

	h.exec("options.toggleTerminalForwardShortcuts")
	if !h.app.Root.ForwardShortcuts {
		t.Fatal("toggling again should turn forwarding on")
	}
	data, err := os.ReadFile(filepath.Join(h.dir, "config", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved config.Settings
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.Terminal.ForwardShortcuts {
		t.Fatal("forward shortcuts should be saved as true")
	}
	if item, _ := findMenuCommand(h.app.BuildOptionsMenu(), "options.toggleTerminalForwardShortcuts"); item.Checked != ui.MenuChecked {
		t.Fatalf("menu should be checked after enabling, got %+v", item)
	}
}

func TestOptionsExplorerTogglesApplyAndPersist(t *testing.T) {
	h := newTestHarness(t, 100, 26)
	defer h.stop()

	cases := []struct {
		command string
		get     func(config.ExplorerSettings) bool
	}{
		{"options.toggleExplorerShowHiddenFiles", func(s config.ExplorerSettings) bool { return s.ShowHidden }},
		{"options.toggleExplorerShowGitIgnoredFiles", func(s config.ExplorerSettings) bool { return s.ShowGitIgnored }},
		{"options.toggleExplorerCompactFolders", func(s config.ExplorerSettings) bool { return s.CompactFolders }},
		{"options.toggleExplorerAutoReveal", func(s config.ExplorerSettings) bool { return s.AutoReveal }},
		{"options.toggleExplorerGitStatusColors", func(s config.ExplorerSettings) bool { return s.GitStatusColors }},
		{"options.toggleExplorerDimStagedGitColors", func(s config.ExplorerSettings) bool { return s.DimStagedGitColors }},
	}
	if h.app.Settings.Explorer.AutoReveal {
		t.Fatal("auto-reveal must remain off by default")
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			initial := tc.get(h.app.Settings.Explorer)
			for _, want := range []bool{!initial, initial} {
				h.exec(tc.command)
				if got := tc.get(h.app.Settings.Explorer); got != want {
					t.Fatalf("setting = %v, want %v", got, want)
				}
				if got := tc.get(h.app.Explorer.Settings); got != want {
					t.Fatalf("live explorer setting = %v, want %v", got, want)
				}
				item, ok := findMenuCommand(h.app.BuildOptionsMenu(), tc.command)
				checked := ui.MenuUnchecked
				if want {
					checked = ui.MenuChecked
				}
				if !ok || item.Checked != checked {
					t.Fatalf("menu item = %+v, found = %v, want checked = %d", item, ok, checked)
				}
				data, err := os.ReadFile(filepath.Join(h.dir, "config", "settings.json"))
				if err != nil {
					t.Fatal(err)
				}
				var saved config.Settings
				if err := json.Unmarshal(data, &saved); err != nil {
					t.Fatal(err)
				}
				if got := tc.get(saved.Explorer); got != want {
					t.Fatalf("saved setting = %v, want %v", got, want)
				}
			}
		})
	}
}

func TestOptionsExplorerHiddenFilesMenuAction(t *testing.T) {
	h := newTestHarness(t, 100, 26)
	defer h.stop()
	if err := os.WriteFile(filepath.Join(h.dir, ".hidden.txt"), []byte("hidden"), 0644); err != nil {
		t.Fatal(err)
	}
	h.exec("explorer.refresh")
	h.assertContains(".hidden.txt")

	h.exec("menu.options")
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyRight, tcell.ModNone)
	h.assertContains("Show Hidden Files")
	h.assertContains("Auto-Reveal Active File")
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	h.assertNotContains(".hidden.txt")

	h.exec("options.toggleExplorerShowHiddenFiles")
	h.assertContains(".hidden.txt")
}

func TestOptionsSidebarTabStyle(t *testing.T) {
	h := newTestHarness(t, 120, 40)
	defer h.stop()

	h.exec("options.sidebarTabStyle")
	h.assertContains("Sidebar Tab Style")
	h.assertContains("Label + Icon")
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	if got := h.app.Settings.Sidebar.TabStyle; got != config.SidebarTabStyleLabelIcon {
		t.Fatalf("applied style = %q, want label and icon", got)
	}
	if got := config.LoadSettings().Sidebar.TabStyle; got != config.SidebarTabStyleLabelIcon {
		t.Fatalf("saved style = %q, want label and icon", got)
	}

	h.exec("options.sidebarTabStyle")
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	if got := h.app.Settings.Sidebar.TabStyle; got != config.SidebarTabStyleLabelIcon {
		t.Fatalf("cancel changed style to %q", got)
	}
}
