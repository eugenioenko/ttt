package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacyPluginInBackupDirectory(t *testing.T) {
	m, pluginsDir := newTestManager(t)
	if _, err := m.Install("https://example.org/"+pluginBackupDir+".git", ""); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("new installation in the reserved directory: %v", err)
	}
	dir := writePluginDir(t, pluginsDir, pluginBackupDir)
	for _, args := range [][]string{{"init"}, {"add", "."}, {"-c", "user.name=test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-qm", "plugin"}} {
		if _, err := remoteGitOutput(t.Context(), append([]string{"-C", dir}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	const alias = "https://test.invalid/ordinary"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(dir)+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", alias)
	if _, err := m.Install(alias, ""); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("installed a reserved manifest through an alias: %v", err)
	}
	if pending := m.LoadAll(); len(pending) != 1 || pending[0].Dir != dir {
		t.Fatalf("expected legacy plugin at %s, got %v", dir, pending)
	}
	if _, err := checkoutBackupSlot(pluginsDir, "another", true); err == nil || !strings.Contains(err.Error(), dir) {
		t.Fatalf("backup path conflict was not reported: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "another")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup touched the existing plugin: %v", err)
	}
}

func TestLegacySubdirectoryPluginInBackupDirectory(t *testing.T) {
	m, pluginsDir := newTestManager(t)
	dir := writePluginDir(t, pluginsDir, pluginBackupDir)
	if pending := m.LoadAll(); len(pending) != 0 {
		t.Fatal("an unregistered manifest inside the archive was discovered")
	}
	m.registry.AddOrUpdate(pluginBackupDir, "", "https://example.org/plugins", "old/pack", "1", PermissionSet{})
	if err := m.registry.Save(); err != nil {
		t.Fatal(err)
	}
	m.LoadAll()
	t.Cleanup(m.Shutdown)
	if p := m.FindPlugin(pluginBackupDir); p == nil || p.Dir != dir {
		t.Fatal("the previously installed subdirectory plugin was not loaded")
	}
	if _, err := checkoutBackupSlot(pluginsDir, "another", true); err == nil || !strings.Contains(err.Error(), dir) {
		t.Fatalf("backup path conflict was not reported: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "another")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup touched the existing subdirectory plugin: %v", err)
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
