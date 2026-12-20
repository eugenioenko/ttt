package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/core/undo"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/view"
	"github.com/eugenioenko/ttt/internal/workspace"
)

// A reload must not revive the position on disk while the docked position still
// owes a settings save: the saved state would be overwritten by the stale value.
func TestReloadSettingsKeepsPositionWhileSettingsSavePending(t *testing.T) {
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })

	settings := config.DefaultSettings()
	settings.Sidebar.Position = config.SidebarPositionLeft
	a := buildTestApp(t, settings)
	t.Cleanup(func() { a.CloseTasks(); a.EditorGroup.CloseAllTabs() })

	a.SetSidebarPosition(config.SidebarPositionRight)
	// Emulate a failed settings save: the file keeps the old value.
	stale := *a.Settings
	stale.Sidebar.Position = config.SidebarPositionLeft
	if err := config.SaveSettingsFile(a.settingsFilePath(), stale); err != nil {
		t.Fatal(err)
	}
	a.sidebarPositionSettingsPending = true

	a.ReloadSettings()

	if !a.SplitPanel.SidebarRight || a.Settings.Sidebar.Position != config.SidebarPositionRight {
		t.Fatalf("reload reverted the position: sidebarRight=%v position=%q", a.SplitPanel.SidebarRight, a.Settings.Sidebar.Position)
	}
	if a.State.SidebarPosition != config.SidebarPositionRight || config.LoadState().SidebarPosition != config.SidebarPositionRight {
		t.Fatalf("saved state position = %q (disk %q), want right", a.State.SidebarPosition, config.LoadState().SidebarPosition)
	}
	if a.sidebarPositionSettingsPending {
		t.Fatal("reload did not retry the pending settings save")
	}
	disk, err := config.ReadSettingsFile(a.settingsFilePath())
	if err != nil || disk.Sidebar.Position != config.SidebarPositionRight {
		t.Fatalf("settings on disk = %q (error %v), want right", disk.Sidebar.Position, err)
	}
}

// A pending sidebar save that fails again on reload must leave its warning on
// the status bar, not have it replaced by a success notice.
func TestReloadSettingsKeepsSaveWarningWhenRetryFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a directory chmod does not block writes on Windows")
	}
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })

	dir := filepath.Join(config.OverrideConfigDir, "locked")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "settings.json")
	stale := config.DefaultSettings()
	stale.Sidebar.Position = config.SidebarPositionLeft
	if err := config.SaveSettingsFile(path, stale); err != nil {
		t.Fatal(err)
	}
	a := buildTestApp(t, stale)
	a.settingsFile = path
	t.Cleanup(func() { a.CloseTasks(); a.EditorGroup.CloseAllTabs() })

	a.SetSidebarPosition(config.SidebarPositionRight)
	// Put the old value back and then stop writes, so only the retry fails.
	if err := config.SaveSettingsFile(path, stale); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	// Root and some filesystems ignore the mode; skip rather than assert a pass.
	probe := filepath.Join(dir, "probe.tmp")
	if err := os.WriteFile(probe, nil, 0o644); err == nil {
		_ = os.Remove(probe)
		t.Skip("the directory still accepts writes after chmod")
	}
	a.sidebarPositionSettingsPending = true

	a.ReloadSettings()

	if !a.sidebarPositionSettingsPending {
		t.Fatal("the retry was expected to fail")
	}
	if a.Status.NotifyLevel != view.NotifyWarning {
		t.Fatalf("status level = %v, want warning", a.Status.NotifyLevel)
	}
	if a.Status.Notification == i18n.Text("status.settingsReloaded") {
		t.Fatal("reload reported success over the failed save")
	}
}

func TestSettingsSaveRequiresExplicitReload(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(fmt.Sprint(custom), func(t *testing.T) {
			previous := config.OverrideConfigDir
			config.OverrideConfigDir = t.TempDir()
			t.Cleanup(func() { config.OverrideConfigDir = previous })
			path := filepath.Join(config.OverrideConfigDir, "settings.json")
			selected := ""
			if custom {
				path = filepath.Join(t.TempDir(), "custom.json")
				selected = path
			}
			if err := os.WriteFile(path, []byte(`{"editor":{"tabSize":7},"git":{"pollInterval":20}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg := config.Load(selected)
			borders := BuildBorderSet(cfg.Theme.Borders)
			a := BuildAppFromConfig(&cfg, &borders, workspace.New(nil), nil)
			t.Cleanup(func() { a.CloseTasks(); a.EditorGroup.CloseAllTabs() })
			if a.Repository.pollWait != 20*time.Second {
				t.Fatalf("startup poll wait = %s, want 20s", a.Repository.pollWait)
			}
			if err := a.EditorGroup.OpenFile(path); err != nil {
				t.Fatal(err)
			}
			editor := a.EditorGroup.Editor
			editor.ExecCommand(&undo.ReplaceLinesCommand{
				OldLines: append([]string(nil), editor.Buf.Lines...),
				NewLines: []string{`{"editor":{"tabSize":2},"git":{"pollInterval":45}}`},
			})
			editor.FlushOnChange()
			a.SaveFile()
			if a.Settings.Editor.TabSize != 7 {
				t.Errorf("file save reloaded settings: tabSize=%d", a.Settings.Editor.TabSize)
			}
			disk, err := config.ReadSettingsFile(path)
			if err != nil || disk.Editor.TabSize != 2 {
				t.Fatalf("file was not saved: tabSize=%d, error=%v", disk.Editor.TabSize, err)
			}
			a.ReloadSettings()
			if a.Settings.Editor.TabSize != 2 {
				t.Errorf("explicit reload did not read selected file: tabSize=%d", a.Settings.Editor.TabSize)
			}
			if a.Repository.pollWait != 45*time.Second {
				t.Errorf("reloaded poll wait = %s, want 45s", a.Repository.pollWait)
			}
		})
	}
}
