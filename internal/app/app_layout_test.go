package app

import (
	"os"
	"reflect"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
)

func TestSidebarPositionUsesStateOnly(t *testing.T) {
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })

	a := buildTestApp(t, config.DefaultSettings())
	path := a.settingsFilePath()
	const externalEdit = `{"editor":{"tabSize":7},"sidebar":{"position":"right"}}`
	if err := os.WriteFile(path, []byte(externalEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	a.SetSidebarPosition(config.SidebarPositionRight)
	if got := config.LoadState().SidebarPosition; got != config.SidebarPositionRight {
		t.Fatalf("saved sidebar position = %q, want right", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != externalEdit {
		t.Error("docking overwrote external edits to settings.json")
	}

	settings, err := config.ReadSettingsFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !buildTestApp(t, settings).SplitPanel.SidebarRight {
		t.Error("sidebar did not reopen on the right")
	}
	if err := os.Remove(config.ConfigFilePath("state.json")); err != nil {
		t.Fatal(err)
	}
	if buildTestApp(t, settings).SplitPanel.SidebarRight {
		t.Error("legacy sidebar.position overrode the default after deleting state.json")
	}
}

func TestLayoutSavesPreserveChangesFromAnotherWindow(t *testing.T) {
	for _, tc := range []struct {
		name string
		save func(*App)
		want config.State
	}{
		{"sidebar position", func(a *App) { a.SetSidebarPosition(config.SidebarPositionRight) }, config.State{SidebarPosition: "right"}},
		{"sidebar visibility", (*App).HideSidebar, config.State{SidebarHidden: true}},
		{"sidebar order", func(a *App) {
			a.persistSidebarPanelOrder([]string{"search", "explorer"})
		}, config.State{SidebarPanelOrder: []string{"search", "explorer"}}},
		{"panel position", func(a *App) { a.SetPanelPosition(ui.SplitRight) }, config.State{PanelPosition: "right"}},
		{"panel visibility", (*App).ShowBottomPanel, config.State{PanelVisible: true}},
		{"panel height", func(a *App) {
			a.ContentSplit.BottomH = 14
			a.persistPanelLayout()
		}, config.State{PanelHeight: 14}},
		{"commit history", func(a *App) {
			a.Changes.SetHistoryHeight(12)
			a.persistCommitHistoryHeight()
		}, config.State{CommitHistoryHeight: 12}},
		{"plugins", func(a *App) {
			a.PluginsPanel = &PluginsPanel{Split: ui.NewContentSplitWidget()}
			a.PluginsPanel.Split.BottomH = 9
			a.persistPluginsInstalledHeight()
		}, config.State{PluginsInstalledHeight: 9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := config.OverrideConfigDir
			config.OverrideConfigDir = t.TempDir()
			t.Cleanup(func() { config.OverrideConfigDir = previous })

			a := buildTestApp(t, config.DefaultSettings())
			t.Cleanup(func() { a.CloseTasks(); a.EditorGroup.CloseAllTabs() })
			other := config.State{SidebarWidth: 33, PanelWidth: 50, RecentCommands: []string{"file.save"}}
			requireNoError(t, config.SaveState(other))

			tc.save(a)

			got, err := config.ReadState()
			requireNoError(t, err)
			want := tc.want
			want.RecentCommands = other.RecentCommands
			want.SidebarWidth = other.SidebarWidth
			want.PanelWidth = other.PanelWidth
			if !reflect.DeepEqual(got, want) {
				t.Errorf("saved state = %+v, want %+v", got, want)
			}
		})
	}
}

func TestSidebarWidthRestoresAndPersists(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	settings := config.DefaultSettings()
	settings.Sidebar.Width = 22
	a := buildTestApp(t, settings)
	if a.SplitPanel.DividerPos != 22 {
		t.Fatalf("restored sidebar width = %d, want 22", a.SplitPanel.DividerPos)
	}

	a.SetSidebarWidth(18)
	if got := a.State.SidebarWidth; got != 18 {
		t.Fatalf("sidebar width = %d, want 18", got)
	}
	if got := config.LoadState().SidebarWidth; got != 18 {
		t.Fatalf("persisted sidebar width = %d, want 18", got)
	}
}

func TestSidebarDraggedClosedRestoresUsableWidth(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
	a.SetSidebarWidth(18)
	for w := 5; w >= 0; w-- {
		a.resizeSidebar(w)
	}
	a.persistSidebarLayout()
	if got := config.LoadState(); got.SidebarWidth != 18 || !got.SidebarHidden {
		t.Fatalf("persisted state = %+v, want width 18 and hidden", got)
	}

	if err := config.SaveState(config.State{SidebarWidth: 2}); err != nil {
		t.Fatal(err)
	}
	a = buildTestApp(t, config.DefaultSettings())
	if a.SplitPanel.DividerPos != ui.DefaultSidebarWidth {
		t.Fatalf("restored sidebar width = %d, want %d", a.SplitPanel.DividerPos, ui.DefaultSidebarWidth)
	}
}

func TestSidebarClosedStateRestores(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })
	folder := t.TempDir()
	build := func() *App {
		cfg := config.AppConfig{
			Keybindings: config.DefaultKeybindings(),
			Settings:    config.DefaultSettings(),
			Theme:       config.DefaultTheme(),
		}
		borders := BuildBorderSet(cfg.Theme.Borders)
		return BuildAppFromConfig(&cfg, &borders, workspace.New([]string{folder}), nil)
	}

	a := build()
	if !a.Sidebar.Visible {
		t.Fatal("sidebar should start visible with a folder open")
	}
	a.ToggleSidebar()
	if a = build(); a.Sidebar.Visible || a.SplitPanel.ShowLeft {
		t.Fatal("sidebar closed in the previous session should stay closed")
	}

	a.ToggleSidebar()
	if a = build(); !a.Sidebar.Visible {
		t.Fatal("sidebar reopened in the previous session should start visible")
	}

	a.Reg = command.NewRegistry()
	RegisterCommands(a)
	a.ShowEmptyState()
	if a = build(); !a.Sidebar.Visible {
		t.Fatal("hiding the sidebar for the empty state must not persist")
	}
}

func TestPanelSizeRestoresAndPersists(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
	a.ContentSplit.BottomH = 12
	a.ContentSplit.RightW = 45
	a.persistPanelLayout()

	a.ContentSplit.BottomH = 2
	a.ContentSplit.RightW = 10
	a.persistPanelLayout()
	if got := config.LoadState(); got.PanelHeight != 12 || got.PanelWidth != 45 {
		t.Fatalf("persisted panel size = %dx%d, want 12x45", got.PanelHeight, got.PanelWidth)
	}

	a = buildTestApp(t, config.DefaultSettings())
	if a.ContentSplit.BottomH != 12 || a.ContentSplit.RightW != 45 {
		t.Fatalf("restored panel size = %dx%d, want 12x45", a.ContentSplit.BottomH, a.ContentSplit.RightW)
	}

	if err := config.SaveState(config.State{PanelHeight: 2, PanelWidth: 10}); err != nil {
		t.Fatal(err)
	}
	a = buildTestApp(t, config.DefaultSettings())
	if a.ContentSplit.BottomH < ui.MinPanelHeight || a.ContentSplit.RightW < ui.MinPanelWidth {
		t.Fatalf("restored tiny panel size = %dx%d", a.ContentSplit.BottomH, a.ContentSplit.RightW)
	}
}

func TestReopeningTinyPanelResetsSize(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	a.ContentSplit.SetRect(ui.Rect{W: 100, H: 40})
	a.ContentSplit.BottomH = 2
	a.ContentSplit.RightW = 3
	a.ensureUsablePanelSize()
	if a.ContentSplit.BottomH != 20 || a.ContentSplit.RightW != ui.DefaultPanelWidth {
		t.Fatalf("panel size = %dx%d, want 20x%d", a.ContentSplit.BottomH, a.ContentSplit.RightW, ui.DefaultPanelWidth)
	}
}

func TestPanelVisibilityRestoresOnlyWhenEnabled(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	restoring := config.DefaultSettings()
	restoring.Panel.RestoreVisibility = true

	a := buildTestApp(t, config.DefaultSettings())
	if a.ContentSplit.ShowBottom {
		t.Fatal("panel should start closed with no saved state")
	}
	a.ToggleBottomPanel()
	if got := config.LoadState(); !got.PanelVisible {
		t.Fatal("opening the panel should be saved even while the setting is off")
	}

	if a = buildTestApp(t, config.DefaultSettings()); a.ContentSplit.ShowBottom {
		t.Fatal("panel should start closed while panel.restoreVisibility is off")
	}
	if a = buildTestApp(t, restoring); !a.ContentSplit.ShowBottom {
		t.Fatal("panel left open should be restored when panel.restoreVisibility is on")
	}

	a.ToggleBottomPanel()
	if got := config.LoadState(); got.PanelVisible {
		t.Fatal("closing the panel should be saved")
	}
	if a = buildTestApp(t, restoring); a.ContentSplit.ShowBottom {
		t.Fatal("panel left closed should stay closed")
	}

	if err := config.SaveState(config.State{PanelHeight: 12}); err != nil {
		t.Fatal(err)
	}
	if a = buildTestApp(t, restoring); a.ContentSplit.ShowBottom {
		t.Fatal("a state.json without panelVisible should start with the panel closed")
	}
}

func TestPanelRestoreDoesNotSpawnShellWhileDisabled(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	if err := config.SaveState(config.State{PanelVisible: true}); err != nil {
		t.Fatal(err)
	}
	a := buildTestApp(t, config.DefaultSettings())
	a.Reg = command.NewRegistry()
	RegisterCommands(a)
	if a.ContentSplit.ShowBottom || len(a.Terminals) != 0 {
		t.Fatalf("setting off: ShowBottom=%v terminals=%d, want closed with no shell", a.ContentSplit.ShowBottom, len(a.Terminals))
	}
}
