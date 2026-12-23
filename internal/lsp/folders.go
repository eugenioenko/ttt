package lsp

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
)

// SetFolders records the open workspace folders and tells the servers that
// share them about the change.
func (m *Manager) SetFolders(folders []string) {
	m.mu.Lock()
	if slices.Equal(m.folders, folders) {
		m.mu.Unlock()
		return
	}
	// A shared server outlives the folder it started in as long as another of
	// its folders stays open.
	if !slices.ContainsFunc(folders, func(f string) bool { return slices.Contains(m.folders, f) }) {
		clear(m.sharedRoots)
	}
	m.folders = slices.Clone(folders)
	roots := make(map[string]string)
	for server, root := range m.sharedRoots {
		if m.servers[clientKey(server, root)] != nil {
			roots[server] = root
		}
	}
	m.mu.Unlock()
	for server, root := range roots {
		go func() {
			if client := m.ReadyClient(server, root); client != nil {
				m.syncFolders(client, server, root)
			}
		}()
	}
}

// SharedRoot returns the directory of the one process that serves every open
// folder, or "" when server runs one process per folder or project.
func (m *Manager) SharedRoot(server string) string {
	server = strings.ToLower(server)
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.folders) == 0 || !m.sharesFoldersLocked(server) {
		return ""
	}
	if root := m.sharedRoots[server]; root != "" && m.servers[clientKey(server, root)] != nil {
		return root
	}
	if m.sharedRoots == nil {
		m.sharedRoots = make(map[string]string)
	}
	m.sharedRoots[server] = m.folders[0]
	return m.folders[0]
}

func (m *Manager) sharesFoldersLocked(server string) bool {
	cfg, ok := m.config.Servers[server]
	// Roslyn opens the one solution it finds under its root.
	return ok && m.config.IsServerSharedAcrossFolders() && len(cfg.RootMarkers) == 0 && !isRoslynServer(server, cfg.Command)
}

func (m *Manager) foldersFor(server, root string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.folders) > 0 && m.sharedRoots[server] == root && m.sharesFoldersLocked(server) {
		return slices.Clone(m.folders)
	}
	return nil
}

func (m *Manager) syncFolders(client *Client, server, root string) {
	if folders := m.foldersFor(server, root); folders != nil {
		if err := client.setWorkspaceFolders(folders); err != nil {
			m.log(server, "error", "workspace folders: "+err.Error())
		}
	}
}

func workspaceFoldersOf(paths []string) []WorkspaceFolder {
	folders := make([]WorkspaceFolder, len(paths))
	for i, path := range paths {
		folders[i] = WorkspaceFolder{URI: FileURI(path), Name: filepath.Base(path)}
	}
	return folders
}

func (c *Client) setWorkspaceFolders(paths []string) error {
	next := workspaceFoldersOf(paths)
	c.foldersMu.Lock()
	defer c.foldersMu.Unlock()
	without := func(from, remove []WorkspaceFolder) []WorkspaceFolder {
		return slices.DeleteFunc(slices.Clone(from), func(f WorkspaceFolder) bool { return slices.Contains(remove, f) })
	}
	event := WorkspaceFoldersChangeEvent{Added: without(next, c.workspaceFolders), Removed: without(c.workspaceFolders, next)}
	c.workspaceFolders = next
	if !c.folderChanges || len(event.Added)+len(event.Removed) == 0 {
		return nil
	}
	return c.notify("workspace/didChangeWorkspaceFolders", DidChangeWorkspaceFoldersParams{Event: event})
}

func (c *Client) currentWorkspaceFolders() []WorkspaceFolder {
	c.foldersMu.Lock()
	defer c.foldersMu.Unlock()
	return c.workspaceFolders
}

// ChangeNotifications is true, or a registration ID, when a server wants
// workspace/didChangeWorkspaceFolders.
type ChangeNotifications bool

func (n *ChangeNotifications) UnmarshalJSON(data []byte) error {
	var id string
	if json.Unmarshal(data, &id) == nil {
		*n = id != ""
		return nil
	}
	return json.Unmarshal(data, (*bool)(n))
}
