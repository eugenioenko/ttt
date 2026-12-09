package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
)

func TestCommitHistoryHeightRestoresAndPersists(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	settings := config.DefaultSettings()
	settings.Sidebar.CommitHistoryHeight = 17
	a := buildTestApp(t, settings)
	if a.Changes.HistoryHeight() != 17 || a.Changes.Split.BottomRatio != 0 {
		t.Fatalf("restored history = height %d ratio %v, want height 17 ratio 0", a.Changes.HistoryHeight(), a.Changes.Split.BottomRatio)
	}

	a.Changes.SetHistoryHeight(12)
	a.persistCommitHistoryHeight()
	if got := a.State.CommitHistoryHeight; got != 12 {
		t.Fatalf("commitHistoryHeight = %d, want 12", got)
	}
	if got := config.LoadState().CommitHistoryHeight; got != 12 {
		t.Fatalf("persisted commitHistoryHeight = %d, want 12", got)
	}
}

// commitTo writes only the fields the form owns. Settings changed elsewhere
// while the tab sat open — including ones the form never shows — must survive.
// Assigning the whole working struct instead would roll them back.
func TestCommitToLeavesUnownedSettingsAlone(t *testing.T) {
	opened := config.DefaultSettings()
	v := &settingsView{working: opened, baseline: opened, categories: settingsCategories()}
	v.working.Editor.TabSize = 7

	live := opened
	live.LSP.HoverDelay = 1234
	live.Formatters = map[string]string{"go": "gofmt"}
	live.LSP.Servers = map[string]config.LSPServerConfig{"go": {Command: []string{"gopls"}}}

	v.commitTo(&live)

	if live.Editor.TabSize != 7 {
		t.Errorf("form edit not committed: TabSize = %d, want 7", live.Editor.TabSize)
	}
	if live.LSP.HoverDelay != 1234 {
		t.Errorf("clobbered an unowned setting: HoverDelay = %d, want 1234", live.LSP.HoverDelay)
	}
	if live.Formatters["go"] != "gofmt" {
		t.Error("clobbered the formatters map")
	}
	if _, ok := live.LSP.Servers["go"]; !ok {
		t.Error("clobbered the lsp servers map")
	}
}

// Every field in the table must be reachable through commitTo, or an edit made
// in the form would be silently dropped on Apply.
func TestCommitToCoversEveryField(t *testing.T) {
	for _, cat := range settingsCategories() {
		for _, f := range cat.Fields {
			switch f.Kind {
			case settingSection, settingShortcut:
			case settingBool:
				if f.GetBool == nil || f.SetBool == nil {
					t.Errorf("%s → %s: bool field missing an accessor", cat.Title, f.Label)
				}
			case settingInt:
				if f.GetInt == nil || f.SetInt == nil {
					t.Errorf("%s → %s: int field missing an accessor", cat.Title, f.Label)
				}
			default:
				if f.GetString == nil || f.SetString == nil {
					t.Errorf("%s → %s: string field missing an accessor", cat.Title, f.Label)
				}
			}
		}
	}
}

func TestToggleIndentGuidesPersistsAndAppliesToEditorAndDiff(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
	fd := diff.Parse("--- a/test.go\n+++ b/test.go\n@@ -1 +1 @@\n-        old\n+        new\n")
	a.EditorGroup.OpenDiffTab("diff", "Diff", "test.go", fd, nil, nil, false)
	a.ToggleIndentGuides()

	if !a.Settings.Editor.IndentGuides || !a.EditorGroup.Editor.IndentGuides {
		t.Fatal("indent guides were not enabled on the editor")
	}
	d := a.EditorGroup.ActiveDiffWidget()
	if d == nil {
		t.Fatal("diff tab was not active")
	}
	const width, height = 60, 6
	grid := make([][]term.Cell, height)
	for y := range grid {
		grid[y] = make([]term.Cell, width)
	}
	d.SetRect(ui.Rect{W: width, H: height})
	d.Render(ui.NewRenderSurface(grid, ui.Rect{W: width, H: height}))
	guides := 0
	for _, row := range grid {
		for _, cell := range row {
			if cell.Ch == '│' && cell.Style == term.StyleIndentGuide {
				guides++
			}
		}
	}
	if guides < 2 {
		t.Fatalf("diff pane rendered %d indent guides, want at least 2", guides)
	}
	if !config.LoadSettings().Editor.IndentGuides {
		t.Fatal("indent guides were not persisted")
	}
}

