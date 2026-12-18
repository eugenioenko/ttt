package plugin

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
)

func (m *Manager) pluginFolders(pluginDir string) iter.Seq[string] {
	return func(yield func(string) bool) {
		entries, err := os.ReadDir(pluginDir)
		if err != nil {
			if pluginDir == m.systemDir {
				m.discoveryError(pluginDir, err)
			}
			return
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
			if !yield(dir) {
				return
			}
		}
	}
}

func (m *Manager) pluginManifests(pluginDir string) iter.Seq2[string, Manifest] {
	return func(yield func(string, Manifest) bool) {
		for dir := range m.pluginFolders(pluginDir) {
			manifest, err := LoadManifest(dir)
			if err != nil {
				slog.Warn("skip plugin", "dir", filepath.Base(dir), "error", err)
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

// installedDir finds name's folder in pluginsDir, or returns "" if there is
// none. A cloned plugin's folder is named after its repository, which can
// differ from the manifest name, so the folder name alone proves nothing.
func (m *Manager) installedDir(name string) string {
	if name == "" {
		return ""
	}
	if p := m.FindPlugin(name); p != nil && withinDir(m.pluginsDir, p.Dir) {
		return p.Dir
	}
	for dir := range m.pluginFolders(m.pluginsDir) {
		if declaredName(dir) == name {
			return dir
		}
	}
	if filepath.Base(name) != name {
		return ""
	}
	dir := filepath.Join(m.pluginsDir, name)
	if withinDir(m.pluginsDir, dir) && declaredName(dir) == "" {
		return dir
	}
	return ""
}

// declaredName skips manifest validation so a plugin this version of ttt
// cannot load can still be uninstalled or updated.
func declaredName(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "plugin.ttt.json"))
	if err != nil {
		return ""
	}
	var manifest struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return ""
	}
	return manifest.Name
}
