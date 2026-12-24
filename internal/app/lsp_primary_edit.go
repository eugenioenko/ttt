package app

import (
	"context"
	"log/slog"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func (a *App) primaryEdit(path, lang string, onSave bool) (documentRead, bool) {
	source := a.documentRead(path, lang)
	if len(source.targets) == 0 {
		if !onSave && lang != "" {
			a.StatusWarn(i18n.Format("status.languageServerIsNotConfigured", i18n.Args{"lang": lang}))
		}
		return documentRead{}, false
	}
	source.targets = source.targets[:1]
	d := source.targets[0]
	if d.doc == nil || source.buf == nil || !a.EditorGroup.IsActiveEditableFile(path) {
		return documentRead{}, false
	}
	// Saving runs on the UI thread. Never wait for server startup here.
	if onSave && source.manager.ReadyClient(d.Server, d.root) == nil {
		return documentRead{}, false
	}
	return source, true
}

func (r documentRead) editClient(a *App) *lsp.Client {
	ctx, cancel := lsp.WithRequestTimeout(context.Background())
	defer cancel()
	return r.editClientContext(ctx, a)
}

func (r documentRead) editClientContext(ctx context.Context, a *App) *lsp.Client {
	client, err := a.lspDocumentClient(ctx, r.manager, r.targets[0])
	if err != nil {
		slog.Debug("lsp edit client", "err", err)
		return nil
	}
	if !a.lspDocs.targetsCurrent(r.targets) {
		return nil
	}
	return client
}

func (r documentRead) editCurrent(a *App) bool {
	d := r.targets[0]
	return r.matchesBuffer(a) && a.EditorGroup.IsActiveEditableFile(d.path) &&
		a.lspDocs.targetsCurrent(r.targets) && r.manager.IsCurrentClient(d.Server, d.root, d.doc.client)
}
