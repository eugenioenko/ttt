package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (m *Manager) pluginManifests(pluginDir string) iter.Seq2[string, Manifest] {
	return m.scanManifests(pluginDir, false)
}

func (m *Manager) scanManifests(pluginDir string, startup bool) iter.Seq2[string, Manifest] {
	recoverCheckouts := startup && pluginDir == m.pluginsDir
	return func(yield func(string, Manifest) bool) {
		entries, err := os.ReadDir(pluginDir)
		if err != nil {
			if pluginDir == m.systemDir {
				m.discoveryError(pluginDir, err)
			}
			return
		}
		if recoverCheckouts {
			entries = m.recoverStartupEntries(entries)
		}
		for _, entry := range entries {
			dir := filepath.Join(pluginDir, entry.Name())
			if pluginDir == m.pluginsDir && strings.EqualFold(entry.Name(), pluginBackupDir) && !legacyPluginBackupDir(dir) {
				continue
			}
			if !entry.IsDir() {
				// entry.IsDir reports the link's own type, so a symlinked
				// plugin dir needs its target checked instead.
				if entry.Type()&fs.ModeSymlink == 0 {
					continue
				}
				linked, err := isLinkedDir(dir, pluginDir)
				if err != nil && pluginDir == m.systemDir {
					m.discoveryError(dir, err)
				}
				if !linked {
					continue
				}
			}
			manifest, err := LoadManifest(dir)
			if recoverCheckouts && errors.Is(err, os.ErrNotExist) && m.registry.Find(entry.Name()) != nil {
				// Publication can begin after ReadDir and before the manifest is opened.
				if recoveryErr := recoverStartupCheckout(pluginDir, entry.Name()); recoveryErr != nil {
					m.discoveryError(dir, recoveryErr)
					continue
				}
				manifest, err = LoadManifest(dir)
			}
			if err != nil {
				slog.Warn("skip plugin", "dir", entry.Name(), "error", err)
				if pluginDir == m.systemDir {
					m.discoveryError(dir, err)
				}
				continue
			}
			if !yield(dir, manifest) {
				return
			}
		}
	}
}

func (m *Manager) recoverStartupEntries(entries []os.DirEntry) []os.DirEntry {
	present := make(map[string]bool, len(entries))
	for _, entry := range entries {
		present[entry.Name()] = true
	}
	for _, entry := range m.registry.Entries {
		if entry.SystemManaged || entry.SystemApproval || entry.Path != "" || strings.EqualFold(entry.Name, pluginBackupDir) {
			continue
		}
		dir := filepath.Join(m.pluginsDir, entry.Name)
		if err := recoverStartupCheckout(m.pluginsDir, entry.Name); err != nil {
			m.discoveryError(dir, err)
			continue
		}
		if !present[entry.Name] {
			// ReadDir may have observed the gap between the two publication renames.
			if info, err := os.Lstat(dir); err == nil && info.IsDir() {
				entries = append(entries, fs.FileInfoToDirEntry(info))
				present[entry.Name] = true
			}
		}
	}
	return entries
}

func recoverStartupCheckout(pluginsDir, name string) error {
	deadline := time.Now().Add(time.Second)
	for {
		err := recoverPluginCheckout(pluginsDir, name)
		if !errors.Is(err, errCheckoutSlotBusy) || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Root clones installed before the archive directory was reserved still load.
func legacyPluginBackupDir(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil {
		return false
	}
	if info.IsDir() {
		if head, err := os.Stat(filepath.Join(dir, ".git", "HEAD")); err != nil || !head.Mode().IsRegular() {
			return false
		}
	} else if !info.Mode().IsRegular() {
		return false
	}
	_, err = LoadManifest(dir)
	return err == nil
}

func (m *Manager) findManifest(name string) (string, Manifest, error) {
	for _, root := range m.pluginDirs() {
		for dir, manifest := range m.pluginManifests(root) {
			if manifest.Name == name {
				return dir, manifest, nil
			}
		}
	}
	return "", Manifest{}, fmt.Errorf("plugin %q not found", name)
}
