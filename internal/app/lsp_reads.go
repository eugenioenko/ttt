package app

import (
	"context"
	"errors"
	"log/slog"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func (s *lspDocumentState) targetsCurrent(targets []lspDocumentTarget) bool {
	for _, target := range targets {
		d := s.target(target.path, target.Server)
		if d.epoch != target.epoch || d.doc != target.doc || d.version != target.version {
			return false
		}
	}
	return true
}

type documentRead struct {
	manager *lsp.Manager
	targets []lspDocumentTarget
	buf     *buffer.Buffer
	version uint64
}

func (a *App) documentRead(path, lang string) documentRead {
	return documentRead{a.LspManager, a.lspDocumentTargets(path, lang), a.editorBuffer(), a.editorBufferVersion()}
}

func (r documentRead) bufferCurrent(a *App) bool {
	return a.EditorGroup.IsEditorActive() && r.matchesBuffer(a)
}

func (r documentRead) matchesBuffer(a *App) bool {
	return len(r.targets) > 0 && a.LspManager == r.manager && a.Settings.LSP.IsEnabled() &&
		a.EditorGroup.ActiveFilePath() == r.targets[0].path && a.editorBuffer() == r.buf &&
		a.editorBufferVersion() == r.version
}

func (r documentRead) current(a *App) bool {
	return r.bufferCurrent(a) && a.lspDocs.targetsCurrent(r.targets)
}

var errProviderUnavailable = errors.New("provider unavailable")

func providerStatus(err error) string {
	if err == errProviderUnavailable {
		return i18n.Text("lsp.languageServerUnavailable")
	}
	return lspStatusMessage(err)
}

func readProviders[T any](ctx context.Context, a *App, source documentRead, progress func([]T), read func(context.Context, lspDocumentTarget, *lsp.Client) (T, error)) ([]T, error) {
	return collectProviderReads(ctx, source.targets, progress, func(ctx context.Context, d lspDocumentTarget) (T, error) {
		var zero T
		c, err := a.lspDocumentClient(ctx, source.manager, d)
		if err != nil {
			return zero, err
		}
		if c == nil {
			return zero, errProviderUnavailable
		}
		return read(ctx, d, c)
	})
}

func collectProviderReads[T any](ctx context.Context, targets []lspDocumentTarget, progress func([]T), read func(context.Context, lspDocumentTarget) (T, error)) ([]T, error) {
	group, cancel := lsp.WithRequestTimeout(ctx)
	defer cancel()
	type reply struct {
		rank  int
		items T
		err   error
	}
	replies := make(chan reply, len(targets))
	for i, d := range targets {
		go func() {
			items, err := read(group, d)
			if group.Err() == nil {
				replies <- reply{i, items, err}
			}
		}()
	}
	byRank := make([]T, len(targets))
	firstFailure := len(targets)
	failure := errProviderUnavailable
	succeeded := false
	for i := range targets {
		var r reply
		select {
		case r = <-replies:
		case <-group.Done():
			// Keep replies already queued when the shared deadline expired.
			select {
			case r = <-replies:
			default:
				if succeeded {
					return byRank, nil
				}
				return nil, group.Err()
			}
		}
		if r.err == nil {
			succeeded = true
			byRank[r.rank] = r.items
			if progress != nil && i+1 < len(targets) {
				progress(byRank)
			}
		} else if r.err != errProviderUnavailable {
			slog.Debug("lsp read failed", "server", targets[r.rank].Server, "err", r.err)
			if r.rank < firstFailure {
				firstFailure, failure = r.rank, r.err
			}
		}
	}
	if !succeeded {
		return nil, failure
	}
	return byRank, nil
}
