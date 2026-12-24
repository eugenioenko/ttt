package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// UIConfig is the optional workbench contract from ui_config_v1.json.
type UIConfig struct {
	Version int             `json:"version"`
	Theme   string          `json:"theme,omitempty"`
	Layout  UIConfigLayout  `json:"layout,omitempty"`
	Buttons UIConfigButtons `json:"buttons,omitempty"`
	Relay   string          `json:"relay,omitempty"`
}

type UIConfigLayout struct {
	Preset string `json:"preset,omitempty"`
	// PaneRatio is the sidebar share of the terminal width. Zero leaves the
	// saved sidebar width alone.
	PaneRatio float64 `json:"pane_ratio,omitempty"`
}

type UIConfigButtons struct {
	Visible []string `json:"visible,omitempty"`
	Hidden  []string `json:"hidden,omitempty"`
}

const (
	UIConfigFile    = "ui_config_v1.json"
	UIConfigVersion = 1
	DefaultRelayURL = "http://127.0.0.1:8765"
)

var uiConfigPresets = map[string]bool{
	"single": true,
	"split":  true,
	"triple": true,
	"grid":   true,
}

func DefaultUIConfig() UIConfig {
	return UIConfig{
		Version: UIConfigVersion,
		Layout:  UIConfigLayout{Preset: "split"},
		Relay:   DefaultRelayURL,
	}
}

// Shows reports whether a named button is visible. Hidden entries win.
func (c UIConfig) Shows(button string) bool {
	for _, hidden := range c.Buttons.Hidden {
		if hidden == button {
			return false
		}
	}
	return true
}

func (c UIConfig) RelayURL() string {
	if c.Relay != "" {
		return c.Relay
	}
	return DefaultRelayURL
}

func DecodeUIConfig(data []byte) (UIConfig, error) {
	cfg := DefaultUIConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultUIConfig(), err
	}
	if cfg.Version != 0 && cfg.Version != UIConfigVersion {
		return DefaultUIConfig(), fmt.Errorf("unsupported ui_config version %d", cfg.Version)
	}
	if cfg.Layout.Preset == "" {
		cfg.Layout.Preset = "split"
	}
	if !uiConfigPresets[cfg.Layout.Preset] {
		return DefaultUIConfig(), fmt.Errorf("unknown layout preset %q", cfg.Layout.Preset)
	}
	if cfg.Layout.PaneRatio < 0 || cfg.Layout.PaneRatio >= 1 {
		return DefaultUIConfig(), fmt.Errorf("pane_ratio must be between 0 and 1")
	}
	for _, name := range append(append([]string{}, cfg.Buttons.Visible...), cfg.Buttons.Hidden...) {
		if strings.TrimSpace(name) == "" {
			return DefaultUIConfig(), fmt.Errorf("button names must not be empty")
		}
	}
	cfg.Theme = strings.TrimSpace(cfg.Theme)
	if cfg.Relay == "" {
		cfg.Relay = DefaultRelayURL
	}
	return cfg, nil
}

// UIConfigPath returns the first ui_config_v1.json in the config search path,
// or "" when none exists.
func UIConfigPath() string {
	for _, dir := range configPaths() {
		path := filepath.Join(dir, UIConfigFile)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// LoadUIConfig reads ui_config_v1.json. A missing file yields defaults.
func LoadUIConfig() (UIConfig, error) {
	path := UIConfigPath()
	if path == "" {
		return DefaultUIConfig(), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultUIConfig(), err
	}
	cfg, err := DecodeUIConfig(data)
	if err != nil {
		return DefaultUIConfig(), fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}
