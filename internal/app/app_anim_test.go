package app

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
)

func TestAnimationsWaitForTerminalFramesAndFollowSettings(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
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
