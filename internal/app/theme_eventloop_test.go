package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func themeTestFile(t *testing.T) string {
	t.Helper()
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })
	dir := filepath.Join(config.OverrideConfigDir, "themes")
	requireNoError(t, os.MkdirAll(dir, 0700))
	path := filepath.Join(dir, "default-dark.json")
	requireNoError(t, os.WriteFile(path, []byte(`{"default":{"bg":"#111111"}}`), 0600))
	return path
}

func themeTestApp(t *testing.T) (*App, string) {
	t.Helper()
	path := themeTestFile(t)
	withoutTokenTheme(t)
	a := prepareListenTestApp(t)
	t.Cleanup(a.Screen.Fini)
	t.Cleanup(a.CloseTasks)
	t.Cleanup(a.EditorGroup.CloseAllTabs)
	a.Settings.Appearance.ThemeAutoReload = true
	a.Settings.Editor.BorderStyle = "theme"
	a.StartWatcher()
	if a.Watcher == nil {
		t.Fatal("watcher not created")
	}
	t.Cleanup(func() { _ = a.Watcher.Close() })
	return a, path
}

func themeLoopCall(t *testing.T, a *App, fn func()) {
	t.Helper()
	requireNoError(t, runExecMain(a, func() error {
		fn()
		return nil
	}))
}

func TestApplyThemeReturnsErrorAndKeepsPalette(t *testing.T) {
	themePath := themeTestFile(t)
	requireNoError(t, os.WriteFile(themePath, []byte(`{"default":`), 0o600))

	a := buildTestApp(t, config.DefaultSettings())
	t.Cleanup(a.CloseTasks)
	before := *a.Palette
	if err := a.ApplyTheme(a.Settings.Theme); err == nil {
		t.Fatal("expected an error for invalid theme JSON")
	}
	if *a.Palette != before {
		t.Fatal("invalid theme changed the terminal palette")
	}

	requireNoError(t, os.WriteFile(themePath, []byte(`{"default":{"bg":"#123456"}}`), 0o600))
	requireNoError(t, a.ApplyTheme(a.Settings.Theme))
	if *a.Palette == before {
		t.Fatal("fixed theme did not update the terminal palette")
	}
}

func TestThemeReloadEventLoop(t *testing.T) {
	a, path := themeTestApp(t)
	startListenTestEventLoop(t, a)
	waitColor := func(border, want string) {
		t.Helper()
		requireNoError(t, execWaitFor(a, border))
		themeLoopCall(t, a, func() {
			_, style, _ := a.Screen.GetContent(60, 12)
			if got := style.GetBackground(); got != tcell.GetColor(want) {
				t.Errorf("rendered background = %v, want %s", got, want)
			}
		})
	}
	requireNoError(t, os.WriteFile(path, []byte(`{"default":{"bg":"#123456"},"borders":{"horizontal":"="}}`), 0600))
	waitColor("======", "#123456")
	tmp := path + ".tmp"
	const replacement = `{"default":{"bg":"#654321"},"borders":{"horizontal":"~"},
		"tokenColors":[{"scope":"keyword","settings":{"foreground":"#112233"}}]}`
	requireNoError(t, os.WriteFile(tmp, []byte(replacement), 0600))
	requireNoError(t, os.Rename(tmp, path))
	waitColor("~~~~~~", "#654321")

	requireNoError(t, runExecMain(a, func() error {
		return a.EditorGroup.OpenFile(filepath.Dir(path) + "/./" + filepath.Base(path))
	}))
	waitFailure := func(fragment string) {
		t.Helper()
		requireNoError(t, execWaitFor(a, fragment))
		themeLoopCall(t, a, func() {
			if a.appliedTheme.Default.Bg != "#654321" || a.Borders.Horizontal != '~' || highlight.CurrentTokenTheme() == nil {
				t.Error("failed reload replaced the active theme or borders")
			}
		})
	}
	requireNoError(t, os.WriteFile(path, []byte(`{invalid`), 0600))
	waitFailure("invalid character")
	requireNoError(t, os.Remove(path))
	waitFailure("Could not load theme: open")

	const fixed = `{"default":{"bg":"#abcdef"},"borders":{"horizontal":"^"}}`
	requireNoError(t, os.WriteFile(path, []byte(fixed), 0600))
	waitColor("^^^^^^", "#abcdef")
	themeLoopCall(t, a, func() {
		if a.Status.Notification != "" {
			t.Errorf("stale warning after recovery: %s", a.Status.Notification)
		}
		if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != fixed {
			t.Errorf("open theme buffer after recreation = %q", got)
		}
	})
}