func TestDiffContextSettingLivesInDiff(t *testing.T) {
	found := ""
	count := 0
	for _, category := range settingsCategories() {
		for _, field := range category.Fields {
			if field.Label == "Diff context" {
				found = category.Title
				count++
			}
		}
	}
	if count != 1 || found != "Diff" {
		t.Fatalf("Diff context count = %d, category = %q; want one under Diff", count, found)
	}
}

func TestCollapsedDiffEmphasisSettingLivesInDiff(t *testing.T) {
	found := ""
	count := 0
	for _, category := range settingsCategories() {
		for _, field := range category.Fields {
			if field.Label == "Emphasize collapsed diff rows" {
				found = category.Title
				count++
			}
		}
	}
	if count != 1 || found != "Diff" {
		t.Fatalf("collapsed diff emphasis count = %d, category = %q; want one under Diff", count, found)
	}
}

func TestIndentationSettingsRequireRestart(t *testing.T) {
	want := map[string]bool{"Tab size": false, "Insert spaces": false}
	for _, category := range settingsCategories() {
		for _, field := range category.Fields {
			if _, ok := want[field.Label]; !ok {
				continue
			}
			want[field.Label] = true
			if !field.Restart {
				t.Errorf("%s → %s is not marked as requiring a restart", category.Title, field.Label)
			}
		}
	}
	for label, found := range want {
		if !found {
			t.Errorf("%s field not found", label)
		}
	}
}

func TestSaveCleanupSettingsRequireRestart(t *testing.T) {
	want := map[string]bool{"Insert final newline": false, "Trim trailing whitespace": false}
	for _, category := range settingsCategories() {
		for _, field := range category.Fields {
			if _, ok := want[field.Label]; !ok {
				continue
			}
			want[field.Label] = true
			if !field.Restart {
				t.Errorf("%s → %s is not marked as requiring a restart", category.Title, field.Label)
			}
		}
	}
	for label, found := range want {
		if !found {
			t.Errorf("%s field not found", label)
		}
	}
}

func TestShowSettingsReopenPreservesPendingWorkingView(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	a.EditorGroup.OnContentTabClose = func(id string) {
		a.cleanupPluginDetailTab(id)
		a.cleanupSettingsTab(id)
	}
	firstFile := filepath.Join(t.TempDir(), "Main.java")
	secondFile := filepath.Join(t.TempDir(), "Other.java")
	for _, path := range []string{firstFile, secondFile} {
		requireNoError(t, os.WriteFile(path, []byte("class Main {}"), 0600))
	}
	requireNoError(t, a.EditorGroup.OpenFile(firstFile))
	a.ShowSettings()
	first := a.settingsView
	if first == nil {
		t.Fatal("opening settings did not create a working view")
	}
	first.working.Editor.TabSize = 7
	requireNoError(t, a.EditorGroup.OpenFile(secondFile))

	a.ShowSettings()

	if first.tools.filePath != secondFile {
		t.Fatalf("tool context = %q, want %q", first.tools.filePath, secondFile)
	}
	if a.settingsView != first {
		t.Fatalf("reopening settings discarded working view: got %p, want %p", a.settingsView, first)
	}
	if got := a.settingsView.working.Editor.TabSize; got != 7 {
		t.Fatalf("reopening settings discarded pending tab size: got %d, want 7", got)
	}
}

func TestSidebarTabStyleAppliesAtStartupAndLive(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	settings := config.DefaultSettings()
	settings.Sidebar.TabStyle = config.SidebarTabStyleIcon
	a := buildTestApp(t, settings)
	explorerLabel := func() string {
		for _, item := range a.Sidebar.Tabs.Config.Items {
			if item.ID == "explorer" {
				return item.Label
			}
		}
		return ""
	}
	icon := string(icons.Rune(icons.PanelExplorer))
	if got := explorerLabel(); got != icon {
		t.Fatalf("startup label = %q, want %q", got, icon)
	}

	next := *a.Settings
	next.Sidebar.TabStyle = config.SidebarTabStyleLabelIcon
	a.ApplySettings(next)
	if got, want := explorerLabel(), icon+" Explore"; got != want {
		t.Fatalf("label after apply = %q, want %q", got, want)
	}

	next.Sidebar.TabStyle = config.SidebarTabStyleIcon
	next.Appearance.Icons = config.IconsNerdFont
	a.ApplySettings(next)
	if got, want := explorerLabel(), icons.Get(config.IconsNerdFont, icons.PanelExplorer); got != want {
		t.Fatalf("label after icon mode change = %q, want %q", got, want)
	}
}

