package app

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"

	"github.com/eugenioenko/ttt/internal/lsp"
)

type lspDocumentState struct {
	mu         sync.Mutex
	primary    map[string]*primaryDocument
	additional map[lspDocumentKey]*additionalDocument
	idleGens   map[lspPin]uint64
	restarting map[string]pendingRestart // UI goroutine only.
}

type lspDocumentKey struct{ path, server string }

type additionalDocument struct {
	root    string
	client  *lsp.Client
	tail    <-chan struct{}
	version int
	closing bool
	pending chan func(*lsp.Client) error
}

func (s *lspDocumentState) lookupAdditional(key lspDocumentKey) (*additionalDocument, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.additional[key]; d != nil && !d.closing {
		return d, d.tail
	}
	return nil, nil
}

func (s *lspDocumentState) shutdown() {
	clear(s.restarting)
	s.mu.Lock()
	clear(s.additional)
	s.mu.Unlock()
}

func (s *lspDocumentState) isRestarting(server string) bool {
	_, stopping := s.restarting[server]
	return stopping
}

func (s *lspDocumentState) usesRootLocked(pin lspPin) bool {
	for _, d := range s.primary {
		if d.lspPin == pin {
			return true
		}
	}
	for key, d := range s.additional {
		if !d.closing && key.server == pin.server && d.root == pin.root {
			return true
		}
	}
	return false
}

type pendingRestart struct{ again, notify bool }

func (s *lspDocumentState) beginRestart(server string, quiet bool) bool {
	// A primary can start with old settings while Stop waits for its predecessor.
	if pending, stopping := s.restarting[server]; stopping {
		s.restarting[server] = pendingRestart{again: true, notify: pending.notify || !quiet}
		return false
	}
	if s.restarting == nil {
		s.restarting = make(map[string]pendingRestart)
	}
	s.restarting[server] = pendingRestart{}
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.additional, func(k lspDocumentKey, _ *additionalDocument) bool { return k.server == server })
	return true
}

func (s *lspDocumentState) finishRestart(server string) pendingRestart {
	pending := s.restarting[server]
	delete(s.restarting, server)
	return pending
}

func (s *lspDocumentState) closeAdditional(a *App, path string) {
	s.mu.Lock()
	var idle []lspPin
	for key, d := range s.additional {
		if key.path == path && !d.closing {
			d.closing = true
			s.queueSync(a, key, d, "didClose", func(c *lsp.Client) error { return c.DidClose(FileURI(path)) })
			idle = append(idle, lspPin{key.server, d.root})
		}
	}
	s.mu.Unlock()
	for _, pin := range idle {
		a.scheduleLSPIdleStop(pin.server, pin.root)
	}
}

func (s *lspDocumentState) syncAdditional(a *App, path, lang string, lines []string, method string) {
	text := sync.OnceValue(func() string { return strings.Join(lines, "\n") })
	for i, p := range a.lspProviders(path, lang) {
		if i == 0 || s.isRestarting(p.Server) {
			continue
		}
		key := lspDocumentKey{path, p.Server}
		d, _ := s.lookupAdditional(key)
		if d != nil && method == "didOpen" {
			continue
		}
		if d == nil && !a.lspBinaryAvailable(p.Server, a.LspManager.ServerConfig(p.Server).Command) {
			continue
		}
		snapshot := text()
		if d == nil {
			root := a.resolveLSPRoot(path, p.Server, a.lspWorkDir(path))
			s.mu.Lock()
			if s.additional == nil {
				s.additional = make(map[lspDocumentKey]*additionalDocument)
			}
			var previous <-chan struct{}
			if old := s.additional[key]; old != nil {
				previous = old.tail
			}
			d = &additionalDocument{root: root, tail: previous, version: 1}
			s.additional[key] = d
			s.advanceIdleGeneration(lspPin{p.Server, root})
			s.queueSync(a, key, d, "didOpen", func(c *lsp.Client) error { return c.DidOpen(FileURI(path), p.LanguageID, snapshot) })
			s.mu.Unlock()
			if method != "didSave" {
				continue
			}
		}
		s.mu.Lock()
		if method == "didChange" {
			d.version++
			version := d.version
			s.queueSync(a, key, d, method, func(c *lsp.Client) error { return c.DidChange(FileURI(path), snapshot, version) })
		} else {
			s.queueSync(a, key, d, method, func(c *lsp.Client) error { return c.DidSave(FileURI(path), snapshot) })
		}
		s.mu.Unlock()
	}
}

// Called with s.mu held. Unsent full-text changes may share one
// waiter until a save or close seals that batch.
func (s *lspDocumentState) queueSync(a *App, key lspDocumentKey, d *additionalDocument, method string, send func(*lsp.Client) error) {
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
				s.mu.Lock()
				if s.additional[key] == d {
					delete(s.additional, key)
				}
				s.mu.Unlock()
			}()
		}
		client := d.client
		if method == "didOpen" {
			current := func() bool {
				s.mu.Lock()
				defer s.mu.Unlock()
				return s.additional[key] == d && !d.closing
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
