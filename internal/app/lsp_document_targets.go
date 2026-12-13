package app

import (
	"context"

	"github.com/eugenioenko/ttt/internal/lsp"
)

type lspDocumentTarget struct {
	lsp.Provider
	root       string
	sent       <-chan struct{}
	epoch      int
	additional *additionalDocument
}

func (a *App) lspDocumentTargets(path, lang string) []lspDocumentTarget {
	providers := a.lspProviders(path, lang)
	if len(providers) == 0 {
		return nil
	}
	targets := make([]lspDocumentTarget, len(providers))
	a.DocVersionsMu.Lock()
	targets[0].sent = a.lspSent[path]
	for i, p := range providers {
		targets[i].Provider = p
		targets[i].epoch = a.lspEpochs[p.Server]
	}
	a.DocVersionsMu.Unlock()

	targets[0].root = a.lspWorkDirForServer(path, targets[0].Server)
	for i := 1; i < len(targets); i++ {
		d := &targets[i]
		d.additional, d.sent = a.lspDocs.lookupAdditional(lspDocumentKey{path, d.Server})
		if d.additional != nil {
			d.root = d.additional.root
		}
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
	if !a.lspEpochIsCurrent(d.Server, d.epoch) {
		return nil, context.Canceled
	}
	client := manager.ReadyClient(d.Server, d.root)
	if d.additional != nil && d.additional.client != client {
		return nil, nil
	}
	return client, nil
}