func TestPluginSidebarIconFollowsIconMode(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	settings := config.DefaultSettings()
	settings.Sidebar.TabStyle = config.SidebarTabStyleIcon
	a := buildTestApp(t, settings)
	a.PluginManager = plugin.NewManager(t.TempDir(), filepath.Join(t.TempDir(), "plugins.ttt.json"))
	a.PluginManager.SidebarPanels = []plugin.SidebarRegistration{
		{ID: "plugin.both", Title: "Both", Icon: plugin.PanelIcon{Plain: "T", Nerd: "N"}},
		{ID: "plugin.nerdonly", Title: "NerdOnly", Icon: plugin.PanelIcon{Nerd: "N"}},
	}
	a.Sidebar.AddPanel("plugin.both", "Both", a.Changes.Adapter)
	a.Sidebar.AddPanel("plugin.nerdonly", "NerdOnly", a.Changes.Adapter)
	labels := func() map[string]string {
		got := map[string]string{}
		for _, item := range a.Sidebar.Tabs.Config.Items {
			got[item.ID] = item.Label
		}
		return got
	}

	next := *a.Settings
	a.ApplySettings(next)
	if got := labels(); got["plugin.both"] != "T" || got["plugin.nerdonly"] != "NerdOnly" {
		t.Fatalf("plain mode labels = %v", got)
	}

	next.Appearance.Icons = config.IconsNerdFont
	a.ApplySettings(next)
	if got := labels(); got["plugin.both"] != "N" || got["plugin.nerdonly"] != "N" {
		t.Fatalf("nerd mode labels = %v", got)
	}
}

func TestApplySettingsPointerShapes(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	settings := config.DefaultSettings()
	a := buildTestApp(t, settings)
	sim := term.NewSimScreen()
	a.Screen = term.NewTcellScreenFrom(sim)

	if !a.Screen.PointerShapesEnabled() {
		t.Fatal("pointer shapes should default to enabled")
	}

	next := *a.Settings
	disabled := false
	next.Appearance.PointerShapes = &disabled
	a.ApplySettings(next)

	if a.Screen.PointerShapesEnabled() {
		t.Fatal("pointer shapes should be disabled after ApplySettings")
	}

	enabled := true
	next.Appearance.PointerShapes = &enabled
	a.ApplySettings(next)

	if !a.Screen.PointerShapesEnabled() {
		t.Fatal("pointer shapes should be enabled after ApplySettings")
	}
}

func TestFullLineSelectionAppliesLiveToEditorsAndDiffs(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
	t.Cleanup(a.CloseTasks)
	fd := diff.Parse("--- a/test.go\n+++ b/test.go\n@@ -1 +1 @@\n-old\n+new\n")
	a.EditorGroup.OpenDiffTab("diff", "Diff", "test.go", fd, nil, nil, false)
	d := a.EditorGroup.ActiveDiffWidget()
	if d == nil {
		t.Fatal("diff tab was not active")
	}
	if a.EditorGroup.Editor.FullLineSelection || d.KeyPane().FullLineSelection {
		t.Fatal("full line selection was on by default")
	}

	for _, want := range []bool{true, false} {
		s := *a.Settings
		s.Editor.FullLineSelection = want
		a.ApplySettings(s)
		if got := a.EditorGroup.Editor.FullLineSelection; got != want {
			t.Fatalf("editor FullLineSelection = %v, want %v", got, want)
		}
		if got := d.KeyPane().FullLineSelection; got != want {
			t.Fatalf("diff pane FullLineSelection = %v, want %v", got, want)
		}
	}

	s := *a.Settings
	s.Editor.FullLineSelection = true
	a.ApplySettings(s)
	a.SplitEditor()
	for _, group := range a.editorGroups() {
		if !group.Editor.FullLineSelection {
			t.Fatal("full line selection did not reach a new split")
		}
	}
}

func TestChangedLSPServersReportsAddedEditedAndRemovedKeys(t *testing.T) {
	prev := map[string]config.LSPServerConfig{
		"go":     {Command: []string{"gopls"}},
		"python": {Command: []string{"pyright-langserver", "--stdio"}},
		"zig":    {Command: []string{"zls"}},
	}
	next := map[string]config.LSPServerConfig{
		"go":     {Command: []string{"gopls"}},
		"python": {Command: []string{"ruff", "server"}},
		"rust":   {Command: []string{"rust-analyzer"}},
	}
	got := changedLSPServers(prev, next)
	want := []string{"python", "rust", "zig"}
	if !slices.Equal(got, want) {
		t.Fatalf("changedLSPServers = %v, want %v", got, want)
	}
}
