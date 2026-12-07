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
	return m.scanManifests(pluginDir, nil)
}

type startupRetry func(deadline time.Time) bool

func (m *Manager) scanManifests(pluginDir string, retry startupRetry) iter.Seq2[string, Manifest] {
	recoverCheckouts := retry != nil && pluginDir == m.pluginsDir
	return func(yield func(string, Manifest) bool) {
		entries, err := os.ReadDir(pluginDir)
		if err != nil {
			if pluginDir == m.systemDir {
				m.discoveryError(pluginDir, err)
			}
			return
		}
		if recoverCheckouts {
			entries = m.recoverStartupEntries(entries, retry)
		}
		for _, entry := range entries {
			dir := filepath.Join(pluginDir, entry.Name())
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
			if pluginDir == m.pluginsDir && strings.EqualFold(entry.Name(), pluginBackupDir) && (err != nil || !m.legacyPluginBackupDir(dir, manifest)) {
				continue
			}
			if recoverCheckouts && errors.Is(err, os.ErrNotExist) && m.registry.Find(entry.Name()) != nil {
				// Publication can begin after ReadDir and before the manifest is opened.
				if recoveryErr := recoverStartupCheckout(pluginDir, entry.Name(), retry); recoveryErr != nil {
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

func (m *Manager) recoverStartupEntries(entries []os.DirEntry, retry startupRetry) []os.DirEntry {
	present := make(map[string]bool, len(entries))
	for _, entry := range entries {
		present[entry.Name()] = true
	}
	for _, entry := range m.registry.Entries {
		if entry.SystemManaged || entry.SystemApproval || entry.Path != "" || strings.EqualFold(entry.Name, pluginBackupDir) {
			continue
		}
		dir := filepath.Join(m.pluginsDir, entry.Name)
		if err := recoverStartupCheckout(m.pluginsDir, entry.Name, retry); err != nil {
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

func waitForCheckout(deadline time.Time) bool {
	if !time.Now().Before(deadline) {
		return false
	}
	time.Sleep(20 * time.Millisecond)
	return true
}

func recoverStartupCheckout(pluginsDir, name string, retry startupRetry) error {
	deadline := time.Now().Add(time.Second)
	for {
		err := recoverPluginCheckout(pluginsDir, name)
		if !errors.Is(err, errCheckoutSlotBusy) || !retry(deadline) {
			return err
		}
	}
}

// Older root clones carry Git metadata. A subdirectory installation is a plain
// directory and records its source subdirectory in the user's plugin registry.
func (m *Manager) legacyPluginBackupDir(dir string, manifest Manifest) bool {
	if strings.EqualFold(manifest.Name, pluginBackupDir) && m.registry != nil {
		if entry := m.registry.Find(manifest.Name); entry != nil && entry.Path != "" && !entry.SystemManaged && !entry.SystemApproval {
			return true
		}
	}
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
	return true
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
