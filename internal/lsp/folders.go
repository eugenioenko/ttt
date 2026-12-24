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
	// The shared server is kept whatever the folders change to: a second one
	// would not see the unsaved changes of documents still open on the first.
	// Those documents need their project, so closed folders stay known to it.
	for server, root := range m.sharedRoots {
		if m.failedLocked(server, root) {
			m.forgetSharedRootLocked(server)
		} else {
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
	isProject := m.isProject(server, project)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.sharesFoldersLocked(server) {
		return ""
	}
	if len(m.folders) == 0 {
		return m.shareProjectLocked(server, project, isProject)
	}
	if root := m.sharedRoots[server]; root != "" {
		return root
	}
	m.sharedRoots[server] = m.folders[0]
	return m.folders[0]
}

// The root stays put until the process stops, even before it has started, so
// files opened together do not each start their own.
func (m *Manager) shareProjectLocked(server, project string, isProject bool) string {
	if m.failedLocked(server, m.sharedRoots[server]) {
		m.forgetSharedRootLocked(server)
	}
	if isProject && !slices.Contains(m.projects[server], project) {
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

// startFolders returns the folders a new server is told about. A server reads
// everything in them, so the directory of a file outside any project is left out.
func (m *Manager) startFolders(server, root string) []string {
	if folders := m.foldersFor(server, root); len(folders) > 0 {
		return folders
	}
	if m.isProject(server, root) {
		return []string{root}
	}
	return nil
}

func (m *Manager) isProject(server, dir string) bool {
	m.mu.Lock()
	cfg, open := m.config.Servers[server], slices.Contains(m.folders, dir)
	m.mu.Unlock()
	if open {
		return true
	}
	markers := cfg.RootMarkers
	if markers == nil {
		markers = m.markerHints(cfg)
	}
	return dir != "" && FindRoot(dir, markers) == filepath.Clean(dir)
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
	if len(paths) == 0 {
		return nil
	}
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
		// Never nil: servers drop the whole event when a list is null.
		return slices.DeleteFunc(append([]WorkspaceFolder{}, from...), func(f WorkspaceFolder) bool { return slices.Contains(remove, f) })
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
		switch r.Method {
		case "workspace/didChangeWorkspaceFolders":
			if c.folderRegistrations == nil {
				c.folderRegistrations = make(map[string]bool)
			}
			c.folderRegistrations[r.ID] = true
		case "workspace/didChangeWatchedFiles":
			if c.fileRegistrations == nil {
				c.fileRegistrations = make(map[string][]fileWatcher)
			}
			c.fileRegistrations[r.ID] = parseFileWatchers(r.RegisterOptions)
		}
	}
}

func (c *Client) unregisterCapabilities(params json.RawMessage) {
	var p UnregistrationParams
	_ = json.Unmarshal(params, &p)
	c.foldersMu.Lock()
	defer c.foldersMu.Unlock()
	for _, r := range p.Unregistrations {
		switch r.Method {
		case "workspace/didChangeWorkspaceFolders":
			delete(c.folderRegistrations, r.ID)
		case "workspace/didChangeWatchedFiles":
			delete(c.fileRegistrations, r.ID)
			if len(c.fileRegistrations) == 0 {
				clear(c.pendingFiles.changes)
				c.pendingFiles.paths = nil
			}
		}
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
