package app

import (
	"context"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

type referenceSearch struct {
	task    *asynctask.Task[[]lsp.Location]
	current func() bool
}

func (s *referenceSearch) cancelStale() {
	if s.current != nil && !s.current() {
		s.task.Stop()
		s.current = nil
	}
}

func (a *App) RequestReferences(path, lang string, line, col int) {
	s := &a.referenceSearch
	if s.task == nil {
		s.task = NewTask[[]lsp.Location](a, asynctask.TaskOptions{})
	}
	source := a.documentRead(path, lang)
	if len(source.targets) == 0 || source.buf == nil || path == "" {
		s.task.Stop()
		s.current = nil
		if lang != "" {
			a.StatusWarn(i18n.Format("status.languageServerIsNotConfigured", i18n.Args{"lang": lang}))
		}
		return
	}
	uri, character := FileURI(path), a.lspColumn(path, line, col)
	group := a.EditorGroup
	current := func() bool {
		l, c := a.EditorGroup.ActiveCursor()
		return group == a.EditorGroup && l == line && c == col && source.current(a)
	}
	s.current = current
	s.task.Schedule(func(ctx context.Context) ([]lsp.Location, error) {
		replies, err := readProviders(ctx, a, source, nil, func(ctx context.Context, _ lspDocumentTarget, c *lsp.Client) ([]lsp.Location, error) {
			if !c.SupportsReferences() {
				return nil, errProviderUnavailable
			}
			return c.References(ctx, uri, line, character, true)
		})
		return mergeLocations(replies), err
	}, func(locations []lsp.Location, err error) {
		s.current = nil
		if !current() {
			return
		}
		switch {
		case err != nil:
			a.StatusWarn(providerStatus(err))
		case len(locations) == 0:
			a.StatusNotify(i18n.Text("status.noReferencesFound"))
		default:
			a.ShowReferences(locations)
		}
	})
}
