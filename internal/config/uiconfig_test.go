package config

import (
	"os"
	"path/filepath"
	"testing"
)

func withConfigDir(t *testing.T, dir string) {
	t.Helper()
	old := OverrideConfigDir
	OverrideConfigDir = dir
	t.Cleanup(func() { OverrideConfigDir = old })
}

func TestLoadUIConfigDefaultsWhenMissing(t *testing.T) {
	withConfigDir(t, t.TempDir())
	cfg, err := LoadUIConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Layout.Preset != "split" || cfg.RelayURL() != DefaultRelayURL {
		t.Fatalf("ui config = %+v", cfg)
	}
	if !cfg.Shows("explorer") || !cfg.Shows("terminal") {
		t.Fatalf("zero ui config should show buttons: %+v", cfg.Buttons)
	}
}

func TestLoadUIConfigAppliesThemeAndLayout(t *testing.T) {
	dir := t.TempDir()
	withConfigDir(t, dir)
	data := `{"version":1,"theme":"monokai","layout":{"preset":"grid","pane_ratio":0.3},"buttons":{"visible":["explorer"],"hidden":["terminal"]}}`
	if err := os.WriteFile(filepath.Join(dir, UIConfigFile), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load("")
	if cfg.UIConfig.Theme != "monokai" || cfg.UIConfig.Layout.Preset != "grid" || cfg.UIConfig.Layout.PaneRatio != 0.3 {
		t.Fatalf("ui config = %+v", cfg.UIConfig)
	}
	if cfg.Settings.Theme != "monokai" {
		t.Fatalf("theme = %q, want monokai", cfg.Settings.Theme)
	}
	if cfg.UIConfig.Shows("terminal") || !cfg.UIConfig.Shows("explorer") {
		t.Fatal("hidden/visible mismatch")
	}
}

func TestDecodeUIConfigRejectsBadValues(t *testing.T) {
	for _, raw := range []string{
		`{"version":2}`,
		`{"layout":{"preset":"mosaic"}}`,
		`{"layout":{"pane_ratio":1.2}}`,
		`{"buttons":{"hidden":[""]}}`,
	} {
		if _, err := DecodeUIConfig([]byte(raw)); err == nil {
			t.Fatalf("expected error for %s", raw)
		}
	}
}
