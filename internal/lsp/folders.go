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
	// Open documents stay on the shared server, so it is kept while the work
	// continues: a second one would not see their unsaved changes. Only a switch
	// to unrelated folders starts over.
	related := len(m.folders) == 0 || len(folders) == 0 || slices.ContainsFunc(folders, func(f string) bool {
		return slices.ContainsFunc(m.folders, func(old string) bool { return containsPath(f, old) || containsPath(old, f) })
	})
	for server, root := range m.sharedRoots {
		if !related || m.failedLocked(server, root) {
			m.forgetSharedRootLocked(server)
		} else if len(folders) == 0 {
			m.projects[server] = union(m.folders, m.projects[server])
		}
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
// folder, or "" when server runs one process per folder or project. With no
// folder open, the projects of the opened files take the folders' place.
func (m *Manager) SharedRoot(server, project string) string {
	server = strings.ToLower(server)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.sharesFoldersLocked(server) {
		return ""
	}
	if len(m.folders) == 0 {
		return m.shareProjectLocked(server, project)
	}
	if root := m.sharedRoots[server]; root != "" {
		return root
	}
	m.sharedRoots[server] = m.folders[0]
	return m.folders[0]
}

// The root stays put until the process stops, even before it has started, so
// files opened together do not each start their own.
func (m *Manager) shareProjectLocked(server, project string) string {
	if m.failedLocked(server, m.sharedRoots[server]) {
		m.forgetSharedRootLocked(server)
	}
	if !slices.Contains(m.projects[server], project) {
		m.projects[server] = append(m.projects[server], project)
	}
	if m.sharedRoots[server] == "" {
		m.sharedRoots[server] = project
	}
	return m.sharedRoots[server]
}

func (m *Manager) failedLocked(server, root string) bool {
	start := m.servers[clientKey(server, root)]
	return start != nil && (start.exited || start.err != nil)
}

func (m *Manager) forgetSharedRootLocked(server string) {
	delete(m.sharedRoots, server)
	delete(m.projects, server)
}

func (m *Manager) sharesFoldersLocked(server string) bool {
	cfg, ok := m.config.Servers[server]
	// Roslyn opens the one solution it finds under its root.
	return ok && m.config.ShouldShareServers() && len(cfg.RootMarkers) == 0 && !isRoslynServer(server, cfg.Command)
}

func (m *Manager) foldersFor(server, root string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sharedRoots[server] != root || !m.sharesFoldersLocked(server) {
		return nil
	}
	return union(m.folders, m.projects[server])
}

func union(a, b []string) []string {
	all := slices.Clone(a)
	for _, path := range b {
		if !slices.Contains(all, path) {
			all = append(all, path)
		}
	}
	return all
}

func containsPath(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (m *Manager) syncFolders(client *Client, server, root string) {
	// Reading the folders inside the lock keeps an older list from being applied
	// after a newer one.
	client.folderSyncMu.Lock()
	defer client.folderSyncMu.Unlock()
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

// Called with folderSyncMu held. foldersMu is released before the write, which a
// server waiting for its workspace/workspaceFolders reply could otherwise block.
func (c *Client) setWorkspaceFolders(paths []string) error {
	next := workspaceFoldersOf(paths)
	without := func(from, remove []WorkspaceFolder) []WorkspaceFolder {
		return slices.DeleteFunc(slices.Clone(from), func(f WorkspaceFolder) bool { return slices.Contains(remove, f) })
	}
	c.foldersMu.Lock()
	event := WorkspaceFoldersChangeEvent{Added: without(next, c.workspaceFolders), Removed: without(c.workspaceFolders, next)}
	c.workspaceFolders = next
	wanted := c.folderChanges || len(c.folderRegistrations) > 0
	c.foldersMu.Unlock()
	if !wanted || len(event.Added)+len(event.Removed) == 0 {
		return nil
	}
	return c.notify("workspace/didChangeWorkspaceFolders", DidChangeWorkspaceFoldersParams{Event: event})
}

func (c *Client) registerCapabilities(params json.RawMessage) {
	var p RegistrationParams
	_ = json.Unmarshal(params, &p)
	c.foldersMu.Lock()
	defer c.foldersMu.Unlock()
	for _, r := range p.Registrations {
		if r.Method == "workspace/didChangeWorkspaceFolders" {
			if c.folderRegistrations == nil {
				c.folderRegistrations = make(map[string]bool)
			}
			c.folderRegistrations[r.ID] = true
		}
	}
}

func (c *Client) unregisterCapabilities(params json.RawMessage) {
	var p UnregistrationParams
	_ = json.Unmarshal(params, &p)
	c.foldersMu.Lock()
	defer c.foldersMu.Unlock()
	for _, r := range p.Unregistrations {
		delete(c.folderRegistrations, r.ID)
	}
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
