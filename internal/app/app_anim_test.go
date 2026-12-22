package app

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func animatedSettings() config.Settings {
	s := config.DefaultSettings()
	s.Appearance.Animations = boolPtr(true)
	return s
}

func TestAnimationsOffByDefault(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
	a.anim.framesReady = true
	a.ApplySettings(*a.Settings)
	if a.anim.engine.Enabled() {
		t.Fatal("animations enabled without appearance.animations set")
	}
}

func TestAnimationsWaitForTerminalFramesAndFollowSettings(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, animatedSettings())
	if a.anim.engine.Enabled() {
		t.Fatal("animations enabled before an event loop draws frames")
	}
	if a.SplitPanel.Anim != a.anim.engine || a.ContentSplit.Anim != a.anim.engine {
		t.Fatal("sidebar and panel splits not wired to the app's engine")
	}

	a.anim.framesReady = true
	a.ApplySettings(*a.Settings)
	if !a.anim.engine.Enabled() {
		t.Fatal("animations off with frames ready and appearance.animations on")
	}

	off := *a.Settings
	off.Appearance.Animations = boolPtr(false)
	a.ApplySettings(off)
	if a.anim.engine.Enabled() {
		t.Fatal("appearance.animations false left the engine enabled")
	}
}

func TestToggleWithoutAnimationsSettlesAtOnce(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
	a.ToggleBottomPanel()
	if !a.ContentSplit.ShowBottom || a.ContentSplit.Animating() {
		t.Fatal("panel must open at once without animation frames")
	}
	a.ToggleSidebar()
	if a.SplitPanel.Animating() {
		t.Fatal("sidebar must toggle at once without animation frames")
	}
}

func TestAnimationDurationSetting(t *testing.T) {
	cases := []struct{ set, want int }{
		{0, config.DefaultAnimationDuration},
		{-5, config.DefaultAnimationDuration},
		{80, 80},
		{99999, config.MaxAnimationDuration},
	}
	for _, tc := range cases {
		s := config.AppearanceSettings{AnimationDuration: tc.set}
		if got := s.AnimationDurationMs(); got != tc.want {
			t.Errorf("animationDuration %d resolves to %d, want %d", tc.set, got, tc.want)
		}
	}
}

func TestMenuBarDropdownUnrollsOnOpenAndSwitch(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, animatedSettings())
	a.Reg = command.NewRegistry()
	a.anim.framesReady = true
	a.ApplySettings(*a.Settings)

	openMenuBarDropdown(a, 0)
	first, ok := a.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
	if !ok || !first.Animating() {
		t.Fatal("dropdown opened from a closed bar did not unroll")
	}

	first.OnNavigate(1)
	next, ok := a.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
	if !ok || next == first {
		t.Fatal("navigating right did not open the next dropdown")
	}
	if !next.Animating() {
		t.Fatal("dropdown switched to along the bar did not unroll")
	}
}

func TestContextMenuUnrolls(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, animatedSettings())
	a.Reg = command.NewRegistry()
	a.anim.framesReady = true
	a.ApplySettings(*a.Settings)

	openContextMenu(a, []ui.ContextMenuItem{{Label: "Copy", Command: "editor.copy"}}, 5, 5)
	menu, ok := a.Root.TopOverlayWidget().(*ui.ContextMenuWidget)
	if !ok || !menu.Animating() {
		t.Fatal("right-click menu did not unroll")
	}
}

func TestOptionsMenuTogglesAnimations(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
	a.anim.framesReady = true
	a.ApplySettings(*a.Settings)

	checked := func() int {
		for _, group := range a.BuildOptionsMenu() {
			for _, item := range group.Submenu {
				if item.Command == "options.toggleAnimations" {
					return item.Checked
				}
			}
		}
		t.Fatal("Options menu has no animations toggle")
		return 0
	}
	if checked() != ui.MenuUnchecked {
		t.Fatal("animations toggle checked by default")
	}
	a.ToggleAnimations()
	if checked() != ui.MenuChecked || !a.anim.engine.Enabled() {
		t.Fatal("toggling animations on did not check the item and enable the engine")
	}
	a.ToggleAnimations()
	if checked() != ui.MenuUnchecked || a.anim.engine.Enabled() {
		t.Fatal("toggling animations off did not uncheck the item and disable the engine")
	}
}