func TestThemeChangeDuringPaste(t *testing.T) {
	a, path := themeTestApp(t)
	file := filepath.Join(t.TempDir(), "paste.txt")
	requireNoError(t, os.WriteFile(file, nil, 0600))
	requireNoError(t, a.EditorGroup.OpenFile(file))
	startListenTestEventLoop(t, a)
	for _, ev := range []tcell.Event{
		tcell.NewEventPaste(true), tcell.NewEventKey(tcell.KeyRune, "x", 0),
		tcell.NewEventInterrupt(&FileChangedResult{Path: path}), tcell.NewEventPaste(false),
	} {
		requireNoError(t, a.Screen.PostEvent(ev))
	}
	themeLoopCall(t, a, func() {
		if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != "x" {
			t.Errorf("pasted text = %q", got)
		}
		if got := a.appliedTheme.Default.Bg; got != "#111111" {
			t.Errorf("theme background = %q", got)
		}
	})
}

func TestThemeWatchSettingsAndCommand(t *testing.T) {
	a, path := themeTestApp(t)
	s := *a.Settings
	s.Appearance.ThemeAutoReload = false
	a.ApplySettings(s)
	requireNoError(t, os.WriteFile(path, []byte(`{"default":{"bg":"#123456"}}`), 0600))
	a.HandleFileChanged(path)
	if a.themeReload.path != "" || a.appliedTheme.Default.Bg != "#111111" {
		t.Fatal("disabled watch applied a queued change")
	}
	requireNoError(t, os.WriteFile(a.settingsFilePath(), []byte(`{"theme":"default-light"}`), 0600))
	cmd, ok := a.Reg.Get("theme.reload")
	if !ok || cmd.Title != "Theme: Reload Active Theme" || !a.Reg.Execute(cmd.ID) {
		t.Fatal("missing reload command")
	}
	if a.Settings.Theme != s.Theme || a.appliedTheme.Default.Bg != "#123456" {
		t.Fatal("manual reload failed to use the in-memory selection")
	}
	s.Appearance.ThemeAutoReload = true
	a.ApplySettings(s)
	if a.themeReload.path != path {
		t.Fatal("enabling auto reload did not watch external override")
	}
	s.Theme = "default-light"
	a.ApplySettings(s)
	before := a.Screen.GetStyleMap()
	a.HandleFileChanged(path)
	if a.themeReload.path != "" || a.Screen.GetStyleMap() != before {
		t.Fatal("embedded theme retained the previous watch or applied a stale event")
	}
}

func TestThemeChangeDuringPicker(t *testing.T) {
	for _, tc := range []struct {
		action, preview, wantName, wantBG string
		key                               tcell.Key
	}{
		{"cancel", "alternate", "default-dark", "#222222", tcell.KeyEscape},
		{"reselect", "default-dark", "default-dark", "#222222", tcell.KeyEnter},
		{"switch", "alternate", "alternate", "#333333", tcell.KeyEnter},
	} {
		t.Run(tc.action, func(t *testing.T) {
			a, path := themeTestApp(t)
			other := filepath.Join(filepath.Dir(path), "alternate.json")
			requireNoError(t, os.WriteFile(other, []byte(`{"default":{"bg":"#333333"}}`), 0600))
			requireNoError(t, a.ApplyTheme(a.Settings.Theme))
			a.ShowThemePicker()
			for _, r := range tc.preview {
				a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
			}
			preview := a.Screen.GetStyleMap()
			requireNoError(t, os.WriteFile(path, []byte(`{"default":{"bg":"#222222"}}`), 0600))
			a.HandleFileChanged(path)
			if a.Screen.GetStyleMap() != preview {
				t.Fatal("file change replaced the preview")
			}
			a.Root.HandleEvent(tcell.NewEventKey(tc.key, "", 0))
			wantPath := filepath.Join(filepath.Dir(path), tc.wantName+".json")
			if a.Root.HasOverlay() || a.Settings.Theme != tc.wantName || a.themeReload.path != wantPath {
				t.Fatalf("selection = %q, watch = %q", a.Settings.Theme, a.themeReload.path)
			}
			if got := a.Screen.GetStyleMap()[term.StyleDefault].GetBackground(); got != tcell.GetColor(tc.wantBG) {
				t.Fatalf("background = %v, want %s", got, tc.wantBG)
			}
		})
	}
}
