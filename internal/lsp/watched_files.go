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

func matchesFileWatchers(watchers []fileWatcher, roots []string, path string, kind FileChangeType) bool {
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
			if part == ".git" || part == ".jj" || part == "node_modules" {
				return false
			}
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
	kind            FileChangeType
	createdByEditor bool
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
	// A watcher can report an atomic replacement as a create before or
	// after the save. Only the editor knows when it created a new file.
	old := b.changes[path]
	if old.kind == 0 {
		b.paths = append(b.paths, path)
	} else if kind != FileDeleted {
		if old.createdByEditor || (!fromEditor && old.kind == FileCreated) {
			kind = FileCreated
		} else if old.kind != FileCreated && kind == FileCreated {
			kind = FileChanged
		}
	}
	b.changes[path] = pendingFile{kind, old.createdByEditor || (fromEditor && kind == FileCreated)}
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
	var roots []string
	for _, f := range folders {
		roots = append(roots, URIToPath(f.URI))
	}
	if len(roots) == 0 {
		roots = []string{root}
	}
	var params DidChangeWatchedFilesParams
	for _, path := range pending.paths {
		change := pending.changes[path]
		kind := change.kind
		if change.createdByEditor && kind == FileDeleted {
			continue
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
