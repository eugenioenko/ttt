package lsp

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
)

type fileWatcher struct {
	base, pattern string
	kind          uint32
}

func parseFileWatchers(options json.RawMessage) []fileWatcher {
	var p struct {
		Watchers []struct {
			GlobPattern json.RawMessage `json:"globPattern"`
			Kind        *uint32         `json:"kind"`
		} `json:"watchers"`
	}
	if json.Unmarshal(options, &p) != nil {
		return nil
	}
	var watchers []fileWatcher
	for _, w := range p.Watchers {
		f := fileWatcher{kind: 7}
		if w.Kind != nil {
			f.kind = *w.Kind
		}
		if json.Unmarshal(w.GlobPattern, &f.pattern) != nil {
			var relative struct {
				BaseURI json.RawMessage `json:"baseUri"`
				Pattern string          `json:"pattern"`
			}
			if json.Unmarshal(w.GlobPattern, &relative) != nil {
				continue
			}
			var base WorkspaceFolder
			if json.Unmarshal(relative.BaseURI, &base.URI) != nil && json.Unmarshal(relative.BaseURI, &base) != nil {
				continue
			}
			f.base, f.pattern = URIToPath(base.URI), relative.Pattern
			if !strings.HasPrefix(base.URI, "file:") || !filepath.IsAbs(f.base) {
				continue
			}
		}
		if f.pattern != "" && doublestar.ValidatePattern(f.pattern) {
			watchers = append(watchers, f)
		}
	}
	return watchers
}

func (f fileWatcher) matches(path, rel string, kind FileChangeType) bool {
	// WatchKind is a bit mask (1, 2, 4), FileChangeType is an enum (1, 2, 3).
	if f.kind&(1<<(kind-1)) == 0 {
		return false
	}
	if f.base != "" {
		var err error
		rel, err = filepath.Rel(f.base, path)
		if err != nil || !filepath.IsLocal(rel) {
			return false
		}
	} else if filepath.IsAbs(f.pattern) {
		rel = path
	} else if strings.HasPrefix(f.pattern, "{") && doublestar.MatchUnvalidated(f.pattern, filepath.ToSlash(path)) {
		return true
	}
	return doublestar.MatchUnvalidated(f.pattern, filepath.ToSlash(rel))
}

func IgnoredWatchPath(rel string) bool {
	for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		if part == ".git" || part == ".jj" || part == "node_modules" {
			return true
		}
	}
	return false
}

func matchesFileWatchers(watchers []fileWatcher, roots []string, path string, kind FileChangeType) bool {
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) || IgnoredWatchPath(rel) {
			continue
		}
		for _, w := range watchers {
			if w.matches(path, rel, kind) {
				return true
			}
		}
	}
	return false
}

func (m *Manager) NotifyFileChange(path string, kind FileChangeType) {
	m.queueFileChange(path, kind, false)
}

func (m *Manager) NotifyFileOperation(path string, kind FileChangeType) {
	m.queueFileChange(path, kind, true)
}

// A creation already seen before starting the save cannot have come
// from this save's atomic rename, even if the file exists now.
func (m *Manager) BeforeFileSave(path string) {
	abs, err := filepath.Abs(path)
	if err != nil || path == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, start := range m.servers {
		if c := start.client; c != nil {
			c.foldersMu.Lock()
			if file := c.pendingFiles.changes[abs]; file.tentative {
				file.tentative = false
				c.pendingFiles.changes[abs] = file
			}
			c.foldersMu.Unlock()
		}
	}
}

func fileWatchRoots(root string, folders []WorkspaceFolder) []string {
	if len(folders) == 0 {
		return []string{root}
	}
	roots := make([]string, len(folders))
	for i, f := range folders {
		roots[i] = URIToPath(f.URI)
	}
	return roots
}

