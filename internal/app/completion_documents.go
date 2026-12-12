package app

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"

	"github.com/eugenioenko/ttt/internal/lsp"
)

type completionDocumentKey struct{ path, server string }

type completionDocument struct {
	root    string
	client  *lsp.Client
	tail    <-chan struct{}
	version int
	closing bool
	pending chan func(*lsp.Client) error
}

func (s *completionState) document(a *App, path, server string, primary bool) (string, <-chan struct{}, *completionDocument) {
	if primary {
		a.DocVersionsMu.Lock()
		sent := a.lspSent[path]
		a.DocVersionsMu.Unlock()
		return a.lspWorkDirForServer(path, server), sent, nil
	}
	a.lspDocRootsMu.Lock()
	defer a.lspDocRootsMu.Unlock()
	if d := s.docs[completionDocumentKey{path, server}]; d != nil && !d.closing {
		return d.root, d.tail, d
	}
	return "", nil, nil
}

func (s *completionState) usesRootLocked(pin lspPin) bool {
	for key, d := range s.docs {
		if !d.closing && key.server == pin.server && d.root == pin.root {
			return true
		}
	}
	return false
}

type pendingRestart struct{ again, notify bool }

func (s *completionState) beginRestart(a *App, server string, quiet bool) bool {
	// A primary can start with old settings while Stop waits for its predecessor.
	if pending, stopping := s.restarting[server]; stopping {
		s.restarting[server] = pendingRestart{again: true, notify: pending.notify || !quiet}
		return false
	}
	if s.restarting == nil {
		s.restarting = make(map[string]pendingRestart)
	}
	s.restarting[server] = pendingRestart{}
	a.lspDocRootsMu.Lock()
	defer a.lspDocRootsMu.Unlock()
	maps.DeleteFunc(s.docs, func(k completionDocumentKey, _ *completionDocument) bool { return k.server == server })
	return true
}

func (s *completionState) finishRestart(server string) pendingRestart {
	pending := s.restarting[server]
	delete(s.restarting, server)
	return pending
}

func (s *completionState) closeDocuments(a *App, path string) {
	a.lspDocRootsMu.Lock()
	var idle []lspPin
	for key, d := range s.docs {
		if key.path == path && !d.closing {
			d.closing = true
			s.queueSync(a, key, d, "didClose", func(c *lsp.Client) error { return c.DidClose(FileURI(path)) })
			idle = append(idle, lspPin{key.server, d.root})
		}
	}
	a.lspDocRootsMu.Unlock()
	for _, pin := range idle {
		a.scheduleLSPIdleStop(pin.server, pin.root)
	}
}

func (s *completionState) syncDocuments(a *App, path, lang string, lines []string, method string) {
	text := sync.OnceValue(func() string { return strings.Join(lines, "\n") })
	for i, p := range a.lspProviders(path, lang) {
		if _, stopping := s.restarting[p.Server]; i == 0 || stopping {
			continue
		}
		key := completionDocumentKey{path, p.Server}
		_, previous, d := s.document(a, path, p.Server, false)
		if d != nil && method == "didOpen" {
			continue
		}
		if d == nil && !a.lspBinaryAvailable(p.Server, a.LspManager.ServerConfig(p.Server).Command) {
			continue
		}
		snapshot := text()
		if d == nil {
			root := a.resolveLSPRoot(path, p.Server, a.lspWorkDir(path))
			a.lspDocRootsMu.Lock()
			if s.docs == nil {
				s.docs = make(map[completionDocumentKey]*completionDocument)
			}
			if old := s.docs[key]; old != nil {
				previous = old.tail
			}
			d = &completionDocument{root: root, tail: previous, version: 1}
			s.docs[key] = d
			a.advanceLSPIdleGeneration(lspPin{p.Server, root})
			s.queueSync(a, key, d, "didOpen", func(c *lsp.Client) error { return c.DidOpen(FileURI(path), p.LanguageID, snapshot) })
			a.lspDocRootsMu.Unlock()
			if method != "didSave" {
				continue
			}
		}
		a.lspDocRootsMu.Lock()
		if method == "didChange" {
			d.version++
			version := d.version
			s.queueSync(a, key, d, method, func(c *lsp.Client) error { return c.DidChange(FileURI(path), snapshot, version) })
		} else {
			s.queueSync(a, key, d, method, func(c *lsp.Client) error { return c.DidSave(FileURI(path), snapshot) })
		}
		a.lspDocRootsMu.Unlock()
	}
}

// Called with lspDocRootsMu held. Unsent full-text changes may share one
// waiter until a save or close seals that batch.
func (s *completionState) queueSync(a *App, key completionDocumentKey, d *completionDocument, method string, send func(*lsp.Client) error) {
	if method == "didChange" {
		select {
		case <-d.pending:
			d.pending <- send
			return
		default:
		}
		d.pending = make(chan func(*lsp.Client) error, 1)
		d.pending <- send
		send = nil
	} else {
		d.pending = nil
	}
	pending, previous, done := d.pending, d.tail, make(chan struct{})
	d.tail = done
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		if pending != nil {
			send = <-pending
		}
		if method == "didClose" {
			defer func() {
				a.lspDocRootsMu.Lock()
				if s.docs[key] == d {
					delete(s.docs, key)
				}
				a.lspDocRootsMu.Unlock()
			}()
		}
		client := d.client
		if method == "didOpen" {
			current := func() bool {
				a.lspDocRootsMu.Lock()
				defer a.lspDocRootsMu.Unlock()
				return s.docs[key] == d && !d.closing
			}
			var err error
			client, err = a.LspManager.ClientForLanguageCurrent(key.server, d.root, current)
			if !current() || errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				a.LogOutputAsync("error", "lsp:"+key.server, err.Error())
				return
			}
		} else if client == nil || a.LspManager.ReadyClient(key.server, d.root) != client {
			return
		}
		if err := send(client); err != nil {
			a.LogOutputAsync("error", "lsp:"+key.server, method+" "+key.path+": "+err.Error())
		} else if method == "didOpen" {
			d.client = client
		}
	}()
}
