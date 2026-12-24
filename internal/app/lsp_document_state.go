package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

type lspDocumentState struct {
	mu         sync.Mutex
	docs       map[lspDocumentKey]*lspDocument
	epochs     map[string]int
	idleGens   map[lspPin]uint64
	restarting map[string]pendingRestart // UI goroutine only.
}

type lspDocumentKey struct{ path, server string }

type lspDocument struct {
	root  string
	epoch int
	// Read client and openErr only after the didOpen barrier has closed.
	client  *lsp.Client
	openErr error
	tail    <-chan struct{}
	version int
	closing bool
	pending chan func(*lsp.Client) error
}

func (s *lspDocumentState) epoch(server string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.epochs[server]
}

func (s *lspDocumentState) shutdown() {
	clear(s.restarting)
	s.mu.Lock()
	clear(s.docs)
	s.mu.Unlock()
}

func (s *lspDocumentState) isRestarting(server string) bool {
	_, stopping := s.restarting[server]
	return stopping
}

func (s *lspDocumentState) hasOpenRootDocuments(pin lspPin) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usesRootLocked(pin)
}

func (s *lspDocumentState) usesRootLocked(pin lspPin) bool {
	for key, d := range s.docs {
		if !d.closing && key.server == pin.server && d.root == pin.root {
			return true
		}
	}
	return false
}

type pendingRestart struct{ again, notify bool }

func (s *lspDocumentState) beginRestart(server string, quiet bool) bool {
	// Settings may change again while Stop waits for the previous client.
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
	if s.epochs == nil {
		s.epochs = make(map[string]int)
	}
	s.epochs[server]++
	return true
}

func (s *lspDocumentState) finishRestart(server string) pendingRestart {
	pending := s.restarting[server]
	delete(s.restarting, server)
	return pending
}

func (s *lspDocumentState) discardStale(server string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.docs, func(k lspDocumentKey, d *lspDocument) bool {
		return k.server == server && d.epoch != s.epochs[server]
	})
}

func (s *lspDocumentState) closeDocuments(a *App, path string) {
	s.mu.Lock()
	var idle []lspPin
	for key, d := range s.docs {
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

// reserveRoot resolves again after ending the root's idle period. An idle stop
// in between forgets the shared root and the project just added to it, and the
// manager cannot be called with s.mu held.
func (s *lspDocumentState) reserveRoot(a *App, key lspDocumentKey) string {
	workDir := a.lspWorkDir(key.path)
	root := a.resolveLSPRoot(key.path, key.server, workDir)
	for {
		s.mu.Lock()
		s.advanceIdleGeneration(lspPin{key.server, root})
		s.mu.Unlock()
		again := a.resolveLSPRoot(key.path, key.server, workDir)
		if again == root {
			return root
		}
		root = again
	}
}

func (s *lspDocumentState) open(a *App, key lspDocumentKey, languageID, text string) lspDocumentTarget {
	root := s.reserveRoot(a, key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.docs == nil {
		s.docs = make(map[lspDocumentKey]*lspDocument)
	}
	d := &lspDocument{root: root, version: 1, epoch: s.epochs[key.server]}
	if old := s.docs[key]; old != nil {
		d.tail = old.tail
	}
	s.docs[key] = d
	s.advanceIdleGeneration(lspPin{key.server, root})
	s.queueSync(a, key, d, "didOpen", func(c *lsp.Client) error { return c.DidOpen(FileURI(key.path), languageID, text) })
	return s.targetLocked(key.path, key.server)
}

func (s *lspDocumentState) change(a *App, key lspDocumentKey, d *lspDocument, text string) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	d.version++
	version := d.version
	s.queueSync(a, key, d, "didChange", func(c *lsp.Client) error { return c.DidChange(FileURI(key.path), text, version) })
	return d.tail
}

func (s *lspDocumentState) save(a *App, key lspDocumentKey, d *lspDocument, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queueSync(a, key, d, "didSave", func(c *lsp.Client) error { return c.DidSave(FileURI(key.path), text) })
}

// Called with s.mu held. Unsent full-text changes may share one
// waiter until a save or close seals that batch.
func (s *lspDocumentState) queueSync(a *App, key lspDocumentKey, d *lspDocument, method string, send func(*lsp.Client) error) {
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
				if s.docs[key] == d {
					delete(s.docs, key)
				}
				s.mu.Unlock()
			}()
		}
		client := d.client
		if method == "didOpen" {
			current := func() bool {
				return s.target(key.path, key.server).doc == d
			}
			var err error
			client, err = a.LspManager.ClientForLanguageCurrent(key.server, d.root, current)
			if !current() || errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				d.openErr = err
				a.LogOutputAsync("error", "lsp:"+key.server, err.Error())
				return
			}
		} else if client == nil || s.epoch(key.server) != d.epoch || a.LspManager.ReadyClient(key.server, d.root) != client {
			return
		}
		if err := send(client); err != nil {
			if method == "didOpen" {
				d.openErr = fmt.Errorf("didOpen %s: %w", FileURI(key.path), err)
			}
			a.LogOutputAsync("error", "lsp:"+key.server, method+" "+key.path+": "+err.Error())
		} else if method == "didOpen" {
			d.client = client
		}
	}()
}