func (m *Manager) FileWatchRoots() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var roots []string
	for key, start := range m.servers {
		if c := start.client; c != nil {
			c.foldersMu.Lock()
			watching, folders := len(c.fileRegistrations) != 0, c.workspaceFolders
			c.foldersMu.Unlock()
			if watching {
				_, root, _ := strings.Cut(key, "\x00")
				roots = append(roots, fileWatchRoots(root, folders)...)
			}
		}
	}
	return roots
}

type fileScan struct {
	root    string
	changes map[string]FileChangeType
}

// BeginFileScan records entry changes from both the editor and existing
// watches until the returned function is called, even across batch flushes.
func (m *Manager) BeginFileScan(root string) func() map[string]FileChangeType {
	scan := &fileScan{root: root, changes: make(map[string]FileChangeType)}
	m.mu.Lock()
	if m.fileScans == nil {
		m.fileScans = make(map[*fileScan]struct{})
	}
	m.fileScans[scan] = struct{}{}
	m.mu.Unlock()
	return func() map[string]FileChangeType {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.fileScans, scan)
		return scan.changes
	}
}

func (m *Manager) queueFileChange(path string, kind FileChangeType, fromEditor bool) {
	if path == "" {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if kind != FileChanged {
		for scan := range m.fileScans {
			if rel, err := filepath.Rel(scan.root, abs); err == nil && filepath.IsLocal(rel) && !IgnoredWatchPath(rel) {
				scan.changes[abs] = kind
			}
		}
	}
	for key, start := range m.servers {
		if c := start.client; c != nil && c.queueFileChange(abs, kind, fromEditor) {
			// A fixed window also flushes when a checkout never goes quiet.
			time.AfterFunc(150*time.Millisecond, func() { m.flushFileChanges(key, c) })
		}
	}
}

type fileBatch struct {
	paths   []string
	changes map[string]pendingFile
}

type pendingFile struct {
	created, deleted bool
	tentative        bool
}

func (c *Client) queueFileChange(path string, kind FileChangeType, fromEditor bool) bool {
	c.foldersMu.Lock()
	defer c.foldersMu.Unlock()
	if len(c.fileRegistrations) == 0 {
		return false
	}
	b := &c.pendingFiles
	first := b.changes == nil
	if first {
		b.changes = make(map[string]pendingFile)
	}
	file, seen := b.changes[path]
	if !seen {
		b.paths = append(b.paths, path)
		file.created = kind == FileCreated
		file.tentative = file.created && !fromEditor
	}
	// An atomic replacement can look like a create before the editor
	// reports that it saved an existing file.
	if file.tentative && (fromEditor || kind == FileDeleted) {
		file.created = kind != FileChanged
		file.tentative = false
	}
	file.deleted = kind == FileDeleted
	b.changes[path] = file
	return first
}

func (m *Manager) flushFileChanges(key string, c *Client) {
	c.fileSyncMu.Lock()
	defer c.fileSyncMu.Unlock()
	c.foldersMu.Lock()
	pending, folders := c.pendingFiles, c.workspaceFolders
	c.pendingFiles = fileBatch{}
	var watchers []fileWatcher
	for _, ws := range c.fileRegistrations {
		watchers = append(watchers, ws...)
	}
	c.foldersMu.Unlock()

	server, root, _ := strings.Cut(key, "\x00")
	roots := fileWatchRoots(root, folders)
	var params DidChangeWatchedFilesParams
	for _, path := range pending.paths {
		file := pending.changes[path]
		kind := FileChanged
		switch {
		case file.created && file.deleted:
			continue
		case file.created:
			kind = FileCreated
		case file.deleted:
			kind = FileDeleted
		}
		if matchesFileWatchers(watchers, roots, path, kind) && !m.excludes(server, path) {
			params.Changes = append(params.Changes, FileEvent{FileURI(path), kind})
		}
	}
	if len(params.Changes) != 0 && !c.closing.Load() && m.IsCurrentClient(server, root, c) {
		if err := c.notify("workspace/didChangeWatchedFiles", params); err != nil {
			c.log("error", "watched files: "+err.Error())
		}
	}
}
