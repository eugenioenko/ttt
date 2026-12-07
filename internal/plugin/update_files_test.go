package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVerifyStagedGitPaths(t *testing.T) {
	stage, outside := t.TempDir(), t.TempDir()
	t.Setenv("GIT_DIR", outside)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(outside, "index"))
	t.Setenv("GIT_OBJECT_DIRECTORY", outside)
	if _, err := remoteGitOutput(t.Context(), "-C", stage, "init"); err != nil {
		t.Fatal(err)
	}
	if err := verifyStagedGitPaths(t.Context(), stage); err != nil {
		t.Fatalf("editor's Git environment redirected the staged repo: %v", err)
	}
	if _, err := remoteGitOutput(t.Context(), "-C", stage, "config", "core.worktree", outside); err != nil {
		t.Fatal(err)
	}
	if err := verifyStagedGitPaths(t.Context(), stage); err == nil {
		t.Fatal("staged Git could operate on an external worktree")
	}
}

func TestPublishingCheckoutPreservesNewLiveEdits(t *testing.T) {
	live, stage := writePluginDir(t, t.TempDir(), "pack"), t.TempDir()
	if err := os.Mkdir(filepath.Join(live, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	before, err := snapshotPluginCheckout(t.Context(), live, stage, nil)
	if err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(live, "local.txt")
	if err := os.WriteFile(note, []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := publishPluginCheckout(t.Context(), stage, live, before); err == nil {
		t.Fatal("published a snapshot older than the live tree")
	}
	if data, err := os.ReadFile(note); err != nil || string(data) != "keep me" {
		t.Fatalf("lost concurrent edit: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(live, ".git", "index.lock")); !os.IsNotExist(err) {
		t.Fatalf("update left its index lock: %v", err)
	}
}

func TestStalePluginOperationsPreserveCheckoutArchive(t *testing.T) {
	m, pluginsDir := newTestManager(t)
	slot, err := checkoutBackupSlot(pluginsDir, "real-plugin", true)
	requireNoError(t, err)
	archive := filepath.Dir(filepath.Dir(slot))
	name := filepath.Base(archive)
	saved := filepath.Join(slot, "local-edit")
	requireNoError(t, os.WriteFile(saved, []byte("keep"), 0600))
	m.registry.AddOrUpdate(name, "", "", "pack", "1", PermissionSet{})
	requireNoError(t, m.Uninstall(name))
	requireNoError(t, m.DenyPlugin(&Plugin{Name: name, Dir: archive}))
	src := writePluginDir(t, t.TempDir(), name)
	if err := replacePluginDirectory(t.Context(), src, archive); err == nil {
		t.Fatal("update replaced the checkout archive")
	}
	if data, err := os.ReadFile(saved); err != nil || string(data) != "keep" {
		t.Fatalf("plugin operation changed another checkout's backup: %q, %v", data, err)
	}
}

func TestArchiveAllocationKeepsEmptyForeignDirectory(t *testing.T) {
	pluginsDir := t.TempDir()
	foreign := filepath.Join(pluginsDir, archiveBase)
	requireNoError(t, os.Mkdir(foreign, 0700))
	dir, err := os.Open(foreign)
	requireNoError(t, err)
	before, err := dir.Stat()
	requireNoError(t, err)
	requireNoError(t, dir.Close())
	slot, err := checkoutBackupSlot(pluginsDir, "pack", true)
	requireNoError(t, err)
	after, err := os.Stat(foreign)
	requireNoError(t, err)
	if !os.SameFile(before, after) || isCheckoutArchive(foreign) || filepath.Dir(filepath.Dir(slot)) == foreign {
		t.Fatal("an empty directory was claimed for backups")
	}
	if entries, err := os.ReadDir(foreign); err != nil || len(entries) != 0 {
		t.Fatalf("an empty directory was modified: %v, %v", entries, err)
	}
}

func TestCheckoutRecovery(t *testing.T) {
	for _, state := range []string{"before-first-rename", "between-renames", "after-publish", "uninstalled", "foreign-lock", "active-publisher"} {
		t.Run(state, func(t *testing.T) {
			m, pluginsDir := newTestManager(t)
			const name = "pack"
			m.registry.AddOrUpdate(name, "", "", "", "1", PermissionSet{})
			m.registry.SetEnabled(name, false)
			if err := m.registry.Save(); err != nil {
				t.Fatal(err)
			}
			live := writePluginDir(t, pluginsDir, name)
			if err := os.Mkdir(filepath.Join(live, ".git"), 0700); err != nil {
				t.Fatal(err)
			}
			slot, err := checkoutBackupSlot(pluginsDir, name, true)
			if err != nil {
				t.Fatal(err)
			}
			lock := filepath.Join(".git", "index.lock")
			marker := checkoutLockMarker(name)
			if state == "foreign-lock" {
				marker = checkoutLockMarker("another-plugin")
			}
			if err := os.WriteFile(filepath.Join(live, lock), marker, 0600); err != nil {
				t.Fatal(err)
			}
			pending := filepath.Join(slot, "pending")
			if state != "before-first-rename" {
				if err := os.Rename(live, pending); err != nil {
					t.Fatal(err)
				}
			}
			switch state {
			case "uninstalled":
				if err := os.Rename(pending, filepath.Join(slot, "previous")); err != nil {
					t.Fatal(err)
				}
			case "after-publish":
				writePluginDir(t, pluginsDir, name)
				if err := os.WriteFile(filepath.Join(live, "main.ttt.lua"), []byte("new"), 0644); err != nil {
					t.Fatal(err)
				}
			case "active-publisher":
				guard, err := lockCheckoutSlot(slot)
				if err != nil {
					t.Fatal(err)
				}
				if err := recoverPluginCheckout(pluginsDir, name); !errors.Is(err, errCheckoutSlotBusy) {
					t.Fatalf("recovery during an active publication returned %v", err)
				}
				if _, err := os.Lstat(live); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("a competing recovery restored the live directory: %v", err)
				}
				if data, err := os.ReadFile(filepath.Join(pending, lock)); err != nil || string(data) != string(marker) {
					t.Fatalf("a competing recovery changed the pending lock: %q, %v", data, err)
				}
				if err := guard.Close(); err != nil {
					t.Fatal(err)
				}
			}
			// Even a stray manifest at the archive root does not affect recovery or discovery.
			archive := filepath.Dir(filepath.Dir(slot))
			writePluginDir(t, filepath.Dir(archive), filepath.Base(archive))
			m.LoadAll()
			count := 0
			for dir := range m.pluginManifests(pluginsDir) {
				if dir != live {
					t.Fatalf("discovered backup at %s", dir)
				}
				count++
			}
			if state == "uninstalled" || state == "foreign-lock" {
				if count != 0 {
					t.Fatal("restored a checkout without a pending update")
				}
				if state == "foreign-lock" {
					if data, err := os.ReadFile(filepath.Join(pending, lock)); err != nil || string(data) != string(marker) {
						t.Fatalf("changed an unrelated lock: %q, %v", data, err)
					}
				}
				return
			}
			if count != 1 {
				t.Fatalf("discovered %d checkouts", count)
			}
			if _, err := os.Lstat(filepath.Join(live, lock)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("recovered checkout still locked: %v", err)
			}
			want := "-- noop"
			if state == "after-publish" {
				want = "new"
				if _, err := os.Stat(filepath.Join(slot, "previous", "main.ttt.lua")); err != nil {
					t.Fatal(err)
				}
			}
			if data, err := os.ReadFile(filepath.Join(live, "main.ttt.lua")); err != nil || string(data) != want {
				t.Fatalf("recovered code = %q, %v", data, err)
			}
		})
	}
}

func TestPublishRetainsOnePreviousCheckout(t *testing.T) {
	pluginsDir := t.TempDir()
	live := writePluginDir(t, pluginsDir, "pack")
	if err := os.Mkdir(filepath.Join(live, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	slot, err := checkoutBackupSlot(pluginsDir, "pack", true)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Dir(filepath.Dir(slot))
	writePluginDir(t, filepath.Dir(archive), filepath.Base(archive))
	previous := filepath.Join(slot, "previous")
	want := "-- noop"
	for _, update := range []string{"second", "third"} {
		stage := t.TempDir()
		initial, err := snapshotPluginCheckout(t.Context(), live, stage, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stage, "main.ttt.lua"), []byte(update), 0644); err != nil {
			t.Fatal(err)
		}
		var opened *os.File
		if runtime.GOOS != "windows" {
			// A POSIX editor can keep writing through its handle after the rename.
			opened, err = os.OpenFile(filepath.Join(live, "main.ttt.lua"), os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = opened.Close() })
		}
		if err := publishPluginCheckout(t.Context(), stage, live, initial); err != nil {
			t.Fatal(err)
		}
		if opened != nil {
			if _, err := opened.WriteString(" late edit"); err != nil {
				t.Fatal(err)
			}
			want += " late edit"
		}
		if data, err := os.ReadFile(filepath.Join(previous, "main.ttt.lua")); err != nil || string(data) != want {
			t.Fatalf("previous generation = %q, %v, want %q", data, err, want)
		}
		if _, err := os.Stat(filepath.Join(previous, ".git", "index.lock")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retained checkout still locked: %v", err)
		}
		want = update
	}
}

func TestRecoveryPreservesUnownedPaths(t *testing.T) {
	pluginsDir := t.TempDir()
	if err := recoverPluginCheckout(pluginsDir, filepath.Join("..", "outside")); err == nil {
		t.Fatal("accepted a plugin name outside the plugin directory")
	}
	slot, err := checkoutBackupSlot(pluginsDir, "pack", true)
	if err != nil {
		t.Fatal(err)
	}
	previous := writePluginDir(t, slot, "previous")
	pending := filepath.Join(slot, "pending")
	if err := os.MkdirAll(filepath.Join(pending, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pending, ".git", "index.lock"), checkoutLockMarker("pack"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := retainPreviousCheckout(slot, markedCheckoutFile(pending, "index.lock", "pack")); err == nil {
		t.Fatal("accepted unowned previous checkout")
	}
	if _, err := os.Stat(filepath.Join(previous, "plugin.ttt.json")); err != nil {
		t.Fatal(err)
	}
	outside := writePluginDir(t, t.TempDir(), "linked")
	if err := os.Mkdir(filepath.Join(outside, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	externalLock := filepath.Join(outside, ".git", "index.lock")
	if err := os.WriteFile(externalLock, checkoutLockMarker("linked"), 0600); err != nil {
		t.Fatal(err)
	}
	linkedSlot, err := checkoutBackupSlot(pluginsDir, "linked", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(linkedSlot, "pending")); err != nil {
		t.Skipf("cannot create directory symlinks: %v", err)
	}
	if err := recoverPluginCheckout(pluginsDir, "linked"); err == nil {
		t.Fatal("recognized a linked backup as the original checkout")
	}
	if data, err := os.ReadFile(externalLock); err != nil || string(data) != string(checkoutLockMarker("linked")) {
		t.Fatalf("recovery changed the external lock: %q, %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(pluginsDir, "linked")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recovery published a linked checkout: %v", err)
	}
}

func TestPublishingRefusesForeignPreviousCheckout(t *testing.T) {
	pluginsDir, stage := t.TempDir(), t.TempDir()
	live := writePluginDir(t, pluginsDir, "pack")
	if err := os.Mkdir(filepath.Join(live, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	before, err := snapshotPluginCheckout(t.Context(), live, stage, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "main.ttt.lua"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	slot, err := checkoutBackupSlot(pluginsDir, "pack", true)
	if err != nil {
		t.Fatal(err)
	}
	previous := writePluginDir(t, slot, "previous")
	if err := publishPluginCheckout(t.Context(), stage, live, before); err == nil {
		t.Fatal("published an update into an occupied backup slot")
	}
	for _, dir := range []string{live, previous} {
		if data, err := os.ReadFile(filepath.Join(dir, "main.ttt.lua")); err != nil || string(data) != "-- noop" {
			t.Fatalf("changed existing checkout at %s: %q, %v", dir, data, err)
		}
	}
	for _, path := range []string{filepath.Join(slot, "pending"), filepath.Join(live, ".git", "index.lock")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected publication state at %s: %v", path, err)
		}
	}
}

func TestInterruptedArchiveCleanupAllowsRecovery(t *testing.T) {
	pluginsDir := t.TempDir()
	live := writePluginDir(t, pluginsDir, "pack")
	slot, err := checkoutBackupSlot(pluginsDir, "pack", true)
	if err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(slot, "previous")
	pending := filepath.Join(slot, "pending")
	for dir, marker := range map[string]string{previous: previousCheckoutMarker, pending: "index.lock"} {
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", marker), checkoutLockMarker("pack"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(pending, "old.txt"), []byte("outgoing"), 0644); err != nil {
		t.Fatal(err)
	}
	retired, err := retirePreviousCheckout(previous)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(retired, "checkout", ".git", previousCheckoutMarker)); err != nil {
		t.Fatal(err)
	}
	if err := recoverPluginCheckout(pluginsDir, "pack"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(live, "plugin.ttt.json")); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(previous, "old.txt")); err != nil || string(data) != "outgoing" {
		t.Fatalf("latest outgoing checkout was not retained: %q, %v", data, err)
	}
}

func TestLinkCheckoutLock(t *testing.T) {
	pluginsDir := t.TempDir()
	live := writePluginDir(t, pluginsDir, "pack")
	if err := os.Mkdir(filepath.Join(live, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(live, ".git", "index.lock")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := linkCheckoutLock(live); !errors.Is(err, os.ErrExist) {
		t.Fatalf("installing a marker over another Git lock returned %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
		t.Fatalf("existing index lock changed: %q, %v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	owner, err := linkCheckoutLock(live)
	if err != nil {
		t.Fatal(err)
	}
	got := markedCheckoutFile(live, "index.lock", "pack")
	if got == nil || !os.SameFile(got, owner) {
		t.Fatal("published lock does not contain the complete recovery marker")
	}
	if entries, err := os.ReadDir(pluginsDir); err != nil || len(entries) != 1 || entries[0].Name() != "pack" {
		t.Fatalf("unpublished marker files remain: %v, %v", entries, err)
	}
}

func TestReplacePluginDirectory(t *testing.T) {
	for _, mode := range []string{"success", "copy-failure", "backup-failure", "replace-failure", "rollback-failure"} {
		t.Run(mode, func(t *testing.T) {
			parent := t.TempDir()
			dst := writePluginDir(t, parent, "p")
			src := writePluginDir(t, t.TempDir(), "p")
			write := func(path, text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(dst, "main.ttt.lua"), "old code")
			write(filepath.Join(dst, "obsolete.lua"), "old only")
			write(filepath.Join(src, "main.ttt.lua"), "new code")
			write(filepath.Join(src, "added.lua"), "new only")
			if mode == "copy-failure" {
				src = filepath.Join(src, "main.ttt.lua")
			}
			injected := errors.New("rename failed")
			calls := 0
			backup := ""
			rename := func(from, to string) error {
				calls++
				if calls == 1 {
					backup = to
				}
				if (mode == "backup-failure" && calls == 1) || ((mode == "replace-failure" || mode == "rollback-failure") && calls == 2) || (mode == "rollback-failure" && calls == 3) {
					return injected
				}
				return os.Rename(from, to)
			}
			err := replacePluginDirectoryWithRename(t.Context(), src, dst, rename)
			if mode == "success" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("failed update reported success")
			}
			if strings.Contains(mode, "failure") && mode != "copy-failure" && !errors.Is(err, injected) {
				t.Fatalf("error = %v, want rename failure", err)
			}
			check := func(dir, name, want string) {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(data) != want {
					t.Fatalf("%s/%s = %q, error %v, want %q", dir, name, data, err, want)
				}
			}
			switch mode {
			case "success":
				check(dst, "main.ttt.lua", "new code")
				check(dst, "added.lua", "new only")
				if _, err := os.Stat(filepath.Join(dst, "obsolete.lua")); !os.IsNotExist(err) {
					t.Fatalf("obsolete file remains: %v", err)
				}
			case "rollback-failure":
				check(backup, "main.ttt.lua", "old code")
				check(backup, "obsolete.lua", "old only")
				if !strings.Contains(err.Error(), backup) {
					t.Fatalf("error omits recovery path: %v", err)
				}
			default:
				check(dst, "main.ttt.lua", "old code")
				check(dst, "obsolete.lua", "old only")
				if _, err := os.Stat(filepath.Join(dst, "added.lua")); !os.IsNotExist(err) {
					t.Fatalf("failed update mixed new files into installation: %v", err)
				}
			}
			if mode != "rollback-failure" {
				entries, err := os.ReadDir(parent)
				if err != nil || len(entries) != 1 || entries[0].Name() != "p" {
					t.Fatalf("staging files remain: %v, error %v", entries, err)
				}
			}
		})
	}
}
