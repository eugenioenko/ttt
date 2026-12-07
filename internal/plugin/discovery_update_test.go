package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPluginsWithArchiveNames(t *testing.T) {
	const name = ".ttt-plugin-backups"
	source := writePluginDir(t, t.TempDir(), name)
	subdir := filepath.Join("contrib", name)
	writePluginDir(t, filepath.Join(source, "contrib"), name)
	for _, args := range [][]string{{"init"}, {"add", "."}, {"-c", "user.name=test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-qm", "plugin"}} {
		if _, err := remoteGitOutput(t.Context(), append([]string{"-C", source}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	const repo = "https://test.invalid/" + name + ".git"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(source)+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", repo)
	for _, tc := range []struct{ root, subdir string }{{"plugins", ""}, {"custom", subdir}} {
		t.Run(tc.root, func(t *testing.T) {
			configDir := t.TempDir()
			pluginsDir := filepath.Join(configDir, tc.root)
			m := NewManager(pluginsDir, filepath.Join(configDir, "registry.json"))
			p, err := m.Install(repo, tc.subdir)
			if err != nil {
				t.Fatal(err)
			}
			slot, err := checkoutBackupSlot(pluginsDir, name, true)
			if err != nil {
				t.Fatal(err)
			}
			archive := writePluginDir(t, configDir, tc.root+".backups")
			if _, err := os.Stat(filepath.Join(archive, name)); err != nil {
				t.Fatalf("archive slot %s is outside %s: %v", slot, archive, err)
			}
			if pending := m.LoadAll(); len(pending) != 1 || pending[0].Dir != p.Dir {
				t.Fatalf("expected only the installed plugin, got %v", pending)
			}
		})
	}
}

func TestArchiveBesideLinkedPlugins(t *testing.T) {
	dir := t.TempDir()
	pluginsDir := filepath.Join(dir, "plugins")
	target := pluginsDir + ".backups"
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, pluginsDir); err != nil {
		t.Skipf("directory symlink unavailable: %v", err)
	}
	if _, err := checkoutBackupSlot(pluginsDir, "pack", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target+".backups", "pack")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "pack")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archive was created in the installed plugins directory: %v", err)
	}
}

func TestStartupDuringCheckoutPublication(t *testing.T) {
	for _, state := range []string{"completed", "timeout"} {
		t.Run(state, func(t *testing.T) {
			const name = "pack"
			m, pluginsDir := newTestManager(t)
			m.registry.AddOrUpdate(name, "", "", "", "1", PermissionSet{})
			if err := m.registry.Save(); err != nil {
				t.Fatal(err)
			}
			live := writePluginDir(t, pluginsDir, name)
			if err := os.Mkdir(filepath.Join(live, ".git"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(live, ".git", "index.lock"), checkoutLockMarker(name), 0600); err != nil {
				t.Fatal(err)
			}
			slot, err := checkoutBackupSlot(pluginsDir, name, true)
			if err != nil {
				t.Fatal(err)
			}
			guard, err := lockCheckoutSlot(slot)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = guard.Close() })
			pending := filepath.Join(slot, "pending")
			if err := os.Rename(live, pending); err != nil {
				t.Fatal(err)
			}
			var reported error
			m.OnDiscoveryError = func(_ string, err error) { reported = err }
			busy := 0
			m.loadAll(func(time.Time) bool {
				busy++
				if state == "timeout" {
					return waitForCheckout(time.Time{})
				}
				if busy > 1 {
					return false
				}
				next := writePluginDir(t, t.TempDir(), name)
				if err := os.Rename(next, live); err != nil {
					t.Fatal(err)
				}
				if err := guard.Close(); err != nil {
					t.Fatal(err)
				}
				return true
			})
			t.Cleanup(m.Shutdown)
			if busy != 1 {
				t.Fatalf("expected one busy retry, got %d", busy)
			}
			if state == "completed" {
				if m.FindPlugin(name) == nil || reported != nil {
					t.Fatalf("published plugin missing after startup: %v", reported)
				}
			} else {
				if !errors.Is(reported, errCheckoutSlotBusy) {
					t.Fatalf("startup failed to report the active publisher: %v", reported)
				}
				if _, err := os.Stat(live); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("startup restored over an active publication: %v", err)
				}
				if _, err := LoadManifest(pending); err != nil {
					t.Fatalf("startup changed the original checkout: %v", err)
				}
			}
		})
	}
}
