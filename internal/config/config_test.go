package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadNoFiles(t *testing.T) {
	withTempConfigDir(t)
	cfg := Load("")
	if len(cfg.Keybindings) == 0 {
		t.Fatal("expected default keybindings")
	}
	if cfg.Settings.Editor.TabSize == 0 {
		t.Fatal("expected non-zero default TabSize")
	}
	if cfg.Settings.Theme != "default-dark" {
		t.Fatalf("theme = %q, want default-dark", cfg.Settings.Theme)
	}
	want, err := LoadTheme("default-dark")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Theme, want) {
		t.Fatal("expected embedded default-dark theme")
	}
}

func TestLoadDefaultThemeOverride(t *testing.T) {
	dir := withTempConfigDir(t)
	themesDir := filepath.Join(dir, "themes")
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themesDir, "default-dark.json"), []byte(`{"default":{"bg":"#123456"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Load("").Theme.Default.Bg; got != "#123456" {
		t.Fatalf("default theme background = %q, want local override", got)
	}
}

func TestLoadThemeSetting(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		want string
	}{
		{"omitted", `{}`, "default-dark"},
		{"explicit", `{"theme":"default-light"}`, "default-light"},
		{"empty", `{"theme":""}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := withTempConfigDir(t)
			if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.data), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg := Load("")
			if cfg.Settings.Theme != tc.want {
				t.Fatalf("theme = %q, want %q", cfg.Settings.Theme, tc.want)
			}
			if err := SaveSettings(cfg.Settings); err != nil {
				t.Fatal(err)
			}
			if got := Load(""); got.Settings.Theme != tc.want || !reflect.DeepEqual(got.Theme, cfg.Theme) {
				t.Fatal("theme changed after saving and reloading settings")
			}
		})
	}
}

func TestReadFirst(t *testing.T) {
	dir := t.TempDir()
	requireNoError(t, os.WriteFile(filepath.Join(dir, "test.json"), []byte(`{"ok":true}`), 0644))

	data, err := readFirst([]string{"/nonexistent", dir}, "test.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"ok":true}` {
		t.Fatalf("unexpected data: %s", data)
	}
}

func TestReadFirstPriority(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	requireNoError(t, os.WriteFile(filepath.Join(dir1, "test.json"), []byte(`"first"`), 0644))
	requireNoError(t, os.WriteFile(filepath.Join(dir2, "test.json"), []byte(`"second"`), 0644))

	data, err := readFirst([]string{dir1, dir2}, "test.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `"first"` {
		t.Fatalf("expected first dir to win, got: %s", data)
	}
}

func TestReadFirstMissing(t *testing.T) {
	_, err := readFirst([]string{"/nonexistent"}, "test.json")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestConfigDirResolution(t *testing.T) {
	home := t.TempDir()
	fallback := filepath.Join(home, ".config", "ttt")
	if err := os.MkdirAll(fallback, 0755); err != nil {
		t.Fatal(err)
	}

	xdgWithDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(xdgWithDir, "ttt"), 0755); err != nil {
		t.Fatal(err)
	}
	xdgWithFile := t.TempDir()
	if err := os.WriteFile(filepath.Join(xdgWithFile, "ttt"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, "relative", "ttt"), 0755); err != nil {
		t.Fatal(err)
	}
	override := t.TempDir()

	tests := []struct {
		name     string
		xdg      string
		override string
		want     string
	}{
		{name: "xdg dir exists", xdg: xdgWithDir, want: filepath.Join(xdgWithDir, "ttt")},
		{name: "xdg dir missing", xdg: t.TempDir(), want: fallback},
		{name: "xdg ttt is a file", xdg: xdgWithFile, want: fallback},
		{name: "xdg unset", xdg: "", want: fallback},
		{name: "xdg relative", xdg: "relative", want: fallback},
		{name: "override wins", xdg: xdgWithDir, override: override, want: override},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", tt.xdg)
			t.Chdir(cwd)
			old := OverrideConfigDir
			OverrideConfigDir = tt.override
			t.Cleanup(func() { OverrideConfigDir = old })

			if got := UserConfigDir(); got != tt.want {
				t.Errorf("UserConfigDir() = %q, want %q", got, tt.want)
			}
			paths := configPaths()
			if got := paths[len(paths)-1]; got != tt.want {
				t.Errorf("configPaths() ends with %q, want %q", got, tt.want)
			}
			if got, want := ConfigFilePath("settings.json"), filepath.Join(tt.want, "settings.json"); got != want {
				t.Errorf("ConfigFilePath() = %q, want %q", got, want)
			}
		})
	}
}
