package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/config/themes"
)

type AppConfig struct {
	Keybindings   []KeyBinding
	Settings      Settings
	SettingsFile  string
	SettingsError error
	Theme         ThemeConfig
}

func Load(settingsFile string) AppConfig {
	cfg := AppConfig{
		Keybindings:  DefaultKeybindings(),
		Settings:     DefaultSettings(),
		SettingsFile: settingsFile,
		Theme:        DefaultTheme(),
	}

	paths := configPaths()

	if data, err := readFirst(paths, "keybindings.json"); err == nil {
		if kb, err := LoadKeybindings(data); err == nil {
			cfg.Keybindings = MergeKeybindings(DefaultKeybindings(), kb)
		}
	}

	if settingsFile != "" {
		cfg.Settings, cfg.SettingsError = ReadSettingsFile(settingsFile)
	} else {
		cfg.Settings, cfg.SettingsError = ReadSettings()
	}

	if cfg.Settings.Theme != "" {
		if theme, err := LoadTheme(cfg.Settings.Theme); err != nil {
			slog.Error("load theme", "theme", cfg.Settings.Theme, "error", err)
		} else {
			cfg.Theme = theme
		}
	}

	cfg.Theme.ResolveColors()

	return cfg
}

var OverrideConfigDir string

// UserConfigDir is the writable config directory: the override, or ~/.config/ttt.
func UserConfigDir() string {
	if OverrideConfigDir != "" {
		return OverrideConfigDir
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".config", "ttt")
	}
	return ""
}

func configPaths() []string {
	if OverrideConfigDir != "" {
		return []string{OverrideConfigDir}
	}

	var paths []string

	if exe, err := os.Executable(); err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(exe), "config"))
	}

	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".config", "ttt"))
	}

	return paths
}

func ListThemes() []string {
	seen := make(map[string]bool)
	var names []string

	for _, dir := range configPaths() {
		themesDir := filepath.Join(dir, "themes")
		entries, err := os.ReadDir(themesDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if name := themeNameFromFile(e.Name()); !e.IsDir() && name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
		pluginDir := filepath.Join(themesDir, "plugins")
		_ = filepath.WalkDir(pluginDir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			rel, err := filepath.Rel(themesDir, path)
			if err == nil {
				if name := themeNameFromFile(filepath.ToSlash(rel)); name != "" && !seen[name] {
					seen[name] = true
					names = append(names, name)
				}
			}
			return nil
		})
	}

	entries, err := themes.FS.ReadDir(".")
	if err == nil {
		for _, e := range entries {
			if name := themeNameFromFile(e.Name()); name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}

	sort.Strings(names)
	return names
}

func LoadTheme(name string) (ThemeConfig, error) {
	theme := DefaultTheme()
	themeFile := name + ".json"

	if data, err := readFirstTheme(configPaths(), themeFile); err == nil {
		if err := json.Unmarshal(data, &theme); err != nil {
			return theme, err
		}
		theme.ResolveColors()
		return theme, nil
	}

	data, err := themes.FS.ReadFile(themeFile)
	if err != nil {
		return theme, err
	}
	if err := json.Unmarshal(data, &theme); err != nil {
		return theme, err
	}
	theme.ResolveColors()
	return theme, nil
}

func ExternalThemePath(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	for _, dir := range configPaths() {
		path := filepath.Join(dir, "themes", name+".json")
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		info, err := file.Stat()
		_ = file.Close()
		if err == nil && !info.IsDir() {
			return path, true
		}
	}
	return "", false
}

func LoadExternalTheme(path string) (ThemeConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultTheme(), err
	}
	theme := DefaultTheme()
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return theme, errors.New("theme must be a JSON object")
	}
	if err := json.Unmarshal(data, &theme); err != nil {
		return theme, err
	}
	theme.ResolveColors()
	return theme, nil
}

func themeNameFromFile(filename string) string {
	if strings.HasSuffix(filename, ".json") {
		return strings.TrimSuffix(filename, ".json")
	}
	return ""
}

// ConfigFilePath attempts to create the parent; callers must still handle write errors.
func ConfigFilePath(filename string) string {
	paths := configPaths()
	for _, dir := range paths {
		path := filepath.Join(dir, filename)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	if OverrideConfigDir != "" {
		_ = os.MkdirAll(OverrideConfigDir, 0755)
		return filepath.Join(OverrideConfigDir, filename)
	}
	if home, err := os.UserHomeDir(); err == nil {
		dir := filepath.Join(home, ".config", "ttt")
		_ = os.MkdirAll(dir, 0755)
		return filepath.Join(dir, filename)
	}
	return filepath.Join(".config", filename)
}

func EnsureConfigFile(path, defaultContent string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(defaultContent), 0644)
}

func readFirst(dirs []string, filename string) ([]byte, error) {
	for _, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, filename))
		if err == nil {
			return data, nil
		}
	}
	return nil, os.ErrNotExist
}

func readFirstTheme(dirs []string, filename string) ([]byte, error) {
	for _, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, "themes", filename))
		if err == nil {
			return data, nil
		}
	}
	return nil, os.ErrNotExist
}
