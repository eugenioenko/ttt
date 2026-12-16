package app

import (
	"context"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

type lspDocumentTarget struct {
	Server         string
	path, root     string
	sent           <-chan struct{}
	epoch, version int
	doc            *lspDocument
}

func (s *lspDocumentState) target(path, server string) lspDocumentTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.targetLocked(path, server)
}

func (s *lspDocumentState) targetLocked(path, server string) lspDocumentTarget {
	t := lspDocumentTarget{path: path, Server: server, epoch: s.epochs[server]}
	if d := s.docs[lspDocumentKey{path, server}]; d != nil && !d.closing && d.epoch == t.epoch {
		t.doc, t.root, t.sent, t.version = d, d.root, d.tail, d.version
	}
	return t
}

func (a *App) lspDocumentTargets(path, lang string) []lspDocumentTarget {
	providers := a.lspProviders(path, lang)
	targets := make([]lspDocumentTarget, len(providers))
	for i, p := range providers {
		targets[i] = a.lspDocs.target(path, p.Server)
	}
	return targets
}

func (a *App) lspDocumentClient(ctx context.Context, manager *lsp.Manager, d lspDocumentTarget) (*lsp.Client, error) {
	if d.sent == nil {
		return nil, nil
	}
	select {
	case <-d.sent:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if a.lspDocs.target(d.path, d.Server).doc != d.doc {
		return nil, context.Canceled
	}
	client := manager.ReadyClient(d.Server, d.root)
	if d.doc.client != client {
		return nil, nil
	}
	return client, nil
}
